package payment_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/db"
	"ecommerce/backend/internal/payment"
)

// fakeOnboarder stands in for Stripe. Like Stripe, the same idempotency key
// returns the same account.
type fakeOnboarder struct {
	mu       sync.Mutex
	creates  int
	byKey    map[string]string
	failNext bool
	returns  []string             // return URLs given to OnboardingLink
	lost     map[string]bool      // accounts that disconnected us in Stripe
	next     payment.ConnectEvent // what ParseConnectWebhook returns
}

func (f *fakeOnboarder) CreateAccount(_ context.Context, idemKey string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext {
		f.failNext = false
		return "", false, errors.New("stripe down")
	}
	time.Sleep(20 * time.Millisecond) // a slow Stripe, so two clicks overlap
	if id, ok := f.byKey[idemKey]; ok {
		return id, false, nil
	}
	f.creates++
	id := "acct_" + uuid.NewString()[:8]
	f.byKey[idemKey] = id
	return id, false, nil
}

func (f *fakeOnboarder) OnboardingLink(_ context.Context, accountID, returnURL, _ string) (string, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.returns = append(f.returns, returnURL)
	if f.lost[accountID] {
		return "", time.Time{}, fmt.Errorf("account_invalid: %w", payment.ErrAccountLost)
	}
	return "https://connect.stripe.com/setup/" + accountID, time.Now().Add(5 * time.Minute), nil
}

// ParseConnectWebhook hands back the event a test queued in next. A
// "bad" signature header is refused, like Stripe's check.
func (f *fakeOnboarder) ParseConnectWebhook(r *http.Request, _ []byte) (payment.ConnectEvent, bool, error) {
	if r.Header.Get("Stripe-Signature") == "bad" {
		return payment.ConnectEvent{}, false, errors.New("bad signature")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.next, f.next.ID != "", nil
}

func TestStripeOnboardingOff(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := payment.NewService(nil, testRegistry(), testSecretBox(t), 0, logger)
	if _, err := svc.StartStripeOnboarding(context.Background(), uuid.New(), uuid.Nil); !errors.Is(err, payment.ErrOnboardingOff) {
		t.Fatalf("err = %v, want ErrOnboardingOff", err)
	}
}

func TestStripeOnboarding(t *testing.T) {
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
	v, err := q.CreateVendor(ctx, db.CreateVendorParams{Slug: "test-onboard-" + suffix, Name: "Onboard " + suffix})
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}
	vendor := v.ID

	fake := &fakeOnboarder{byKey: map[string]string{}, lost: map[string]bool{}}
	svc := testService(t, pool, "development").WithOnboarding(fake, "https://portal.example.test/")

	rows := func() (n int, acct string) {
		t.Helper()
		err := pool.QueryRow(ctx, `SELECT count(*), coalesce(max(provider_account_id), '')
			FROM vendor_payment_accounts WHERE vendor_id = $1 AND status = 'connecting'`, vendor).Scan(&n, &acct)
		if err != nil {
			t.Fatal(err)
		}
		return n, acct
	}

	// Stripe is down: nothing saved, the owner can try again.
	fake.failNext = true
	if _, err := svc.StartStripeOnboarding(ctx, vendor, uuid.Nil); !errors.Is(err, payment.ErrProviderUnavailable) {
		t.Fatalf("err = %v, want ErrProviderUnavailable", err)
	}
	if n, _ := rows(); n != 0 {
		t.Fatalf("%d rows saved after Stripe failed", n)
	}

	// Two clicks at once: one Stripe account, one row, both get a link.
	var wg sync.WaitGroup
	links := make([]payment.OnboardingLink, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			links[i], errs[i] = svc.StartStripeOnboarding(ctx, vendor, uuid.Nil)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("click %d: %v", i, err)
		}
	}
	n, acct := rows()
	if fake.creates != 1 || n != 1 {
		t.Fatalf("two clicks made %d Stripe accounts and %d rows, want 1 and 1", fake.creates, n)
	}
	if links[0].URL != links[1].URL || !strings.HasSuffix(links[0].URL, acct) {
		t.Errorf("links %q and %q, want both for %s", links[0].URL, links[1].URL, acct)
	}
	if fake.returns[0] != "https://portal.example.test/vendor/payments/stripe/return" {
		t.Errorf("return URL = %q", fake.returns[0])
	}

	// The portal sees sign-up in progress, with no key.
	cur, err := svc.CurrentAccount(ctx, vendor)
	if err != nil || cur == nil {
		t.Fatalf("CurrentAccount = %v, %v", cur, err)
	}
	if !cur.Connect || cur.Status != "connecting" || cur.KeyLast4 != "" {
		t.Errorf("CurrentAccount = %+v, want a connecting Connect account with no key", *cur)
	}

	// Ready: nothing to sign up for.
	if _, err := pool.Exec(ctx, `UPDATE vendor_payment_accounts SET status = 'active' WHERE vendor_id = $1`, vendor); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartStripeOnboarding(ctx, vendor, uuid.Nil); !errors.Is(err, payment.ErrAlreadyConnected) {
		t.Fatalf("err = %v, want ErrAlreadyConnected", err)
	}

	// Turned off, then connected again: the same Stripe account comes back.
	if err := svc.DisconnectAccount(ctx, vendor, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartStripeOnboarding(ctx, vendor, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	n, again := rows()
	if fake.creates != 1 || n != 1 || again != acct {
		t.Errorf("reconnect: %d Stripe accounts, %d rows, account %s; want 1, 1, %s", fake.creates, n, again, acct)
	}

	// The shop disconnects us in Stripe, and a payment call marks the
	// account invalid. Reconnect: a new Stripe account, never the lost one.
	fake.lost[acct] = true
	if _, err := pool.Exec(ctx, `UPDATE vendor_payment_accounts SET status = 'invalid' WHERE vendor_id = $1 AND status = 'connecting'`, vendor); err != nil {
		t.Fatal(err)
	}
	link, err := svc.StartStripeOnboarding(ctx, vendor, uuid.Nil)
	if err != nil {
		t.Fatalf("reconnect after a lost account: %v", err)
	}
	n, fresh := rows()
	if fake.creates != 2 || n != 1 || fresh == acct || !strings.HasSuffix(link.URL, fresh) {
		t.Fatalf("after a lost account: %d Stripe accounts, %d connecting rows, account %s (lost %s), link %s",
			fake.creates, n, fresh, acct, link.URL)
	}
	var lostLeft int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM vendor_payment_accounts
		WHERE vendor_id = $1 AND provider_account_id = $2 AND status <> 'disabled'`, vendor, acct).Scan(&lostLeft); err != nil {
		t.Fatal(err)
	}
	if lostLeft != 0 {
		t.Errorf("%d rows still offer the lost account", lostLeft)
	}

	// The next click reuses the new account.
	if _, err := svc.StartStripeOnboarding(ctx, vendor, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	if n, again := rows(); fake.creates != 2 || n != 1 || again != fresh {
		t.Errorf("next click: %d Stripe accounts, %d rows, account %s; want 2, 1, %s", fake.creates, n, again, fresh)
	}
}
