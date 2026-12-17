package stripe

import (
	"context"
	"errors"
	"fmt"
	"time"

	stripeapi "github.com/stripe/stripe-go/v87"

	"ecommerce/backend/internal/payment"
)

const (
	opCreateAccount  = "create connect account"
	opOnboardingLink = "create onboarding link"
)

var _ payment.Onboarder = (*Onboarder)(nil)

// Onboarder signs shops up for Stripe Connect with the platform's key.
type Onboarder struct {
	client *stripeapi.Client
	live   bool
}

func NewOnboarder(platformKey string) *Onboarder {
	return &Onboarder{
		client: stripeapi.NewClient(platformKey, stripeapi.WithBackends(quietBackends)),
		live:   isLiveKey(platformKey),
	}
}

// CreateAccount makes a Standard account: the shop owns it and its money,
// and signs in to its own Stripe dashboard. Stripe asks for the details.
func (o *Onboarder) CreateAccount(ctx context.Context, idemKey string) (string, bool, error) {
	params := &stripeapi.AccountCreateParams{Type: stripeapi.String("standard")}
	params.SetIdempotencyKey(idemKey)
	acct, err := o.client.V1Accounts.Create(ctx, params)
	if err != nil {
		return "", false, stripeError(opCreateAccount, err)
	}
	return acct.ID, o.live, nil
}

func (o *Onboarder) OnboardingLink(ctx context.Context, accountID, returnURL, refreshURL string) (string, time.Time, error) {
	link, err := o.client.V1AccountLinks.Create(ctx, &stripeapi.AccountLinkCreateParams{
		Account:    stripeapi.String(accountID),
		Type:       stripeapi.String("account_onboarding"),
		ReturnURL:  stripeapi.String(returnURL),
		RefreshURL: stripeapi.String(refreshURL),
	})
	var se *stripeapi.Error
	if errors.As(err, &se) && se.Code == stripeapi.ErrorCodeAccountInvalid {
		return "", time.Time{}, fmt.Errorf("stripe: %s: %w", opOnboardingLink, payment.ErrAccountLost)
	}
	if err != nil {
		return "", time.Time{}, stripeError(opOnboardingLink, err)
	}
	return link.URL, time.Unix(link.ExpiresAt, 0).UTC(), nil
}
