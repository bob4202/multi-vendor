package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

var (
	// This server has no Connect webhook (no Stripe): answer 404.
	ErrAccountNotFound = errors.New("payment account not found")
	// The provider adapter rejected the signature or the body: answer 400.
	ErrBadWebhook = errors.New("webhook rejected")
)

// HandleConnectWebhook applies one event from the platform's Stripe Connect
// webhook. The signature is checked before anything is read, so nobody can
// make us look up accounts with a made-up event. Events for an account we
// don't know, duplicates and events we don't use return nil (answer 200),
// so Stripe stops sending them.
func (s *Service) HandleConnectWebhook(ctx context.Context, r *http.Request, body []byte) error {
	if s.onboarder == nil {
		return ErrAccountNotFound
	}
	ce, ok, err := s.onboarder.ParseConnectWebhook(r, body)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadWebhook, err)
	}
	if !ok {
		return nil
	}
	return s.applyConnectEvent(ctx, s.onboarder.Provider(), ce)
}

// applyConnectEvent applies one event about one shop account: from the
// Connect webhook, or from the fake provider's Pay page.
func (s *Service) applyConnectEvent(ctx context.Context, provider string, ce ConnectEvent) error {
	if ce.Change != "" {
		return s.applyAccountChange(ctx, provider, ce)
	}
	// Every row of this shop account: the payment may predate a reconnect.
	rows, err := s.queries.ListConnectAccountRowIDs(ctx, db.ListConnectAccountRowIDsParams{
		Provider: provider, ProviderAccountID: ce.Account,
	})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		s.logger.Warn("connect webhook for unknown account", "event_id", ce.ID)
		return nil
	}
	return s.applyEvent(ctx, rows, provider, ce.Payment)
}

