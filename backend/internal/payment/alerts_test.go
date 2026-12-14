package payment_test

// MV-5: each payment problem saves exactly one alert row, in the same
// transaction as the change. Requires DATABASE_URL.

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
)

// alerts counts this env's alerts of one kind.
func (e *refundEnv) alerts(kind string) int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM payment_alerts a
		JOIN vendor_payment_accounts v ON v.id = $1 AND v.vendor_id = a.vendor_id
		WHERE a.kind = $2`, e.accountID, kind)
}

// wantJobAlert checks the job has one alert of kind, with its payment,
// order, branch and account filled in.
func (e *refundEnv) wantJobAlert(jobID uuid.UUID, kind string) {
	e.t.Helper()
	n := e.count(`SELECT count(*) FROM payment_alerts a
		JOIN payments p ON p.id = a.payment_id
		WHERE a.payment_job_id = $1 AND a.kind = $2 AND a.payment_id = $3
		  AND a.order_id = p.order_id AND a.branch_id = p.branch_id AND a.account_id = $4`,
		jobID, kind, e.paymentID, e.accountID)
	if n != 1 {
		e.t.Errorf("%s alerts for job = %d, want 1", kind, n)
	}
}

func TestAlertRefundGiveUp(t *testing.T) {
	e := newRefundEnv(t, 1000)
	job := e.queueRefund(300)

	fake.FailNext(fmt.Errorf("fake refund: %w", payment.ErrNotRefundable))
	e.runJobs()

	e.wantJobAlert(job, "job_failed")
	if n := e.alerts("job_failed"); n != 1 {
		t.Errorf("job_failed alerts = %d, want 1", n)
	}
	if n := e.alerts("account_invalid"); n != 0 {
		t.Errorf("account_invalid alerts = %d, want 0", n)
	}
}

func TestAlertCaptureGiveUpIsOneCaptureFailed(t *testing.T) {
	e := newRefundEnv(t, 1000)
	if _, err := e.pool.Exec(e.ctx, `UPDATE payments SET status = 'authorised', amount_captured = 0,
		captured_at = NULL WHERE id = $1`, e.paymentID); err != nil {
		t.Fatal(err)
	}
	var job uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO payment_jobs (payment_id, kind, amount)
		VALUES ($1, 'capture', 1000) RETURNING id`, e.paymentID).Scan(&job); err != nil {
		t.Fatal(err)
	}

	fake.FailNext(fmt.Errorf("fake capture: %w", payment.ErrNotCapturable))
	e.runJobs()

	e.want(0, "capture_failed")
	e.wantJobAlert(job, "capture_failed")
	if n := e.alerts("job_failed"); n != 0 {
		t.Errorf("job_failed alerts = %d, want 0 (capture_failed covers it)", n)
	}
}

func TestAlertAccountInvalidOnlyWhenItFlips(t *testing.T) {
	e := newRefundEnv(t, 1000)
	e.queueRefund(300)
	fake.FailNext(errDeadKey)
	e.runJobs()

	if n := e.alerts("account_invalid"); n != 1 {
		t.Fatalf("account_invalid alerts = %d, want 1", n)
	}
	var accountID uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT account_id FROM payment_alerts a
		JOIN vendor_payment_accounts v ON v.id = $1 AND v.vendor_id = a.vendor_id
		WHERE a.kind = 'account_invalid'`, e.accountID).Scan(&accountID); err != nil || accountID != e.accountID {
		t.Errorf("alert account = %v, %v; want %v", accountID, err, e.accountID)
	}

	// Already invalid: a second refused key changes nothing, so no new alert.
	e.queueRefund(200)
	fake.FailNext(errDeadKey)
	e.runJobs()

	if n := e.alerts("account_invalid"); n != 1 {
		t.Errorf("account_invalid alerts = %d, want still 1", n)
	}
	if n := e.alerts("job_failed"); n != 2 {
		t.Errorf("job_failed alerts = %d, want 2 (one per job)", n)
	}
}

func TestAlertNotForDisabledAccount(t *testing.T) {
	e := newRefundEnv(t, 1000)
	if _, err := e.pool.Exec(e.ctx, `UPDATE vendor_payment_accounts SET status = 'disabled' WHERE id = $1`, e.accountID); err != nil {
		t.Fatal(err)
	}
	e.queueRefund(300)
	fake.FailNext(errDeadKey)
	e.runJobs()

	if n := e.alerts("account_invalid"); n != 0 {
		t.Errorf("account_invalid alerts = %d, want 0", n)
	}
}
