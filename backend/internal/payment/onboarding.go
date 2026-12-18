package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

// Onboarder is the platform's side of Stripe Connect: signing shops up,
// and reading the one Connect webhook. Stripe does it for real; the fake
// provider acts like it locally (fake.Onboarder), and tests stand in too.
type Onboarder interface {
	// Provider is the registry name the shop accounts belong to.
	Provider() string
	// CreateAccount makes the shop's Stripe account. The same idemKey
	// returns the same account, so a retry never makes a second one.
	CreateAccount(ctx context.Context, idemKey string) (accountID string, live bool, err error)
	// OnboardingLink is a single-use link to Stripe's sign-up pages. It
	// returns ErrAccountLost when we no longer have access to the account.
	OnboardingLink(ctx context.Context, accountID, returnURL, refreshURL string) (url string, expiresAt time.Time, err error)
	// ParseConnectWebhook checks the signature first, then reads the event.
	// ok = false: an event we don't use. err: a bad signature or body.
	ParseConnectWebhook(r *http.Request, body []byte) (ev ConnectEvent, ok bool, err error)
}

// AccountChange is what an account event from Stripe Connect means for us.
type AccountChange string

const (
	AccountReady AccountChange = "ready" // Stripe lets the shop take card payments
	AccountLost  AccountChange = "lost"  // the shop disconnected us in Stripe
)

// ConnectEvent is one event from the platform's Connect webhook: an
// account change, or a payment event as a shop's own webhook sends them.
type ConnectEvent struct {
	ID      string
	Account string        // the shop's Stripe account (acct_…)
	Change  AccountChange // set for account events
	Payment Event         // set for payment events (Change is "")
}

// OnboardingLink is where the owner goes to finish Stripe's sign-up.
type OnboardingLink struct {
	URL       string
	ExpiresAt time.Time
}

// Stripe sends the owner back to these portal pages. Fixed here, never
// from the request, so they can't be pointed at another site.
const (
	stripeReturnPath  = "/vendor/payments/stripe/return"
	stripeRefreshPath = "/vendor/payments/stripe/refresh"
)

// ErrOnboardingOff: this server has no Stripe Connect set up (answer 404).
var ErrOnboardingOff = errors.New("stripe onboarding is not enabled")

// ErrAccountLost: the shop disconnected the platform in Stripe, so we can't
// reach its account any more. Sign-up starts again with a new account.
var ErrAccountLost = errors.New("stripe account no longer reachable")

// ErrAlreadyConnected: the vendor's Stripe account already takes payments
// (answer 409). Nothing to sign up for.
var ErrAlreadyConnected = errors.New("stripe account already connected")

// WithOnboarding turns on Stripe Connect sign-up. portalBaseURL is where
// the vendor portal runs (PORTAL_BASE_URL).
func (s *Service) WithOnboarding(o Onboarder, portalBaseURL string) *Service {
	s.onboarder = o
	s.portalBaseURL = strings.TrimSuffix(portalBaseURL, "/")
	return s
}

