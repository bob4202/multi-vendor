package payment

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

// Account is what the portal sees: the shop's account on the provider.
type Account struct {
	ID          uuid.UUID
	Provider    string
	Live        bool
	DisplayName string
	Status      string
	LastError   string
	ConnectedAt time.Time
}

// errNoLongerConnecting: activateAccount found the account already on, off
// or replaced by the time it ran.
var errNoLongerConnecting = errors.New("account is no longer connecting")

// ErrProviderUnavailable: the provider didn't answer or failed on its side
// (answer 502). Nothing is the owner's fault; they can try again.
var ErrProviderUnavailable = errors.New("payment provider unavailable")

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
// and their events still find the disabled row. If a working account was
// removed, the owners and admins are told (MV-92), in the same transaction.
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
		Live:        row.Live,
		Status:      row.Status,
		ConnectedAt: row.CreatedAt.Time,
	}
	if row.DisplayName != nil {
		acc.DisplayName = *row.DisplayName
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
	// A working account was replaced: that's a change.
	kind := "key_connected"
	if retired > 0 {
		kind = "key_changed"
	}
	if err := queueKeyAlert(ctx, q, kind, vendorID, accountID, userID); err != nil {
		return row, err
	}
	return row, tx.Commit(ctx)
}
