package stripe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	stripeapi "github.com/stripe/stripe-go/v87"

	"ecommerce/backend/internal/payment"
)

const (
	opCreateAccount  = "create connect account"
	opOnboardingLink = "create onboarding link"
)

var _ payment.Onboarder = (*Onboarder)(nil)

// Onboarder is the platform's side of Stripe Connect: signing shops up
// with the platform's key, and reading the one Connect webhook.
type Onboarder struct {
	client        *stripeapi.Client
	live          bool
	webhookSecret string // STRIPE_CONNECT_WEBHOOK_SECRET
}

func (o *Onboarder) Provider() string { return "stripe" }

func NewOnboarder(platformKey, connectWebhookSecret string) *Onboarder {
	return &Onboarder{
		client:        stripeapi.NewClient(platformKey, stripeapi.WithBackends(quietBackends)),
		live:          isLiveKey(platformKey),
		webhookSecret: connectWebhookSecret,
	}
}

// CreateAccount makes the shop's account with Stripe's Accounts v2 (Stripe
// refuses new Connect accounts on v1). It's what v1 called a Standard
// account: the shop owns it and its money, signs in to its own Stripe
// dashboard, and pays Stripe's fees and its own losses. Stripe asks for
// the details on its sign-up pages.
func (o *Onboarder) CreateAccount(ctx context.Context, idemKey string) (string, bool, error) {
	params := accountParams()
	params.SetIdempotencyKey(idemKey)
	acct, err := o.client.V2CoreAccounts.Create(ctx, params)
	if err != nil {
		return "", false, stripeError(opCreateAccount, err)
	}
	return acct.ID, o.live, nil
}

// accountParams is kept apart from CreateAccount so a test can check it
// without calling Stripe.
func accountParams() *stripeapi.V2CoreAccountCreateParams {
	return &stripeapi.V2CoreAccountCreateParams{
		Dashboard: stripeapi.String("full"),
		Identity:  &stripeapi.V2CoreAccountCreateIdentityParams{Country: stripeapi.String("gb")},
		Defaults: &stripeapi.V2CoreAccountCreateDefaultsParams{
			Responsibilities: &stripeapi.V2CoreAccountCreateDefaultsResponsibilitiesParams{
				FeesCollector:   stripeapi.String("stripe"), // the shop pays Stripe's fees
				LossesCollector: stripeapi.String("stripe"), // not the platform
			},
		},
		Configuration: &stripeapi.V2CoreAccountCreateConfigurationParams{
			Merchant: &stripeapi.V2CoreAccountCreateConfigurationMerchantParams{
				Capabilities: &stripeapi.V2CoreAccountCreateConfigurationMerchantCapabilitiesParams{
					CardPayments: &stripeapi.V2CoreAccountCreateConfigurationMerchantCapabilitiesCardPaymentsParams{
						Requested: stripeapi.Bool(true),
					},
				},
			},
		},
	}
}

func (o *Onboarder) OnboardingLink(ctx context.Context, accountID, returnURL, refreshURL string) (string, time.Time, error) {
	link, err := o.client.V2CoreAccountLinks.Create(ctx, &stripeapi.V2CoreAccountLinkCreateParams{
		Account: stripeapi.String(accountID),
		UseCase: &stripeapi.V2CoreAccountLinkCreateUseCaseParams{
			Type: stripeapi.String("account_onboarding"),
			AccountOnboarding: &stripeapi.V2CoreAccountLinkCreateUseCaseAccountOnboardingParams{
				ReturnURL:  stripeapi.String(returnURL),
				RefreshURL: stripeapi.String(refreshURL),
			},
		},
	})
	var se *stripeapi.Error
	if errors.As(err, &se) && se.Code == stripeapi.ErrorCodeAccountInvalid {
		return "", time.Time{}, fmt.Errorf("stripe: %s: %w", opOnboardingLink, payment.ErrAccountLost)
	}
	if err != nil {
		return "", time.Time{}, stripeError(opOnboardingLink, err)
	}
	return link.URL, link.ExpiresAt.UTC(), nil
}

// connectWebhookEvents: what the platform's one Connect webhook must
// subscribe to, set in Stripe's dashboard ("Events on connected accounts").
// The payment events plus the two account events. Adding one? Add its case
// to ParseConnectWebhook or paymentEvent too.
var connectWebhookEvents = append(slices.Clone(webhookEvents),
	stripeapi.EventTypeAccountUpdated,
	stripeapi.EventTypeAccountApplicationDeauthorized,
)

// ParseConnectWebhook checks one event from the platform's Connect webhook
// with the platform's secret, before anything else is read, then says
// which shop's account it's from and what it means.
func (o *Onboarder) ParseConnectWebhook(r *http.Request, body []byte) (payment.ConnectEvent, bool, error) {
	e, err := verifyWebhook(r, body, o.webhookSecret)
	if err != nil {
		return payment.ConnectEvent{}, false, err
	}
	if e.Account == "" {
		return payment.ConnectEvent{}, false, nil // about the platform itself, not a shop
	}
	ce := payment.ConnectEvent{ID: e.ID, Account: e.Account}

	switch e.Type {
	case stripeapi.EventTypeAccountUpdated:
		var a stripeapi.Account
		if err := json.Unmarshal(e.Data.Raw, &a); err != nil {
			return payment.ConnectEvent{}, false, fmt.Errorf("stripe webhook %s: decode account: %w", e.ID, err)
		}
		// Ready once Stripe lets the shop take card payments; any other
		// update (details still missing) changes nothing for us.
		if !a.ChargesEnabled {
			return payment.ConnectEvent{}, false, nil
		}
		ce.Change = payment.AccountReady
		return ce, true, nil
	case stripeapi.EventTypeAccountApplicationDeauthorized:
		ce.Change = payment.AccountLost // the shop disconnected us in Stripe
		return ce, true, nil
	}

	ev, ok, err := paymentEvent(e, body)
	if err != nil || !ok {
		return payment.ConnectEvent{}, ok, err
	}
	ce.Payment = ev
	return ce, true, nil
}
