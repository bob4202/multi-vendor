package stripe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	stripeapi "github.com/stripe/stripe-go/v87"

	"ecommerce/backend/internal/payment"
)

var _ payment.Provider = (*Stripe)(nil)

type Stripe struct {
	client        *stripeapi.Client
	webhookSecret string
	live          bool // from the key's prefix, see isLiveKey
	// account is the shop's Connect account (acct_…), or "" for a pasted
	// key. Connect 3 (MV-98) sends every call on its behalf.
	account string
}

// quietBackends stops stripe-go printing its own "[ERROR] Request error"
// line for every error Stripe returns (a declined card, an expired hold).
// Those lines bypass our logger and carry a masked key; we log what matters
// ourselves. The backends hold no key (each client keeps its own), so one
// set is shared by every shop's client.
var quietBackends = stripeapi.NewBackendsWithConfig(&stripeapi.BackendConfig{
	LeveledLogger: &stripeapi.LeveledLogger{Level: stripeapi.LevelNull},
})

// NewFactory builds Stripe providers for one platform. A Connect account
// (c.ProviderAccountID set) uses the platform's key; a pasted-key account
// still uses its own until Connect 5 (MV-100).
func NewFactory(platformKey, connectWebhookSecret string) payment.Factory {
	return func(c payment.Credentials) (payment.Provider, error) {
		if c.ProviderAccountID == "" {
			return New(c)
		}
		if platformKey == "" {
			return nil, errors.New("stripe platform key not configured")
		}
		return &Stripe{
			client:        stripeapi.NewClient(platformKey, stripeapi.WithBackends(quietBackends)),
			webhookSecret: connectWebhookSecret,
			live:          isLiveKey(platformKey),
			account:       c.ProviderAccountID,
		}, nil
	}
}

func New(c payment.Credentials) (payment.Provider, error) {
	if c.SecretKey == "" {
		return nil, errors.New("stripe api key not configured")
	}

	return &Stripe{
		client:        stripeapi.NewClient(c.SecretKey, stripeapi.WithBackends(quietBackends)),
		webhookSecret: c.WebhookSecret,
		live:          isLiveKey(c.SecretKey),
	}, nil
}

// isLiveKey reads live or test from the key itself, not from what the shop
// told us. Anything that isn't a test key counts as live, so a key we don't
// recognise can't slip through as a test one.
func isLiveKey(key string) bool {
	return !strings.HasPrefix(key, "sk_test_") && !strings.HasPrefix(key, "rk_test_")
}

func (s *Stripe) Name() string { return "stripe" }

func (s *Stripe) CreateSession(ctx context.Context, in payment.SessionInput) (payment.Session, error) {
	param := sessionParams(in)

	param.SetIdempotencyKey(in.PaymentID.String())
	param.AddMetadata("payment_id", in.PaymentID.String())

	result, err := s.client.V1CheckoutSessions.Create(ctx, param)
	if err != nil {
		return payment.Session{}, stripeError(opCreateSession, err)
	}

	return payment.Session{
		ProviderRef: result.ID,
		RedirectURL: result.URL,
	}, nil
}

// sessionParams builds the Checkout Session request. Kept apart from
// CreateSession so a test can check it without calling Stripe.
func sessionParams(in payment.SessionInput) *stripeapi.CheckoutSessionCreateParams {
	// Stripe refuses expires_at under 30 minutes from now; 31 leaves a margin.
	// Send our deadline, unless it's earlier than Stripe allows.
	earliest := time.Now().Add(31 * time.Minute)
	expiresAt := in.ExpiresAt
	if expiresAt.Before(earliest) {
		expiresAt = earliest
	}

	param := &stripeapi.CheckoutSessionCreateParams{
		SuccessURL:    stripeapi.String(in.SuccessURL),
		CancelURL:     stripeapi.String(in.CancelURL),
		CustomerEmail: stripeapi.String(in.Email),

		PaymentIntentData: &stripeapi.CheckoutSessionCreatePaymentIntentDataParams{
			CaptureMethod: stripeapi.String(stripeapi.PaymentIntentCaptureMethodManual),
			Metadata: map[string]string{
				"payment_id": in.PaymentID.String(),
			},
		},
		Mode: stripeapi.String(stripeapi.CheckoutSessionModePayment),
		LineItems: []*stripeapi.CheckoutSessionCreateLineItemParams{
			{
				PriceData: &stripeapi.CheckoutSessionCreateLineItemPriceDataParams{
					Currency:   stripeapi.String(in.Currency),
					UnitAmount: stripeapi.Int64(in.Amount),
					ProductData: &stripeapi.CheckoutSessionCreateLineItemPriceDataProductDataParams{
						Name: stripeapi.String(in.Reference),
					},
				},
				Quantity: stripeapi.Int64(1),
			},
		},
		// Card only, whatever the shop turns on in Stripe. Apple Pay and
		// Google Pay are cards to Stripe, so they still show.
		AllowedPaymentMethodTypes: stripeapi.StringSlice([]string{"card"}),
		ExpiresAt:                 stripeapi.Int64(expiresAt.Unix()),
	}
	return param
}