// StartStripeOnboarding gives the owner a fresh Stripe sign-up link. It
// makes the vendor's Stripe account first, only if the vendor has none.
// Coming back from Stripe changes nothing here: the account turns active
// only when Stripe's event says it can take payments (MV-99).
func (s *Service) StartStripeOnboarding(ctx context.Context, vendorID, userID uuid.UUID) (OnboardingLink, error) {
	fake := s.onboarder != nil && s.onboarder.Provider() == fakeProvider
	if s.onboarder == nil || (s.portalBaseURL == "" && !fake) {
		return OnboardingLink{}, ErrOnboardingOff
	}
	accountID, err := s.connectAccountFor(ctx, vendorID, userID, "")
	if err != nil {
		return OnboardingLink{}, err
	}
	if fake {
		// The fake has no sign-up pages or webhook: the shop is ready at
		// once, and the owner goes straight back to the portal (a path on
		// the portal itself, so no PORTAL_BASE_URL is needed).
		ready := ConnectEvent{ID: "fake_ready_" + accountID, Account: accountID, Change: AccountReady}
		if err := s.applyConnectEvent(ctx, fakeProvider, ready); err != nil {
			return OnboardingLink{}, err
		}
		return OnboardingLink{URL: stripeReturnPath, ExpiresAt: s.now().Add(time.Hour)}, nil
	}
	link := func() (string, time.Time, error) {
		return s.onboarder.OnboardingLink(ctx, accountID,
			s.portalBaseURL+stripeReturnPath, s.portalBaseURL+stripeRefreshPath)
	}
	url, expiresAt, err := link()
	if errors.Is(err, ErrAccountLost) {
		// The shop cut us off in Stripe: that account is gone for good.
		if accountID, err = s.connectAccountFor(ctx, vendorID, userID, accountID); err != nil {
			return OnboardingLink{}, err
		}
		url, expiresAt, err = link()
	}
	if err != nil {
		return OnboardingLink{}, fmt.Errorf("stripe onboarding: link: %w: %w", ErrProviderUnavailable, err)
	}
	return OnboardingLink{URL: url, ExpiresAt: expiresAt}, nil
}

// connectAccountFor returns the vendor's Stripe account id, making the
// account and its 'connecting' row if needed. A per-vendor lock makes a
// second click wait for the first and then reuse its account. lost is an
// account Stripe says we can't reach any more ("" = none): it's never
// reused, and its rows are turned off.
//
// This breaks the service's "no provider call in a transaction" rule on
// purpose: the lock holds no rows, and making an account isn't a charge.
// If the commit fails after Stripe made the account, the retry sends the
// same idempotency key and gets the same account back.
func (s *Service) connectAccountFor(ctx context.Context, vendorID, userID uuid.UUID, lost string) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.queries.WithTx(tx)

	if err := q.LockVendorStripeOnboarding(ctx, vendorID); err != nil {
		return "", fmt.Errorf("stripe onboarding: lock: %w", err)
	}
	provider := s.onboarder.Provider()
	existing, err := q.GetVendorConnectAccount(ctx, db.GetVendorConnectAccountParams{VendorID: vendorID, Provider: provider})
	found := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("stripe onboarding: find account: %w", err)
	}
	reusable := found && existing.ProviderAccountID != lost
	switch {
	case reusable && existing.Status == "active":
		return "", ErrAlreadyConnected
	case reusable && existing.Status != "disabled":
		// Sign-up not finished, or Stripe turned it off: same account,
		// new link. (Also when another click already replaced lost.)
		return existing.ProviderAccountID, nil
	}

	// No unfinished account: reuse the one the owner turned off before,
	// else ask Stripe for a new one. After a lost account the key names
	// it, or Stripe would hand the lost account back for 24 hours.
	accountID, live := existing.ProviderAccountID, existing.Live
	if !reusable {
		key := "connect-account-" + vendorID.String()
		if lost != "" {
			key += "-" + lost
		}
		accountID, live, err = s.onboarder.CreateAccount(ctx, key)
		if err != nil {
			return "", fmt.Errorf("stripe onboarding: create account: %w: %w", ErrProviderUnavailable, err)
		}
	}
	if lost != "" {
		if err := q.DisableLostConnectAccount(ctx, db.DisableLostConnectAccountParams{
			VendorID: vendorID, ProviderAccountID: lost,
		}); err != nil {
			return "", fmt.Errorf("stripe onboarding: retire lost account: %w", err)
		}
	}
	if err := q.CreateVendorConnectAccount(ctx, db.CreateVendorConnectAccountParams{
		VendorID:          vendorID,
		Provider:          provider,
		Live:              live,
		ProviderAccountID: accountID,
		CreatedBy:         pgtype.UUID{Bytes: userID, Valid: userID != uuid.Nil},
	}); err != nil {
		return "", fmt.Errorf("stripe onboarding: save account: %w", err)
	}
	return accountID, tx.Commit(ctx)
}
