package notify

// MV-5: payment alerts go to every platform admin and the vendor's owners.
// The worker tests require DATABASE_URL.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/mail"
)

type fakeMail struct {
	mu     sync.Mutex
	sent   []mail.Message
	failTo string // Send to this address fails
}

func (f *fakeMail) Send(_ context.Context, m mail.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m.To == f.failTo {
		return errors.New("smtp: mailbox unavailable")
	}
	f.sent = append(f.sent, m)
	return nil
}

// to finds the alert sent to addr about vendor (admins also get other
// tests' alerts).
func (f *fakeMail) to(addr, vendor string) *mail.Message {
	for i := range f.sent {
		if f.sent[i].To == addr && strings.Contains(f.sent[i].Text, "Shop: "+vendor) {
			return &f.sent[i]
		}
	}
	return nil
}

func TestComposeAlertSubjects(t *testing.T) {
	branch, ref := "Leeds", "TH-10234"
	amount := func(p int64) []byte {
		return []byte(fmt.Sprintf(`{"message":"card_declined","amount":%d,"job_kind":"capture"}`, p))
	}
	tests := []struct {
		row  db.ClaimDuePaymentAlertsRow
		want string
	}{
		{db.ClaimDuePaymentAlertsRow{Kind: "capture_failed", VendorName: "Shop", BranchName: &branch, OrderReference: &ref, Detail: amount(1250)},
			"Payment problem: couldn't take £12.50 for order TH-10234 (Shop – Leeds)"},
		{db.ClaimDuePaymentAlertsRow{Kind: "job_failed", VendorName: "Shop", BranchName: &branch, OrderReference: &ref, Detail: []byte(`{"amount":500,"job_kind":"refund"}`)},
			"Payment problem: refund of £5.00 failed for order TH-10234 (Shop – Leeds)"},
		{db.ClaimDuePaymentAlertsRow{Kind: "job_failed", VendorName: "Shop", BranchName: &branch, OrderReference: &ref, Detail: []byte(`{"job_kind":"void"}`)},
			"Payment problem: couldn't release the card hold for order TH-10234 (Shop – Leeds)"},
		{db.ClaimDuePaymentAlertsRow{Kind: "account_invalid", VendorName: "Shop", Detail: []byte(`{"message":"key revoked"}`)},
			"Payment problem: card payments are off for Shop"},
		{db.ClaimDuePaymentAlertsRow{Kind: "key_connected", VendorName: "Shop", Detail: []byte(`{"by":"Ann (ann@shop.example)"}`)},
			"Card payments connected for Shop"},
		{db.ClaimDuePaymentAlertsRow{Kind: "key_changed", VendorName: "Shop", Detail: []byte(`{"by":"Ann (ann@shop.example)"}`)},
			"Payment account changed for Shop"},
		{db.ClaimDuePaymentAlertsRow{Kind: "key_removed", VendorName: "Shop", Detail: []byte(`{"by":null}`)},
			"Card payments turned off for Shop"},
	}
	for _, tt := range tests {
		m := composeAlert(tt.row)
		if m.Subject != tt.want {
			t.Errorf("subject = %q, want %q", m.Subject, tt.want)
		}
		if !strings.Contains(m.Text, "What to do: ") {
			t.Errorf("%s: text has no next step: %q", tt.row.Kind, m.Text)
		}
	}
	// MV-92: a key alert says who and when; a problem alert doesn't.
	at := pgtype.Timestamptz{Time: time.Date(2026, 7, 1, 13, 5, 0, 0, time.UTC), Valid: true}
	key := composeAlert(db.ClaimDuePaymentAlertsRow{Kind: "key_changed", VendorName: "Shop", CreatedAt: at,
		Detail: []byte(`{"by":"Ann (ann@shop.example)"}`)})
	for _, want := range []string{"By: Ann (ann@shop.example)", "When: Wed 1 Jul 2026, 14:05 BST", "If this wasn't you, contact us"} {
		if !strings.Contains(key.Text, want) {
			t.Errorf("key alert text has no %q: %q", want, key.Text)
		}
	}
	if m := composeAlert(db.ClaimDuePaymentAlertsRow{Kind: "key_removed", VendorName: "Shop", Detail: []byte(`{"by":null}`)}); !strings.Contains(m.Text, "By: not a portal user") {
		t.Errorf("key alert with no user: %q", m.Text)
	}
	if strings.Contains(composeAlert(tests[0].row).Text, "By: ") {
		t.Error("a problem alert says who did it")
	}

	m := composeAlert(db.ClaimDuePaymentAlertsRow{Kind: "account_invalid", VendorName: "<b>Shop</b>", Detail: []byte(`{}`)})
	if strings.Contains(m.HTML, "<b>") {
		t.Errorf("HTML not escaped: %s", m.HTML)
	}
}

