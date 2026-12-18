package fake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"ecommerce/backend/internal/payment"
)

// Compile-time checks: the compiler complains here if a method is missing.
var _ payment.Provider = (*Fake)(nil)

// charge is what the fake remembers about ONE payment.
type charge struct {
	authorizedAmount int64 // the hold placed by CreateSession
	capturedAmount   int64 // amount captured so far (0 = not captured yet)
	refundedAmount   int64
	voided           bool
	// What became of the checkout session, for CheckSession. Empty means
	// the customer hasn't finished paying yet (still open).
	outcome payment.EventKind
}

// The service builds a brand new Fake for every call, so the "provider's
// memory" has to live here, outside the struct. It plays the role of
// Stripe's servers.
var (
	mu       sync.Mutex
	charges  = map[string]*charge{} // key: provider ref
	done     = map[string]string{}  // key: idempotency key, value: what we answered
	failNext error                  // set by FailNext, used once
)

// FailNext makes the next CreateSession, Capture, Void or Refund call return
// err, then clears itself. Tests use it to check retries.
func FailNext(err error) {
	mu.Lock()
	defer mu.Unlock()
	failNext = err
}

// Reset forgets everything. Call it at the start of each test.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	charges = map[string]*charge{}
	done = map[string]string{}
	failNext = nil
}

// SetSessionOutcome decides what CheckSession will report for a session:
// payment.EventAuthorised (paid), EventFailed or EventExpired. Tests use it
// to play a customer whose webhook got lost.
func SetSessionOutcome(ref string, kind payment.EventKind) {
	mu.Lock()
	defer mu.Unlock()
	c, ok := charges[ref]
	if !ok {
		panic("fake: SetSessionOutcome for unknown session " + ref) // a bug in the test
	}
	c.outcome = kind
}

// takeFailure returns the injected error once. The caller must hold mu.
func takeFailure() error {
	err := failNext
	failNext = nil
	return err
}

// Fake acts for one shop account, like Stripe Connect. Its memory of
// charges is shared (see charges), so it needs nothing from Credentials.
type Fake struct{}

// New is the factory you register in the registry.
func New(c payment.Credentials) (payment.Provider, error) {
	return &Fake{}, nil
}

func (f *Fake) Name() string { return "fake" }

func (f *Fake) CreateSession(ctx context.Context, in payment.SessionInput) (payment.Session, error) {
	mu.Lock()
	defer mu.Unlock()
	if err := takeFailure(); err != nil {
		return payment.Session{}, err
	}

	// Same payment ID gives the same ref, so a retry never makes a second hold.
	ref := "fake_" + in.PaymentID.String()
	if _, ok := charges[ref]; !ok {
		charges[ref] = &charge{authorizedAmount: in.Amount}
	}
	// The Pay / Decline page (httpapi/fakepay.go) sends the customer back
	// to these, like the provider's hosted page would.
	back := url.Values{"success": {in.SuccessURL}, "cancel": {in.CancelURL}}
	return payment.Session{
		ProviderRef: ref,
		RedirectURL: "http://localhost:8080/fake-pay/" + ref + "?" + back.Encode(),
	}, nil
}

func (f *Fake) CheckSession(ctx context.Context, sessionID string) (payment.Event, bool, error) {
	mu.Lock()
	defer mu.Unlock()
	if err := takeFailure(); err != nil {
		return payment.Event{}, false, err
	}

	c, ok := charges[sessionID]
	if !ok {
		return payment.Event{}, false, fmt.Errorf("fake check session %s: no such session", sessionID)
	}
	if c.outcome == "" {
		return payment.Event{}, false, nil // still open: nothing to apply yet
	}

	// CreateSession made the ref from our payment id, so read it back.
	pid, err := uuid.Parse(strings.TrimPrefix(sessionID, "fake_"))
	if err != nil {
		return payment.Event{}, false, fmt.Errorf("fake check session %s: %w", sessionID, err)
	}
	return payment.Event{
		// Same session and outcome give the same id, so a repeat check is
		// deduped in payment_events like a repeated webhook.
		ID:          "fake_check_" + sessionID + "_" + string(c.outcome),
		Kind:        c.outcome,
		PaymentID:   pid,
		ProviderRef: sessionID,
		PaymentRef:  sessionID, // the fake captures by the same ref (see ParseWebhook)
		Amount:      c.authorizedAmount,
	}, true, nil
}

func (f *Fake) Capture(ctx context.Context, ref string, amount int64, idemKey string) error {
	mu.Lock()
	defer mu.Unlock()
	if err := takeFailure(); err != nil {
		return err
	}
	if _, seen := done[idemKey]; seen {
		return nil // a retry of a call that already worked
	}
	if amount <= 0 {
		return fmt.Errorf("fake capture %s: amount must be positive", ref)
	}

	c, ok := charges[ref]
	switch {
	case !ok || c.voided:
		return fmt.Errorf("fake capture %s: %w", ref, payment.ErrNotCapturable)
	case c.capturedAmount > 0:
		return fmt.Errorf("fake capture %s: %w", ref, payment.ErrAlreadyCaptured)
	case amount > c.authorizedAmount:
		return fmt.Errorf("fake capture %s: amount %d above hold %d: %w",
			ref, amount, c.authorizedAmount, payment.ErrNotCapturable)
	}

	c.capturedAmount = amount
	done[idemKey] = "captured"
	return nil
}

