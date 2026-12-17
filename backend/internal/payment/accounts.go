package payment

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

// ConnectInput is what the owner sends (PUT /v1/vendor/payments).
type ConnectInput struct {
	VendorID  uuid.UUID
	UserID    uuid.UUID // recorded as created_by; uuid.Nil = not a portal user
	Provider  string
	SecretKey string
}

// Account is what the portal sees: never the key, only its last 4.
type Account struct {
	ID          uuid.UUID
	Provider    string
	Connect     bool // Stripe Connect; false = a pasted key (until MV-100)
	Live        bool
	DisplayName string
	KeyLast4    string // "" for a Connect account
	Status      string
	LastError   string
	ConnectedAt time.Time
}

// Issue is one field the owner got wrong.
type Issue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError means the owner's input was refused (answer 422 with the
// issues). Any other error from ConnectAccount is ours or the provider's.
type ValidationError struct {
	Issues []Issue
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%d validation issue(s)", len(e.Issues))
}

func invalid(field, message string) error {
	return &ValidationError{Issues: []Issue{{Field: field, Message: message}}}
}

// ErrConnectConflict: another connect for the same vendor finished first
// (answer 409). Our account was cleaned up; the owner can try again.
var ErrConnectConflict = errors.New("payment account: another connect finished first")

// errNoLongerConnecting: activateAccount found the account already on, off
// or replaced by the time it ran.
var errNoLongerConnecting = errors.New("account is no longer connecting")

// ErrProviderUnavailable: the provider didn't answer or failed on its side
// (answer 502). Nothing is the owner's fault; they can try again.
var ErrProviderUnavailable = errors.New("payment provider unavailable")

// minKeyLength stops obvious junk before we call the provider, and makes
// sure there are 4 characters to keep as key_last4.
const minKeyLength = 8

// ConnectAccount checks the owner's key with the provider and saves it,
// encrypted, as a 'connecting' account. Nothing is saved unless the
// provider accepts the key.
func (s *Service) ConnectAccount(ctx context.Context, in ConnectInput) (Account, error) {
	// Our setup, not the owner's input: check before anything is saved.
	// The fake provider never calls the URL, so it works without one.
	if s.publicWebhookBaseURL == "" && in.Provider != fakeProvider {
		return Account{}, errors.New("connect account: PUBLIC_WEBHOOK_BASE_URL is not set")
	}

	// Step 1: this server offers the provider, and it can be connected.
	if !s.providers.Has(in.Provider) {
		return Account{}, invalid("provider", "This payment provider isn't available")
	}

	// Step 2: the key's shape. Pasted keys often carry spaces.
	key := strings.TrimSpace(in.SecretKey)
	if len(key) < minKeyLength {
		return Account{}, invalid("secret_key", "Enter your secret key")
	}

	// Step 3: ask the provider whether the key works. The key goes in once,
	// to Build; the provider holds it from then on.
	provider, err := s.providers.Build(in.Provider, Credentials{SecretKey: key})
	if err != nil {
		return Account{}, fmt.Errorf("connect account: build provider: %w", err)
	}
	conn, ok := provider.(Connector)
	if !ok {
		return Account{}, invalid("provider", "This payment provider can't be connected here")
	}
	info, err := conn.VerifyCredentials(ctx)
	if errors.Is(err, ErrInvalidCredentials) {
		return Account{}, invalid("secret_key", "The provider rejected this key")
	}
	if err != nil {
		// The provider is down or unreachable: not the owner's fault (502).
		return Account{}, fmt.Errorf("connect account: verify key: %w: %w", ErrProviderUnavailable, err)
	}
	// Live or test comes from the provider's answer, never from the owner.
	if !info.Live && s.appEnv == "production" {
		return Account{}, invalid("secret_key", "Test keys can't be used here. Use your live key")
	}

	// Step 4: save it encrypted, as 'connecting'. The id goes in the
	// webhook URL in step 5.
	keyEnc, err := s.secret.Encrypt(key)
	if err != nil {
		return Account{}, fmt.Errorf("connect account: encrypt key: %w", err)
	}
	var displayName *string // nil = the provider gave no name
	if info.DisplayName != "" {
		displayName = &info.DisplayName
	}
	last4 := key[len(key)-4:]
	accountID, err := s.queries.CreateVendorPaymentAccount(ctx, db.CreateVendorPaymentAccountParams{
		VendorID:       in.VendorID,
		Provider:       in.Provider,
		Live:           info.Live,
		DisplayName:    displayName,
		SecretKeyEnc:   keyEnc,
		SecretKeyLast4: &last4,
		CreatedBy:      pgtype.UUID{Bytes: in.UserID, Valid: in.UserID != uuid.Nil},
	})
	if err != nil {
		return Account{}, fmt.Errorf("connect account: save account: %w", err)
	}

	// Step 5: ask the provider to send this account's events to us.
	url := fmt.Sprintf("%s/v1/webhooks/%s/%s", strings.TrimSuffix(s.publicWebhookBaseURL, "/"), in.Provider, accountID)
	webhookID, secret, err := conn.RegisterWebhook(ctx, url)
	if err != nil {
		s.failConnect(ctx, accountID, "Couldn't set up payment notifications with the provider. Try again.")
		return Account{}, fmt.Errorf("connect account: register webhook: %w: %w", ErrProviderUnavailable, err)
	}

	// From here on a failure must undo step 5, so the provider doesn't keep
	// calling a URL for an account that never became active.
	undo := func(step string, reason error) error {
		if err := conn.DeleteWebhook(ctx, webhookID); err != nil {
			s.logger.Error("delete webhook after failed connect", "account_id", accountID, "err", err)
		}
		s.failConnect(ctx, accountID, "Couldn't finish connecting. Try again.")
		return fmt.Errorf("connect account: %s: %w", step, reason)
	}

	// Step 6: store the webhook. The provider shows the secret only once.
	secretEnc, err := s.secret.Encrypt(secret)
	if err != nil {
		return Account{}, undo("save webhook", err)
	}
	n, err := s.queries.SetVendorPaymentAccountWebhook(ctx, db.SetVendorPaymentAccountWebhookParams{
		WebhookID:        &webhookID,
		WebhookSecretEnc: secretEnc,
		ID:               accountID,
	})
	if err != nil {
		return Account{}, undo("save webhook", err)
	}
	if n == 0 {
		return Account{}, undo("save webhook", errors.New("account is no longer connecting"))
	}

	// Step 7: make it the vendor's one active account.
	row, err := s.activateAccount(ctx, in.VendorID, accountID, in.UserID)
	if isUniqueViolation(err, "vendor_payment_accounts_one_active_idx") {
		return Account{}, undo("activate", ErrConnectConflict)
	}
	if err != nil {
		return Account{}, undo("activate", err)
	}

	// Step 8: what the portal shows. Never the key.
	return accountFromRow(db.GetCurrentVendorPaymentAccountRow(row)), nil
}

