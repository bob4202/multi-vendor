package payment

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"ecommerce/backend/internal/db"
)

const (
	BatchSize      = 5
	IntervalSecond = 15
	LeaseSecond    = 300
)

// retryDelays is how long to wait before each retry of a failed job. Once
// they're used up, the job is marked failed.
var retryDelays = [...]time.Duration{time.Minute, 3 * time.Minute, 5 * time.Minute}

// errNoPaymentRef: the payment never got a provider reference, so there is
// nothing to void, capture or refund and retrying can't help.
var errNoPaymentRef = errors.New("payment has no provider reference")

// errInvalidAmount: a capture or refund job without an amount above zero. The
// job was queued wrong, so retrying can't help.
var errInvalidAmount = errors.New("job has no valid amount")

func (s *Service) RunJobs(ctx context.Context) {

	ticker := time.NewTicker(IntervalSecond * time.Second)
	defer ticker.Stop()

	for {
		err := s.claimJobs(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger.Error("payment claiming fail", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

	}

}

func (s *Service) claimJobs(ctx context.Context) error {
	jobs, err := s.queries.ClaimDuePaymentJobs(ctx, db.ClaimDuePaymentJobsParams{
		LeaseSeconds: LeaseSecond,
		BatchSize:    BatchSize,
	})
	if err != nil {
		return err
	}

	for _, job := range jobs {
		s.logger.Info("claimed payment job", "id", job.ID, "kind", job.Kind, "payment_id", job.PaymentID)
		var err error
		switch job.Kind {
		case "capture":
			err = s.captureJob(ctx, job)
		case "void":
			err = s.voidJob(ctx, job)
		case "refund":
			err = s.refundJob(ctx, job)
		default:
			s.logger.Info("not supported at the moment", "kind", job.Kind)
			continue // nothing ran, so it's neither done nor failed
		}

		if err != nil {
			s.failOrRetry(ctx, job, err)
			continue
		}
		// Void jobs have no amount; capture and refund always do (their jobs check it).
		amount := "-"
		if job.Amount != nil {
			amount = FormatPence(*job.Amount)
		}
		s.logger.Info("payment job done", "id", job.ID, "kind", job.Kind, "payment_id", job.PaymentID, "amount", amount)
	}
	return nil

}

// refundJob gives the job's amount back to the customer, then records the
// refund and marks the job done, in one transaction. The refund is recorded
// under the provider's refund id, so if the webhook already recorded it, it
// isn't counted again; the refunded total is the sum of the recorded refunds.
// The job id is the idempotency key, so a retry never pays out twice.
func (s *Service) refundJob(ctx context.Context, job db.ClaimDuePaymentJobsRow) error {
	if job.PaymentRef == nil {
		return errNoPaymentRef
	}
	if job.Amount == nil || *job.Amount <= 0 {
		return errInvalidAmount
	}

	sk, err := s.secret.Decrypt(job.SecretKeyEnc)
	if err != nil {
		return err
	}
	provider, err := s.providers.Build(job.Provider, Credentials{
		AccountID: job.AccountID,
		SecretKey: sk,
		Live:      job.Live,
	})
	if err != nil {
		return err
	}

	refundRef, err := provider.Refund(ctx, *job.PaymentRef, *job.Amount, job.ID.String())
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // no-op after Commit
	q := s.queries.WithTx(tx)

	payment, err := q.LockPayment(ctx, job.PaymentID)
	if err != nil {
		return err
	}

	inserted, err := q.InsertPaymentRefund(ctx, db.InsertPaymentRefundParams{
		PaymentID: payment.ID,
		Amount:    *job.Amount,
		RefundID:  refundRef,
	})
	if err != nil {
		return err
	}
	if inserted == 1 {
		_, err = q.SetPaymentRefundedTotal(ctx, payment.ID)
		if err != nil {
			return err
		}
	}
	if err := q.MarkPaymentJobDone(ctx, db.MarkPaymentJobDoneParams{ProviderRef: &refundRef, ID: job.ID}); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	return nil

}

// captureJob takes the job's amount from the customer's card hold, then marks
// the payment captured and the job done. The job id is the idempotency key, so
// a retry never takes the money twice.
func (s *Service) captureJob(ctx context.Context, job db.ClaimDuePaymentJobsRow) error {
	if job.PaymentRef == nil {
		return errNoPaymentRef
	}
	if job.Amount == nil || *job.Amount <= 0 {
		return errInvalidAmount
	}

	sk, err := s.secret.Decrypt(job.SecretKeyEnc)
	if err != nil {
		return err
	}
	provider, err := s.providers.Build(job.Provider, Credentials{
		AccountID: job.AccountID,
		SecretKey: sk,
		Live:      job.Live,
	})
	if err != nil {
		return err
	}

	if err = provider.Capture(ctx, *job.PaymentRef, *job.Amount, job.ID.String()); err != nil {
		return err
	}
	_, err = s.queries.MarkPaymentCaptured(ctx, db.MarkPaymentCapturedParams{Amount: *job.Amount, ID: job.PaymentID})
	if err != nil {
		return err
	}
	err = s.queries.MarkPaymentJobDone(ctx, db.MarkPaymentJobDoneParams{ID: job.ID})
	if err != nil {
		return err
	}

	return nil

}

func (s *Service) voidJob(ctx context.Context, job db.ClaimDuePaymentJobsRow) error {
	if job.PaymentRef == nil {
		return errNoPaymentRef
	}

	sk, err := s.secret.Decrypt(job.SecretKeyEnc)
	if err != nil {
		return err
	}
	provider, err := s.providers.Build(job.Provider, Credentials{
		AccountID: job.AccountID,
		SecretKey: sk,
		Live:      job.Live,
	})
	if err != nil {
		return err
	}
	err = provider.Void(ctx, *job.PaymentRef, job.ID.String())
	if err != nil {
		return err
	}

	_, err = s.queries.MarkPaymentVoided(ctx, job.PaymentID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	err = s.queries.MarkPaymentJobDone(ctx, db.MarkPaymentJobDoneParams{ID: job.ID})
	if err != nil {
		return err
	}
	return nil

}

// failOrRetry handles a job that just failed. Errors that can never succeed
// (the provider doesn't know the payment, the money was already taken, there
// is no reference) give up straight away; anything else (network trouble,
// provider outage) is retried with a growing wait until retryDelays runs out.
func (s *Service) failOrRetry(ctx context.Context, job db.ClaimDuePaymentJobsRow, jobErr error) {
	if err := s.markAccountInvalid(ctx, job.AccountID, jobErr); err != nil {
		s.logger.Error("marking payment account invalid", "account_id", job.AccountID, "error", err)
	}
	message := jobErr.Error()
	permanent := isPermanentJobError(jobErr)
	if giveUp(job.Attempts, jobErr) {
		s.logger.Error("payment job gave up",
			"id", job.ID, "kind", job.Kind, "payment_id", job.PaymentID,
			"attempts", job.Attempts, "permanent", permanent, "error", jobErr)
		if job.Kind == "capture" {
			if err := s.captureGiveUp(ctx, job, message); err != nil {
				s.logger.Error("marking capture failed", "id", job.ID, "payment_id", job.PaymentID, "error", err)
			}
		} else if err := s.jobGiveUp(ctx, job, message); err != nil {
			s.logger.Error("marking payment job failed", "id", job.ID, "error", err)
		}
		return
	}

	delay := retryDelays[job.Attempts-1]
	s.logger.Warn("payment job failed, will retry",
		"id", job.ID, "kind", job.Kind, "attempts", job.Attempts, "retry_in", delay, "error", jobErr)
	err := s.queries.MarkPaymentJobRetry(ctx, db.MarkPaymentJobRetryParams{
		LastError:     &message,
		NextAttemptAt: pgtype.Timestamptz{Time: s.now().Add(delay), Valid: true},
		ID:            job.ID,
	})
	if err != nil {
		s.logger.Error("marking payment job for retry", "id", job.ID, "error", err)
	}
}

// jobGiveUp marks a void or refund job failed and queues its job_failed
// alert in one transaction, so the alert can't be lost.
func (s *Service) jobGiveUp(ctx context.Context, job db.ClaimDuePaymentJobsRow, message string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // no-op after Commit
	q := s.queries.WithTx(tx)

	if err := q.MarkPaymentJobFailed(ctx, db.MarkPaymentJobFailedParams{LastError: &message, ID: job.ID}); err != nil {
		return err
	}
	if err := queueJobAlert(ctx, q, "job_failed", job.ID, message); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// queueJobAlert saves the alert for a job just marked failed, inside the
// caller's transaction, and wakes the notification worker on commit.
func queueJobAlert(ctx context.Context, q *db.Queries, kind string, jobID uuid.UUID, message string) error {
	n, err := q.InsertPaymentJobAlert(ctx, db.InsertPaymentJobAlertParams{Kind: kind, JobID: jobID, Message: message})
	if err != nil || n == 0 {
		return err
	}
	return q.NotifyOutbox(ctx)
}

// captureGiveUp handles a capture job that stopped for good: the job is
// marked failed, the payment capture_failed, the order history gets a
// "payment" line and a capture_failed alert is queued, all in one
// transaction so none of it can be half saved. A payment that isn't
// authorised any more (a webhook got there first) only has its job marked
// failed: there's nothing to alert about.
func (s *Service) captureGiveUp(ctx context.Context, job db.ClaimDuePaymentJobsRow, message string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // no-op after Commit
	q := s.queries.WithTx(tx)

	// Same lock as webhooks and other job results.
	lockedPayment, err := q.LockPayment(ctx, job.PaymentID)
	if err != nil {
		return err
	}

	err = q.MarkPaymentJobFailed(ctx, db.MarkPaymentJobFailedParams{
		ID:        job.ID,
		LastError: &message,
	})

	if err != nil {
		return err
	}

	_, err = q.MarkPaymentCaptureFailed(ctx, db.MarkPaymentCaptureFailedParams{
		ID:          lockedPayment.ID,
		FailureCode: nil,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return tx.Commit(ctx)
	}

	if err != nil {
		return err
	}
	order, err := q.GetOrderByID(ctx, job.OrderID)
	if err != nil {
		return err
	}
	note := "Couldn't take " + FormatPence(*job.Amount) + " from the card. Don't hand the order over."
	if err := q.InsertOrderStatusEvent(ctx, db.InsertOrderStatusEventParams{
		OrderID:    order.ID,
		FromStatus: &order.Status,
		ToStatus:   order.Status,
		Kind:       "payment",
		Note:       &note,
	}); err != nil {
		return err
	}
	if err := queueJobAlert(ctx, q, "capture_failed", job.ID, message); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil { // save everything at once
		return err
	}

	return nil
}

// isPermanentJobError: errors that will fail the same way on every retry.
func isPermanentJobError(err error) bool {
	return errors.Is(err, ErrNotCapturable) ||
		errors.Is(err, ErrAlreadyCaptured) ||
		errors.Is(err, errNoPaymentRef) ||
		errors.Is(err, errInvalidAmount) ||
		errors.Is(err, ErrNotRefundable) ||
		errors.Is(err, ErrRefundTooLarge) ||
		errors.Is(err, ErrInvalidCredentials)
}

// giveUp decides whether a failed job stops for good. attempts already
// counts the try that just failed (the claim adds 1).
func giveUp(attempts int32, err error) bool {
	return isPermanentJobError(err) || attempts > int32(len(retryDelays))
}
