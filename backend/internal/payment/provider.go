package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
)

type Provider interface {
	Name() string // stripe, dojo and etc....

	CreateSession(ctx context.Context, in SessionInput) (Session, error)
	Capture(ctx context.Context, ref string, amount int64, idemKey string) error
	// CheckSession asks what became of a checkout session, for when its
	// webhook never came. ok is false while the session is still open
	// (nothing to apply yet); otherwise ev is the event the webhook would
	// have sent: authorised, failed or expired.
	CheckSession(ctx context.Context, sessionID string) (ev Event, ok bool, err error)

	Void(ctx context.Context, ref string, idemKey string) error
	Refund(ctx context.Context, ref string, amount int64, idemKey string) (refundRef string, err error)

	ParseWebhook(r *http.Request, body []byte) (ev Event, ok bool, err error)
}

type SessionInput struct {
	PaymentID  uuid.UUID
	Amount     int64  // amount in pence
	Currency   string // gbp
	Reference  string // shown on the card statement
	Email      string
	SuccessURL string
	CancelURL  string
	ExpiresAt  time.Time
}

type Session struct {
	ProviderRef string //Payment Provider Reference
	RedirectURL string
}

type EventKind string

const (
	EventAuthorised EventKind = "authorised"
	EventFailed     EventKind = "failed"
	EventExpired    EventKind = "expired"
	EventCaptured   EventKind = "captured"
	EventVoided     EventKind = "voided"
	EventRefunded   EventKind = "refunded"
)

type PaymentKind string

// This must match EXACTLY with the db const and you can check it in the 0012_payments.sql Line 84:
const (
	StatusCreated           PaymentKind = "created"
	StatusAuthorised        PaymentKind = "authorised"
	StatusFailed            PaymentKind = "failed"
	StatusExpired           PaymentKind = "expired"
	StatusCaptured          PaymentKind = "captured"
	StatusVoided            PaymentKind = "voided"
	StatusPartiallyRefunded PaymentKind = "partially_refunded"
	StatusRefunded          PaymentKind = "refunded"
	StatusCaptureFailed     PaymentKind = "capture_failed"
)

var (
	ErrNotCapturable      = errors.New("payment: not capturable")
	ErrRefundTooLarge     = errors.New("payment: refund too large")
	ErrAlreadyCaptured    = errors.New("payment: already captured")
	ErrNotRefundable      = errors.New("payment: not refundable")
	ErrInvalidCredentials = errors.New("payment: invalid credentials")
)

type Event struct {
	ID          string // provider's event id, for dedupe
	Kind        EventKind
	PaymentID   uuid.UUID // ours, sent to the provider as metadata
	ProviderRef string    // which session/intent
	PaymentRef  string    // the charge reference Capture/Void/Refund need
	Amount      int64
	// Refunded events: the one refund this event is about. RefundRef is the
	// same id Provider.Refund returns, so the job and the webhook count it
	// once. Amount is still the provider's running total.
	RefundRef    string
	RefundAmount int64
	Raw          []byte
	// Failed events: the provider's decline code, if it sent one.
	FailureCode string
}

type Credentials struct {
	AccountID     uuid.UUID // vendor_payment_accounts.id
	SecretKey     string
	WebhookSecret string
	Live          bool
	// ProviderAccountID is the shop's Stripe Connect account (acct_…).
	// Empty = a pasted-key account, until Connect 5 (MV-100) removes those.
	ProviderAccountID string
}

type Factory func(c Credentials) (Provider, error)
type Registry map[string]Factory

type AccountInfo struct {
	DisplayName string // business name from the provider
	Live        bool   // live key or test key
}

type Connector interface {
	VerifyCredentials(ctx context.Context) (AccountInfo, error)
	RegisterWebhook(ctx context.Context, url string) (webhookID, secret string, err error)
	DeleteWebhook(ctx context.Context, webhookID string) error
}

// build makes the provider for one account row. A Connect row (its shop's
// provider account set) has no keys of its own: the platform key acts for
// the shop. A pasted-key row decrypts its keys; hookEnc may be nil.
func (s *Service) build(provider string, id uuid.UUID, live bool, keyEnc, hookEnc []byte, providerAccount *string) (Provider, error) {
	c := Credentials{AccountID: id, Live: live}
	if providerAccount != nil {
		c.ProviderAccountID = *providerAccount
		return s.providers.Build(provider, c)
	}
	var err error
	if c.SecretKey, err = s.secret.Decrypt(keyEnc); err != nil {
		return nil, fmt.Errorf("decrypt secret key for account %s: %w", id, err)
	}
	if hookEnc != nil {
		if c.WebhookSecret, err = s.secret.Decrypt(hookEnc); err != nil {
			return nil, fmt.Errorf("decrypt webhook secret for account %s: %w", id, err)
		}
	}
	return s.providers.Build(provider, c)
}