// alertEnv is a vendor with an owner and a staff member, a platform admin,
// and one queued account_invalid alert.
type alertEnv struct {
	ctx                         context.Context
	pool                        *pgxpool.Pool
	alertID                     int64
	owner, staff, admin, vendor string
}

func newAlertEnv(t *testing.T) *alertEnv {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	suffix := strings.ToLower(uuid.NewString()[:8])
	e := &alertEnv{ctx: ctx, pool: pool,
		owner: "owner-" + suffix + "@example.com", staff: "staff-" + suffix + "@example.com", admin: "admin-" + suffix + "@example.com", vendor: "test-alert-" + suffix}
	var vendorID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO vendors (slug, name) VALUES ($1, $1) RETURNING id`,
		e.vendor).Scan(&vendorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO vendor_users (vendor_id, email, name, role)
		VALUES ($1, $2, 'Owner', 'owner'), ($1, $3, 'Staff', 'staff')`, vendorID, e.owner, e.staff); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO platform_admins (email, name, password_hash) VALUES ($1, 'Admin', 'x')`, e.admin); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO payment_alerts (kind, vendor_id, detail)
		VALUES ('account_invalid', $1, '{"message":"key revoked"}') RETURNING id`, vendorID).Scan(&e.alertID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `UPDATE platform_admins SET is_active = false WHERE email = $1`, e.admin)
	})
	return e
}

// run sends everything due, as the worker's loop does.
func (e *alertEnv) run(t *testing.T, sender mail.Sender) {
	t.Helper()
	w := NewWorker(e.pool, sender, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for {
		n, err := w.sendAlerts(e.ctx)
		if err != nil {
			t.Fatalf("send alerts: %v", err)
		}
		if n == 0 {
			return
		}
	}
}

func TestAlertWorkerSendsToAdminsAndOwners(t *testing.T) {
	e := newAlertEnv(t)
	sender := &fakeMail{}
	e.run(t, sender)

	for _, addr := range []string{e.owner, e.admin} {
		m := sender.to(addr, e.vendor)
		if m == nil {
			t.Fatalf("no alert sent to %s", addr)
		}
		if m.Subject != "Payment problem: card payments are off for "+e.vendor || !strings.Contains(m.Text, "key revoked") {
			t.Errorf("alert to %s = %q / %q", addr, m.Subject, m.Text)
		}
	}
	if sender.to(e.staff, e.vendor) != nil {
		t.Error("staff got the alert; only owners and admins should")
	}

	var sent bool
	if err := e.pool.QueryRow(e.ctx, `SELECT sent_at IS NOT NULL FROM payment_alerts WHERE id = $1`, e.alertID).Scan(&sent); err != nil || !sent {
		t.Errorf("alert sent = %v, %v; want marked sent", sent, err)
	}
}

func TestAlertWorkerRetriesOnSendFailure(t *testing.T) {
	e := newAlertEnv(t)
	e.run(t, &fakeMail{failTo: e.owner})

	var sent, later bool
	var attempts int
	var lastErr *string
	if err := e.pool.QueryRow(e.ctx, `SELECT sent_at IS NOT NULL, attempts, last_error, next_attempt_at > now()
		FROM payment_alerts WHERE id = $1`, e.alertID).Scan(&sent, &attempts, &lastErr, &later); err != nil {
		t.Fatal(err)
	}
	if sent || attempts != 1 || !later || lastErr == nil || !strings.Contains(*lastErr, e.owner) {
		t.Errorf("after failure: sent=%v attempts=%d later=%v last_error=%v; want a retry scheduled", sent, attempts, later, lastErr)
	}
}