// applyAccountChange turns card payments on when the provider says the
// shop is ready, and off when the shop disconnected us. Both only act on a
// change, so a resent event does nothing (and sends no second email).
func (s *Service) applyAccountChange(ctx context.Context, provider string, ce ConnectEvent) error {
	row, err := s.queries.GetLatestConnectRow(ctx, db.GetLatestConnectRowParams{
		Provider: provider, ProviderAccountID: ce.Account,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		s.logger.Warn("connect webhook for unknown account", "event_id", ce.ID, "change", ce.Change)
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case ce.Change == AccountReady && row.Status == "connecting":
		// Same transaction as before: retire the old account, turn this one
		// on, and email the owners and admins (key_connected/key_changed).
		_, err := s.activateAccount(ctx, row.VendorID, row.ID, uuid.UUID(row.CreatedBy.Bytes))
		if errors.Is(err, errNoLongerConnecting) {
			return nil // the same event, handled at the same moment
		}
		if isUniqueViolation(err, "vendor_payment_accounts_provider_account_idx") {
			// The same Stripe account is on for another vendor: never two.
			s.logger.Error("connect account already active for another vendor", "event_id", ce.ID, "account_row", row.ID)
			return nil
		}
		return err
	case ce.Change == AccountLost && row.Status != "disabled":
		// Held payments can't be captured any more: their jobs fail and the
		// orders show capture_failed. Stripe releases the holds itself.
		return s.markAccountInvalid(ctx, row.ID, ErrInvalidCredentials)
	}
	return nil // already on, or already off
}

// applyEvent records the event and applies it in one transaction, with the
// payment locked. If anything fails, both roll back, so the provider's
// retry is processed instead of skipped as a duplicate.
//
// accountIDs are the account rows that may have sent it: every row of the
// shop's account (one for reconcile, which knows the payment's row).
func (s *Service) applyEvent(ctx context.Context, accountIDs []uuid.UUID, providerName string, ev Event) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.queries.WithTx(tx)

	var p db.Payment
	if ev.PaymentID == uuid.Nil && ev.PaymentRef != "" {
		// A refund made in the provider's dashboard carries no payment_id
		// of ours, only the provider's payment reference.
		p, err = q.LockPaymentByPaymentRef(ctx, db.LockPaymentByPaymentRefParams{
			PaymentAccountIds: accountIDs,
			PaymentRef:        &ev.PaymentRef,
		})
	} else {
		p, err = q.LockPayment(ctx, ev.PaymentID)
	}
	found := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	// Only the account a payment was made with can change it.
	if found && !slices.Contains(accountIDs, p.PaymentAccountID) {
		s.logger.Warn("payment webhook from another account ignored",
			"payment_id", p.ID, "account_ids", accountIDs, "event_id", ev.ID)
		found = false
	}
	// Store an event only once it's applied. Stripe sends every event to
	// every endpoint of the account, so a copy ignored here must not mark
	// the event id as seen and make the right account's copy a duplicate.
	if !found {
		s.logger.Warn("payment webhook for unknown payment", "payment_id", ev.PaymentID, "event_id", ev.ID, "kind", ev.Kind)
		return nil
	}

	payload := ev.Raw
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	inserted, err := q.InsertPaymentEvent(ctx, db.InsertPaymentEventParams{
		Provider:  providerName,
		EventID:   ev.ID,
		PaymentID: pgtype.UUID{Bytes: p.ID, Valid: true},
		Kind:      string(ev.Kind),
		Payload:   payload,
	})
	if err != nil {
		return err
	}
	if inserted == 0 {
		return nil // already handled
	}

	switch ev.Kind {
	case EventAuthorised:
		err = s.applyAuthorised(ctx, tx, p, ev)
	case EventFailed:
		_, err = q.MarkPaymentFailed(ctx, db.MarkPaymentFailedParams{ID: p.ID, FailureCode: &ev.FailureCode})
	case EventExpired:
		_, err = q.MarkPaymentExpired(ctx, p.ID)
	case EventCaptured:
		amount := ev.Amount
		if amount <= 0 {
			amount = p.AmountAuthorised
		}
		_, err = q.MarkPaymentCaptured(ctx, db.MarkPaymentCapturedParams{ID: p.ID, Amount: amount})
	case EventVoided:
		_, err = q.MarkPaymentVoided(ctx, p.ID)
	case EventRefunded:
		err = s.applyRefunded(ctx, q, p, ev)
	case EventRefundFailed:
		err = s.applyRefundFailed(ctx, q, p, ev)
	}
	// No row back = the event is stale or out of order for this payment's
	// status (see payments.sql): it's recorded, nothing else changes.
	if errors.Is(err, pgx.ErrNoRows) {
		s.logger.Info("payment webhook didn't apply", "payment_id", p.ID, "status", p.Status, "kind", ev.Kind)
		err = nil
	}
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// applyRefunded records one refund, then sets the refunded total from all
// recorded refunds. If the refund job already recorded this refund, nothing
// changes. An event without a refund id can't be counted safely, so it's
// recorded and ignored.
func (s *Service) applyRefunded(ctx context.Context, q *db.Queries, p db.Payment, ev Event) error {
	if ev.RefundRef == "" || ev.RefundAmount <= 0 {
		s.logger.Warn("refund webhook without a refund id or amount ignored", "payment_id", p.ID, "event_id", ev.ID)
		return nil
	}
	inserted, err := q.InsertPaymentRefund(ctx, db.InsertPaymentRefundParams{
		PaymentID: p.ID,
		RefundID:  ev.RefundRef,
		Amount:    ev.RefundAmount,
	})
	if err != nil || inserted == 0 {
		return err
	}
	_, err = q.SetPaymentRefundedTotal(ctx, p.ID)
	return err
}

// applyRefundFailed stops counting a refund that failed, so the refunded
// total and what's left to refund are true again, and tells the shop in the
// order's history that the customer didn't get the money back. A refund
// already marked failed changes nothing.
func (s *Service) applyRefundFailed(ctx context.Context, q *db.Queries, p db.Payment, ev Event) error {
	if ev.RefundRef == "" || ev.RefundAmount <= 0 {
		s.logger.Warn("failed-refund webhook without a refund id or amount ignored", "payment_id", p.ID, "event_id", ev.ID)
		return nil
	}
	changed, err := q.MarkPaymentRefundFailed(ctx, db.MarkPaymentRefundFailedParams{
		PaymentID: p.ID,
		RefundID:  ev.RefundRef,
		Amount:    ev.RefundAmount,
	})
	if err != nil || changed == 0 {
		return err
	}
	if _, err := q.SetPaymentRefundedTotal(ctx, p.ID); err != nil {
		return err
	}
	s.logger.Warn("refund failed", "payment_id", p.ID, "refund", ev.RefundRef, "reason", ev.FailureCode)
	order, err := q.GetOrderByID(ctx, p.OrderID)
	if err != nil {
		return err
	}
	note := "The refund of " + FormatPence(ev.RefundAmount) + " failed: the customer didn't get it back. You can refund it again."
	return q.InsertOrderStatusEvent(ctx, db.InsertOrderStatusEventParams{
		OrderID:    order.ID,
		FromStatus: &order.Status,
		ToStatus:   order.Status,
		Kind:       "payment",
		Note:       &note,
	})
}

// applyAuthorised records the hold and sends the order to the shop with a
// fresh accept countdown. Money held for an order that can't take it (paid
// twice, or paid after it was dropped) is queued to be released.
func (s *Service) applyAuthorised(ctx context.Context, tx pgx.Tx, p db.Payment, ev Event) error {
	q := s.queries.WithTx(tx)
	amount := ev.Amount
	if amount <= 0 {
		amount = p.AmountAuthorised
	}
	var paymentRef *string
	if ev.PaymentRef != "" {
		paymentRef = &ev.PaymentRef
	}

	// A savepoint, because a unique violation would otherwise abort the
	// whole transaction, event row included.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	_, err = s.queries.WithTx(sp).MarkPaymentAuthorised(ctx, db.MarkPaymentAuthorisedParams{
		ID: p.ID, PaymentRef: paymentRef, Amount: amount,
	})
	switch {
	case isUniqueViolation(err, "payments_one_live_idx"):
		// Another attempt already paid for this order.
		_ = sp.Rollback(ctx)
		s.logger.Warn("second payment held for an order - voiding it", "payment_id", p.ID, "order_id", p.OrderID)
		return s.queueVoid(ctx, q, p.ID, paymentRef)
	case err != nil:
		_ = sp.Rollback(ctx)
		return err
	}
	if err := sp.Commit(ctx); err != nil {
		return err
	}

	order, err := q.MarkOrderPaid(ctx, db.MarkOrderPaidParams{
		ID: p.OrderID, AcceptMinutes: int32(s.acceptTimeout / time.Minute),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Paid after the order was dropped (or cancelled): give it back.
		s.logger.Warn("payment held for an order that's no longer awaiting payment - voiding it",
			"payment_id", p.ID, "order_id", p.OrderID)
		return s.queueVoid(ctx, q, p.ID, nil)
	}
	if err != nil {
		return err
	}

	from, note := "awaiting_payment", "Card held "+FormatPence(amount)
	if err := q.InsertOrderStatusEvent(ctx, db.InsertOrderStatusEventParams{
		OrderID: order.ID, FromStatus: &from, ToStatus: "pending", Note: &note, Kind: "status",
	}); err != nil {
		return err
	}
	s.logger.Info("order paid", "order_id", order.ID, "reference", order.Reference, "payment_id", p.ID)
	return nil
}

// queueVoid asks the jobs worker to release a hold. paymentRef is saved
// first when the payment row doesn't have it yet, since Void needs it.
func (s *Service) queueVoid(ctx context.Context, q *db.Queries, paymentID uuid.UUID, paymentRef *string) error {
	if paymentRef != nil {
		if _, err := q.SetPaymentRef(ctx, db.SetPaymentRefParams{ID: paymentID, PaymentRef: paymentRef}); err != nil {
			return err
		}
	}
	_, err := q.EnqueuePaymentJob(ctx, db.EnqueuePaymentJobParams{PaymentID: paymentID, Kind: "void"})
	return err
}

// FormatPence turns pence into "£5.00" for history notes.
func FormatPence(p int64) string {
	return fmt.Sprintf("£%d.%02d", p/100, p%100)
}
