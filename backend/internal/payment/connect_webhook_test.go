package payment_test

// MV-99: the platform's one Stripe Connect webhook. Requires DATABASE_URL.

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/payment"
)

// sendConnect delivers ev to the Connect webhook, signed unless sig is "bad".
func sendConnect(svc *payment.Service, f *fakeOnboarder, ev payment.ConnectEvent, sig string) error {
	f.mu.Lock()
	f.next = ev
	f.mu.Unlock()
	r := httptest.NewRequest("POST", "/v1/webhooks/stripe/connect", strings.NewReader("{}"))
	r.Header.Set("Stripe-Signature", sig)
	return svc.HandleConnectWebhook(context.Background(), r, []byte("{}"))
}

func TestConnectWebhookAccountChanges(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	q := db.New(pool)

	v, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "test-connect-wh-" + strings.ToLower(uuid.NewString()[:8]), Name: "Connect webhook"})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeOnboarder{byKey: map[string]string{}, lost: map[string]bool{}}
	svc := testService(t, pool, "development").WithOnboarding(fake, "https://portal.example.test")
	link, err := svc.StartStripeOnboarding(ctx, v.ID, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	acct := link.URL[strings.LastIndex(link.URL, "/")+1:]

	state := func() (status string, alerts map[string]int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT status FROM vendor_payment_accounts
			WHERE vendor_id = $1 ORDER BY created_at DESC LIMIT 1`, v.ID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		alerts = map[string]int{}
		rows, err := pool.Query(ctx, `SELECT kind, count(*) FROM payment_alerts WHERE vendor_id = $1 GROUP BY kind`, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				t.Fatal(err)
			}
			alerts[k] = n
		}
		return status, alerts
	}

	// A wrong signature is refused before anything is read.
	err = sendConnect(svc, fake, payment.ConnectEvent{ID: "evt_bad", Account: acct, Change: payment.AccountReady}, "bad")
	if !errors.Is(err, payment.ErrBadWebhook) {
		t.Fatalf("bad signature: err = %v, want ErrBadWebhook", err)
	}
	if s, _ := state(); s != "connecting" {
		t.Fatalf("after a bad signature: status %s, want connecting", s)
	}

	// An account we don't know: answered OK and ignored.
	if err := sendConnect(svc, fake, payment.ConnectEvent{ID: "evt_unknown", Account: "acct_nobody", Change: payment.AccountReady}, "ok"); err != nil {
		t.Fatalf("unknown account: %v", err)
	}

	// Ready: card payments on, one "connected" email. A resend changes nothing.
	for range 2 {
		if err := sendConnect(svc, fake, payment.ConnectEvent{ID: "evt_ready", Account: acct, Change: payment.AccountReady}, "ok"); err != nil {
			t.Fatalf("ready: %v", err)
		}
	}
	if s, a := state(); s != "active" || a["key_connected"] != 1 {
		t.Fatalf("after ready: status %s, alerts %v; want active and one key_connected", s, a)
	}

	// The shop disconnects us: card payments off, one alert. A resend changes nothing.
	for range 2 {
		if err := sendConnect(svc, fake, payment.ConnectEvent{ID: "evt_lost", Account: acct, Change: payment.AccountLost}, "ok"); err != nil {
			t.Fatalf("lost: %v", err)
		}
	}
	if s, a := state(); s != "invalid" || a["account_invalid"] != 1 {
		t.Fatalf("after lost: status %s, alerts %v; want invalid and one account_invalid", s, a)
	}

	// A late "ready" for the lost account must not turn it back on.
	if err := sendConnect(svc, fake, payment.ConnectEvent{ID: "evt_ready_late", Account: acct, Change: payment.AccountReady}, "ok"); err != nil {
		t.Fatal(err)
	}
	if s, _ := state(); s != "invalid" {
		t.Fatalf("late ready turned a lost account back to %s", s)
	}
}

// A payment event finds its payment through any row of the same Stripe
// account (the payment may be from before a reconnect), and never through
// another account.
func TestConnectWebhookPaymentEvents(t *testing.T) {
	e := newRefundEnv(t, 2000)
	acct := "acct_" + uuid.NewString()[:8]
	// The payment's row becomes an old Connect row of acct, with a newer
	// active row for the same Stripe account, as after a reconnect.
	if _, err := e.pool.Exec(e.ctx, `UPDATE vendor_payment_accounts
		SET provider = 'stripe', provider_account_id = $2, status = 'disabled' WHERE id = $1`, e.accountID, acct); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO vendor_payment_accounts (vendor_id, provider, live, provider_account_id, status)
		SELECT vendor_id, 'stripe', false, $2, 'active' FROM vendor_payment_accounts WHERE id = $1`, e.accountID, acct); err != nil {
		t.Fatal(err)
	}
	fake := &fakeOnboarder{byKey: map[string]string{}}
	e.svc.WithOnboarding(fake, "https://portal.example.test")

	// Event ids are unique per run: payment_events keeps them across runs.
	refund := func(id, account string) payment.ConnectEvent {
		id += "_" + e.paymentID.String()
		return payment.ConnectEvent{ID: id, Account: account, Payment: payment.Event{
			ID: id, Kind: payment.EventRefunded, PaymentID: e.paymentID,
			Amount: 500, RefundRef: "re_" + id, RefundAmount: 500,
		}}
	}

	// Another shop's account can't touch this payment.
	if err := sendConnect(e.svc, fake, refund("evt_other", "acct_other"), "ok"); err != nil {
		t.Fatal(err)
	}
	e.want(0, "captured")

	if err := sendConnect(e.svc, fake, refund("evt_refund", acct), "ok"); err != nil {
		t.Fatal(err)
	}
	e.want(500, "partially_refunded")
	if err := sendConnect(e.svc, fake, refund("evt_refund", acct), "ok"); err != nil { // resent
		t.Fatal(err)
	}
	e.want(500, "partially_refunded")
}
