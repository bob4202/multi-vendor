package stripe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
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
	// key. The client's backends add it to every call (onAccount).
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
			client:        stripeapi.NewClient(platformKey, stripeapi.WithBackends(accountBackends(quietBackends, c.ProviderAccountID))),
			webhookSecret: connectWebhookSecret,
			live:          isLiveKey(platformKey),
			account:       c.ProviderAccountID,
		}, nil
	}
}

// accountBackends sends every request on behalf of the shop's account (the
// Stripe-Account header): direct charges, so the shop is the seller and the
// money lands in its balance. Set here, once, so no call can forget it and
// take a payment into the platform's own account.
func accountBackends(b *stripeapi.Backends, account string) *stripeapi.Backends {
	on := func(inner stripeapi.Backend) stripeapi.Backend { return onAccount{inner, account} }
	return &stripeapi.Backends{API: on(b.API), Connect: on(b.Connect), Uploads: on(b.Uploads), MeterEvents: on(b.MeterEvents)}
}

// onAccount adds the shop's account to each request. A request without
// params can't carry it, so it's refused rather than sent as the platform.
type onAccount struct {
	inner   stripeapi.Backend
	account string
}

var errNoParams = errors.New("stripe: request without params can't name the shop's account")

func (b onAccount) params(p *stripeapi.Params) error {
	if p == nil {
		return errNoParams
	}
	p.SetStripeAccount(b.account)
	return nil
}

func (b onAccount) Call(method, path, key string, params stripeapi.ParamsContainer, v stripeapi.LastResponseSetter) error {
	if params == nil { // stripe-go always sends params; refuse if not
		return errNoParams
	}
	if err := b.params(params.GetParams()); err != nil {
		return err
	}
	return b.inner.Call(method, path, key, params, v)
}

func (b onAccount) CallStreaming(method, path, key string, params stripeapi.ParamsContainer, v stripeapi.StreamingLastResponseSetter) error {
	if params == nil { // stripe-go always sends params; refuse if not
		return errNoParams
	}
	if err := b.params(params.GetParams()); err != nil {
		return err
	}
	return b.inner.CallStreaming(method, path, key, params, v)
}

func (b onAccount) CallRaw(method, path, key string, body []byte, params *stripeapi.Params, v stripeapi.LastResponseSetter) error {
	if err := b.params(params); err != nil {
		return err
	}
	return b.inner.CallRaw(method, path, key, body, params, v)
}

func (b onAccount) CallMultipart(method, path, key, boundary string, body *bytes.Buffer, params *stripeapi.Params, v stripeapi.LastResponseSetter) error {
	if err := b.params(params); err != nil {
		return err
	}
	return b.inner.CallMultipart(method, path, key, boundary, body, params, v)
}

func (b onAccount) SetMaxNetworkRetries(n int64) { b.inner.SetMaxNetworkRetries(n) }

// fail turns a Stripe error into ours. On a Connect account a 401 or 403 is
// about our platform key, not the shop, so it must not turn the shop's card
// payments off: it stays a plain error, retried and alerted as a failed job.
// Only account_invalid means the shop disconnected us (PAY-28 "revoked").
func (s *Stripe) fail(op string, err error) error {
	var se *stripeapi.Error
	if s.account == "" || !errors.As(err, &se) {
		return stripeError(op, err)
	}
	if se.Code == stripeapi.ErrorCodeAccountInvalid {
		return fmt.Errorf("stripe: %s: %s: %w", op, se.Code, payment.ErrInvalidCredentials)
	}
	if se.HTTPStatusCode == http.StatusUnauthorized || se.HTTPStatusCode == http.StatusForbidden {
		return fmt.Errorf("stripe: %s: platform key refused (%d): %s", op, se.HTTPStatusCode, se.Msg)
	}
	return stripeError(op, err)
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
		return payment.Session{}, s.fail(opCreateSession, err)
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
		return payment.Event{}, false, s.fail(opCheckSession, err)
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
		return s.fail(opCapture, err)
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
		return s.fail(opVoid, err)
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
		return "", s.fail(opRefund, err)
	}
	return result.ID, nil
}