// CurrentAccount is the vendor's active account, or else its newest
// invalid one so the owner sees why card is off. nil = card isn't set up.
func (s *Service) CurrentAccount(ctx context.Context, vendorID uuid.UUID) (*Account, error) {
	row, err := s.queries.GetCurrentVendorPaymentAccount(ctx, vendorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	acc := accountFromRow(row)
	return &acc, nil
}

// DisconnectAccount turns card checkout off for the vendor. Payments
// already held still finish: they use the account stored on the payment,
// and a disabled account's webhook keeps working. Deleting that webhook
// later is the cleanup job's. If a working key was removed, the owners and
// admins are told (MV-92), in the same transaction.
func (s *Service) DisconnectAccount(ctx context.Context, vendorID, userID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.queries.WithTx(tx)

	n, err := q.RetireVendorPaymentAccounts(ctx, db.RetireVendorPaymentAccountsParams{VendorID: vendorID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := queueKeyAlert(ctx, q, "key_removed", vendorID, uuid.Nil, userID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// queueKeyAlert saves a key_connected, key_changed or key_removed alert in
// the caller's transaction and wakes the notification worker on commit.
// accountID or userID may be uuid.Nil (no account kept, not a portal user).
func queueKeyAlert(ctx context.Context, q *db.Queries, kind string, vendorID, accountID, userID uuid.UUID) error {
	if err := q.InsertPaymentKeyAlert(ctx, db.InsertPaymentKeyAlertParams{
		Kind:      kind,
		VendorID:  vendorID,
		AccountID: pgtype.UUID{Bytes: accountID, Valid: accountID != uuid.Nil},
		UserID:    pgtype.UUID{Bytes: userID, Valid: userID != uuid.Nil},
	}); err != nil {
		return fmt.Errorf("queue %s alert: %w", kind, err)
	}
	return q.NotifyOutbox(ctx)
}

func accountFromRow(row db.GetCurrentVendorPaymentAccountRow) Account {
	acc := Account{
		ID:          row.ID,
		Provider:    row.Provider,
		Connect:     row.ProviderAccountID != nil,
		Live:        row.Live,
		Status:      row.Status,
		ConnectedAt: row.CreatedAt.Time,
	}
	if row.DisplayName != nil {
		acc.DisplayName = *row.DisplayName
	}
	if row.SecretKeyLast4 != nil { // nil for a Connect account: no key
		acc.KeyLast4 = *row.SecretKeyLast4
	}
	if row.LastError != nil {
		acc.LastError = *row.LastError
	}
	return acc
}

// activateAccount retires the vendor's current account and activates the
// new one in one transaction, so card never goes off in between. The
// key_connected or key_changed alert (MV-92) is saved in it too. It's
// rolled back before returning, so the caller's cleanup isn't blocked by
// this transaction's row locks.
func (s *Service) activateAccount(ctx context.Context, vendorID, accountID, userID uuid.UUID) (db.ActivateVendorPaymentAccountRow, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.ActivateVendorPaymentAccountRow{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.queries.WithTx(tx)

	retired, err := q.RetireVendorPaymentAccounts(ctx, db.RetireVendorPaymentAccountsParams{
		VendorID: vendorID, KeepID: pgtype.UUID{Bytes: accountID, Valid: true},
	})
	if err != nil {
		return db.ActivateVendorPaymentAccountRow{}, err
	}
	row, err := q.ActivateVendorPaymentAccount(ctx, accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, errNoLongerConnecting
	}
	if err != nil {
		return row, err
	}
	// A working key was replaced: that's a change.
	kind := "key_connected"
	if retired > 0 {
		kind = "key_changed"
	}
	if err := queueKeyAlert(ctx, q, kind, vendorID, accountID, userID); err != nil {
		return row, err
	}
	return row, tx.Commit(ctx)
}

func (s *Service) failConnect(ctx context.Context, accountID uuid.UUID, msg string) {
	if _, err := s.queries.MarkVendorPaymentAccountInvalid(ctx, db.MarkVendorPaymentAccountInvalidParams{
		LastError: &msg,
		ID:        accountID,
	}); err != nil {
		s.logger.Error("mark payment account invalid", "accountID", accountID, "err", err)
	}
}
