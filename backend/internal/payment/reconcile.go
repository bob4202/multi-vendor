package payment

import (
	"context"
	"time"

	"github.com/google/uuid"

	"ecommerce/backend/internal/db"
)

const (
	reconcileMinAgeMinutes = 10          // how long a session waits for its webhook before we ask
	reconcileBatchSize     = 100         // payments checked per round
	reconcileInterval      = time.Minute // how often a round runs
)

// RunReconcile asks the provider about card payments whose webhook never
// came (payments-guide.md B20), every reconcileInterval, until ctx is
// cancelled. Its own loop, so a slow provider can't hold up RunJobs.
func (s *Service) RunReconcile(ctx context.Context) {
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()

	for {
		if err := s.reconcileOnce(ctx); err != nil && ctx.Err() == nil {
			s.logger.Error("payment reconcile failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// reconcileOnce checks one batch of payments still `created` after
// reconcileMinAgeMinutes. Whatever the provider says goes through
// applyEvent, the webhook's own path, so a late webhook can't apply twice.
// A problem with one payment is logged and the rest are still checked;
// the payment stays `created`, so the next round tries it again.
func (s *Service) reconcileOnce(ctx context.Context) error {
	rows, err := s.queries.ListPaymentsToReconcile(ctx, db.ListPaymentsToReconcileParams{
		MinAgeMinutes: reconcileMinAgeMinutes,
		BatchSize:     reconcileBatchSize,
	})
	if err != nil {
		return err
	}

	for _, row := range rows {
		if ctx.Err() != nil {
			return nil // shutting down
		}
		if err := s.reconcilePayment(ctx, row); err != nil {
			s.logger.Warn("payment reconcile: check failed",
				"payment_id", row.ID, "order_id", row.OrderID, "error", err)
		}
	}
	return nil
}

// reconcilePayment asks about one payment and applies the answer, if any.
func (s *Service) reconcilePayment(ctx context.Context, row db.ListPaymentsToReconcileRow) error {
	sk, err := s.secret.Decrypt(row.SecretKeyEnc)
	if err != nil {
		return err
	}
	provider, err := s.providers.Build(row.Provider, Credentials{
		AccountID: row.PaymentAccountID,
		SecretKey: sk,
		Live:      row.Live,
	})
	if err != nil {
		return err
	}
	ev, ok, err := provider.CheckSession(ctx, *row.ProviderRef)
	if err != nil {
		return err
	}
	if !ok {
		return nil // still open: the customer can still pay
	}
	if err := s.applyEvent(ctx, []uuid.UUID{row.PaymentAccountID}, row.Provider, ev); err != nil {
		return err
	}
	s.logger.Info("payment reconciled without its webhook",
		"payment_id", row.ID, "order_id", row.OrderID, "kind", ev.Kind)
	return nil
}