// CheckSession looks up a Checkout Session whose webhook never came and says
// what the webhook would have: the same rules as ParseWebhook, so the hold
// only counts once the payment intent is really waiting to be captured.
func (s *Stripe) CheckSession(ctx context.Context, sessionID string) (payment.Event, bool, error) {
	params := &stripeapi.CheckoutSessionRetrieveParams{}
	params.AddExpand("payment_intent") // otherwise only its id comes back
	cs, err := s.client.V1CheckoutSessions.Retrieve(ctx, sessionID, params)
	if err != nil {
		return payment.Event{}, false, stripeError(opCheckSession, err)
	}
	pi := cs.PaymentIntent // nil until the customer has tried to pay

	var kind payment.EventKind
	var amount int64
	switch cs.Status {
	case stripeapi.CheckoutSessionStatusOpen:
		return payment.Event{}, false, nil // the customer can still pay
	case stripeapi.CheckoutSessionStatusExpired:
		kind = payment.EventExpired
	case stripeapi.CheckoutSessionStatusComplete:
		// Same rule as amount_capturable_updated in ParseWebhook.
		if pi == nil || pi.Status != stripeapi.PaymentIntentStatusRequiresCapture || pi.AmountCapturable <= 0 {
			// Finished at Stripe but no hold yet (e.g. still being
			// confirmed): nothing to apply, look again next round.
			return payment.Event{}, false, nil
		}
		kind = payment.EventAuthorised
		amount = pi.AmountCapturable
	default:
		return payment.Event{}, false, fmt.Errorf("stripe: %s %s: unknown status %q", opCheckSession, sessionID, cs.Status)
	}

	paymentID, err := uuid.Parse(cs.Metadata["payment_id"])
	if err != nil {
		return payment.Event{}, false, fmt.Errorf("stripe: %s %s: no payment_id: %w", opCheckSession, sessionID, err)
	}
	ev := payment.Event{
		// Session plus outcome: a repeat check is deduped in payment_events.
		ID:          "check_" + cs.ID + "_" + string(kind),
		Kind:        kind,
		PaymentID:   paymentID,
		ProviderRef: cs.ID,
		Amount:      amount,
	}
	if pi != nil {
		ev.PaymentRef = pi.ID // what Capture and Void need later
	}
	return ev, true, nil
}

func (s *Stripe) Capture(ctx context.Context, ref string, amount int64, idemKey string) error {
	param := &stripeapi.PaymentIntentCaptureParams{
		AmountToCapture: stripeapi.Int64(amount),
	}
	param.SetIdempotencyKey(idemKey)
	_, err := s.client.V1PaymentIntents.Capture(ctx, ref, param)
	if err != nil {
		return stripeError(opCapture, err)
	}
	return nil
}

func (s *Stripe) Void(ctx context.Context, ref string, idemKey string) error {
	param := &stripeapi.PaymentIntentCancelParams{}
	param.SetIdempotencyKey(idemKey)
	_, err := s.client.V1PaymentIntents.Cancel(ctx, ref, param)
	if alreadyCancelled(err) {
		return nil // nothing left to release
	}
	if err != nil {
		return stripeError(opVoid, err)
	}
	return nil
}

func (s *Stripe) Refund(ctx context.Context, ref string, amount int64, idemKey string) (string, error) {
	param := &stripeapi.RefundCreateParams{
		PaymentIntent: stripeapi.String(ref),
		Amount:        stripeapi.Int64(amount),
	}
	param.SetIdempotencyKey(idemKey)
	result, err := s.client.V1Refunds.Create(ctx, param)
	if err != nil {
		return "", stripeError(opRefund, err)
	}
	return result.ID, nil
}
