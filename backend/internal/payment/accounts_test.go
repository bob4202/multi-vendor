package payment_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
)

func testRegistry() payment.Registry {
	return payment.Registry{"fake": fake.New}
}

func testService(t *testing.T, pool *pgxpool.Pool) *payment.Service {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return payment.NewService(pool, testRegistry(), 0, logger)
}

// MV-92: connect and remove each save one alert, saying who did it. Only a
// working ('active') account counts as removed: an 'invalid' row (the shop
// cut us off) doesn't. Connects through the fake sign-up, which turns the
// shop on at once, the way Stripe's "ready" event does.
func TestPaymentAccountAlerts(t *testing.T) {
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

	suffix := strings.ToLower(uuid.NewString()[:8])
	vendor, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "test-keyalert-" + suffix, Name: "Key Alert Test"})
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}
	owner, err := q.CreateVendorUser(ctx, db.CreateVendorUserParams{
		VendorID: vendor.ID, Email: "owner-" + suffix + "@test.example", Name: "Ann Owner", Role: "owner",
	})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	svc := testService(t, pool).WithOnboarding(fake.Onboarder{}, "")

	// alerts lists this vendor's alerts as "kind by", oldest first.
	alerts := func() []string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT kind || ' ' || coalesce(detail->>'by', '-')
			FROM payment_alerts WHERE vendor_id = $1 ORDER BY id`, vendor.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		return got
	}
	connect := func() {
		t.Helper()
		link, err := svc.StartStripeOnboarding(ctx, vendor.ID, owner.ID)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		if link.URL != "/vendor/payments/stripe/return" {
			t.Errorf("fake sign-up link = %q, want the portal's return page", link.URL)
		}
	}
	disconnect := func(user uuid.UUID) {
		t.Helper()
		if err := svc.DisconnectAccount(ctx, vendor.ID, user); err != nil {
			t.Fatalf("DisconnectAccount: %v", err)
		}
	}
	// cutOff leaves the account as a shop that disconnected us leaves it.
	cutOff := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE vendor_payment_accounts SET status = 'invalid'
			WHERE vendor_id = $1 AND status = 'active'`, vendor.ID); err != nil {
			t.Fatal(err)
		}
	}

	by := "Ann Owner (" + owner.Email + ")"
	connect()
	if acc, err := svc.CurrentAccount(ctx, vendor.ID); err != nil || acc == nil || acc.Status != "active" || acc.Provider != "fake" {
		t.Fatalf("after connect: %+v %v, want an active fake account", acc, err)
	}
	if _, err := svc.StartStripeOnboarding(ctx, vendor.ID, owner.ID); err != payment.ErrAlreadyConnected {
		t.Errorf("second connect: %v, want ErrAlreadyConnected", err)
	}
	disconnect(owner.ID)
	disconnect(uuid.Nil) // nothing left to remove
	connect()            // reuses the same fake account
	cutOff()
	disconnect(uuid.Nil) // only an account that was already off

	want := []string{"key_connected " + by, "key_removed " + by, "key_connected " + by}
	got := alerts()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("alerts = %q, want %q", got, want)
	}
	var accounts int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT provider_account_id) FROM vendor_payment_accounts
		WHERE vendor_id = $1`, vendor.ID).Scan(&accounts); err != nil || accounts != 1 {
		t.Errorf("shop accounts = %d (%v), want 1: a reconnect reuses the account", accounts, err)
	}
}

// MV-96/MV-100: every row is a shop account (no row without one), and one
// shop account is active for one vendor only.
func TestConnectAccountRows(t *testing.T) {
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

	suffix := strings.ToLower(uuid.NewString()[:8])
	newVendor := func(name string) uuid.UUID {
		t.Helper()
		v, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "test-connect-" + name + "-" + suffix, Name: "Connect " + name})
		if err != nil {
			t.Fatalf("create vendor: %v", err)
		}
		return v.ID
	}
	insert := func(vendor uuid.UUID, account *string, status string) error {
		_, err := pool.Exec(ctx, `INSERT INTO vendor_payment_accounts
			(vendor_id, provider, live, provider_account_id, status) VALUES ($1, 'stripe', false, $2, $3)`,
			vendor, account, status)
		return err
	}
	acct := "acct_" + suffix

	a, b := newVendor("a"), newVendor("b")
	if err := insert(a, &acct, "active"); err != nil {
		t.Fatalf("active Connect row refused: %v", err)
	}
	if err := insert(a, nil, "connecting"); err == nil {
		t.Error("a row without a shop account was saved")
	}
	if err := insert(b, &acct, "active"); err == nil {
		t.Error("one Stripe account is active for two vendors")
	}
	if err := insert(b, &acct, "disabled"); err != nil {
		t.Errorf("a disabled row for the same Stripe account was refused: %v", err)
	}
}