func (f *Fake) Void(ctx context.Context, ref string, idemKey string) error {
	mu.Lock()
	defer mu.Unlock()
	if err := takeFailure(); err != nil {
		return err
	}
	if _, seen := done[idemKey]; seen {
		return nil
	}

	c, ok := charges[ref]
	switch {
	case !ok:
		return fmt.Errorf("fake void %s: %w", ref, payment.ErrNotCapturable)
	case c.capturedAmount > 0:
		// Too late to void: the money is taken, so the service should refund.
		return fmt.Errorf("fake void %s: %w", ref, payment.ErrAlreadyCaptured)
	}

	c.voided = true
	done[idemKey] = "voided"
	return nil
}

func (f *Fake) Refund(ctx context.Context, ref string, amount int64, idemKey string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if err := takeFailure(); err != nil {
		return "", err
	}
	if r, seen := done[idemKey]; seen {
		return r, nil // same key gives the same refund ref
	}
	if amount <= 0 {
		return "", fmt.Errorf("fake refund %s: amount must be positive", ref)
	}

	c, ok := charges[ref]
	if !ok || c.capturedAmount == 0 {
		return "", fmt.Errorf("fake refund %s: %w", ref, payment.ErrNotRefundable)
	}
	if amount > c.capturedAmount-c.refundedAmount {
		return "", fmt.Errorf("fake refund %s: %w", ref, payment.ErrRefundTooLarge)
	}

	c.refundedAmount += amount
	refundRef := "fake_refund_" + idemKey
	done[idemKey] = refundRef
	return refundRef, nil
}

// webhookBody is the fake's event format, as tests write them. Only id,
// kind and payment_id are required.
type webhookBody struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	PaymentID   string `json:"payment_id"`
	ProviderRef string `json:"provider_ref"`
	PaymentRef  string `json:"payment_ref"`
	Amount      int64  `json:"amount"`
	// Refunded events: the one refund, as Refund returned it.
	RefundRef    string `json:"refund_ref"`
	RefundAmount int64  `json:"refund_amount"`
	// Failed events: the decline code, like Stripe's.
	FailureCode string `json:"failure_code"`
}

// ParseEvent reads one fake event. ok = false: a kind we don't use.
func ParseEvent(body []byte) (payment.Event, bool, error) {
	var b webhookBody
	if err := json.Unmarshal(body, &b); err != nil {
		return payment.Event{}, false, fmt.Errorf("fake: bad body: %w", err)
	}
	// Like Stripe's refund.created, a refund may carry only the payment
	// ref (a refund made outside our app): no payment_id needed then.
	isRefund := payment.EventKind(b.Kind) == payment.EventRefunded || payment.EventKind(b.Kind) == payment.EventRefundFailed
	refundByRef := isRefund && b.PaymentID == "" && b.PaymentRef != ""
	var pid uuid.UUID
	if !refundByRef {
		var err error
		pid, err = uuid.Parse(b.PaymentID)
		if err != nil {
			return payment.Event{}, false, errors.New("fake: missing id or payment_id")
		}
	}
	if b.ID == "" {
		return payment.Event{}, false, errors.New("fake: missing id or payment_id")
	}

	switch payment.EventKind(b.Kind) {
	case payment.EventAuthorised, payment.EventFailed, payment.EventExpired,
		payment.EventCaptured, payment.EventVoided, payment.EventRefunded, payment.EventRefundFailed:
		// one of ours: carry on
	default:
		return payment.Event{}, false, nil // not an event we care about: ignore it
	}

	// Handy defaults, so a hand-written test webhook can leave the refs out.
	if b.ProviderRef == "" && !refundByRef {
		b.ProviderRef = "fake_" + pid.String()
	}
	if b.PaymentRef == "" {
		b.PaymentRef = b.ProviderRef
	}

	return payment.Event{
		ID:           b.ID,
		Kind:         payment.EventKind(b.Kind),
		PaymentID:    pid,
		ProviderRef:  b.ProviderRef,
		PaymentRef:   b.PaymentRef,
		Amount:       b.Amount,
		RefundRef:    b.RefundRef,
		RefundAmount: b.RefundAmount,
		FailureCode:  b.FailureCode,
		Raw:          body, // already valid JSON, so it fits payment_events.payload
	}, true, nil
}

// Onboarder acts like Stripe Connect sign-up, for servers without Stripe:
// the shop gets a fake account, and payment.Service turns it on at once.
type Onboarder struct{}

var _ payment.Onboarder = Onboarder{}

func (Onboarder) Provider() string { return "fake" }

// CreateAccount: the same key gives the same account, like Stripe's
// idempotency keys.
func (Onboarder) CreateAccount(_ context.Context, idemKey string) (string, bool, error) {
	sum := sha256.Sum256([]byte(idemKey))
	return "acct_fake_" + hex.EncodeToString(sum[:8]), false, nil
}

// OnboardingLink: no sign-up pages, so straight back to the portal.
func (Onboarder) OnboardingLink(_ context.Context, _, returnURL, _ string) (string, time.Time, error) {
	return returnURL, time.Now().Add(time.Hour), nil
}

// ParseConnectWebhook: the fake has no webhook. Its events come from its
// own Pay page, in-process (payment.Service.SimulateFakeEvent).
func (Onboarder) ParseConnectWebhook(*http.Request, []byte) (payment.ConnectEvent, bool, error) {
	return payment.ConnectEvent{}, false, errors.New("fake: no Connect webhook")
}
