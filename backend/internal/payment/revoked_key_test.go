package payment_test

// PAY-28: a key the provider refuses (revoked, rolled, missing a permission)
// turns card payments off for that account. Requires DATABASE_URL.

import (
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
)

var errDeadKey = fmt.Errorf("fake: %w", payment.ErrInvalidCredentials)

func (e *refundEnv) accountStatus() string {
	e.t.Helper()
	var status string
	if err := e.pool.QueryRow(e.ctx, `SELECT status FROM vendor_payment_accounts WHERE id = $1`, e.accountID).Scan(&status); err != nil {
		e.t.Fatal(err)
	}
	return status
}

func (e *refundEnv) jobStatus(id uuid.UUID) string {
	e.t.Helper()
	var status string
	if err := e.pool.QueryRow(e.ctx, `SELECT status FROM payment_jobs WHERE id = $1`, id).Scan(&status); err != nil {
		e.t.Fatal(err)
	}
	return status
}

func TestRevokedKeyAtCheckout(t *testing.T) {
	e := newRefundEnv(t, 1000)
	var branchID, orderID uuid.UUID
	err := e.pool.QueryRow(e.ctx, `
		INSERT INTO orders (branch_id, reference, status, fulfilment_type, fulfilment_date,
			customer_name, customer_email, customer_phone, subtotal, delivery_fee, total,
			idempotency_key, request_hash, payment_deadline)
		SELECT branch_id, 'K-' || left(gen_random_uuid()::text, 8), 'awaiting_payment', 'collection', current_date,
			'Test', 'test@example.com', '07700900000', 1000, 0, 1000, gen_random_uuid()::text, '\x00',
			now() + interval '10 minutes'
		FROM payments WHERE id = $1
		RETURNING branch_id, id`, e.paymentID).Scan(&branchID, &orderID)
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	fake.FailNext(errDeadKey)
	_, err = e.svc.StartCheckout(e.ctx, payment.CheckoutParams{BranchID: branchID, OrderID: orderID})
	if !errors.Is(err, payment.ErrProviderNotSetup) {
		t.Fatalf("checkout err = %v, want ErrProviderNotSetup", err)
	}
	if got := e.accountStatus(); got != "invalid" {
		t.Errorf("account status = %q, want invalid", got)
	}
	enabled, err := e.svc.CheckoutEnabled(e.ctx, branchID)
	if err != nil || enabled {
		t.Errorf("CheckoutEnabled = %v, %v; want false (card off)", enabled, err)
	}
}

func TestRevokedKeyInJobGivesUpAtOnce(t *testing.T) {
	e := newRefundEnv(t, 1000)
	job := e.queueRefund(300)

	fake.FailNext(errDeadKey)
	e.runJobs()

	if got := e.jobStatus(job); got != "failed" {
		t.Errorf("job status = %q, want failed after one try", got)
	}
	if got := e.accountStatus(); got != "invalid" {
		t.Errorf("account status = %q, want invalid", got)
	}
	e.want(0, "captured")
}

func TestRevokedKeyLeavesDisabledAccountDisabled(t *testing.T) {
	e := newRefundEnv(t, 1000)
	if _, err := e.pool.Exec(e.ctx, `UPDATE vendor_payment_accounts SET status = 'disabled' WHERE id = $1`, e.accountID); err != nil {
		t.Fatal(err)
	}
	e.queueRefund(300)

	fake.FailNext(errDeadKey)
	e.runJobs()

	if got := e.accountStatus(); got != "disabled" {
		t.Errorf("account status = %q, want disabled", got)
	}
}

func TestNetworkErrorRetriesAndKeepsAccount(t *testing.T) {
	e := newRefundEnv(t, 1000)
	job := e.queueRefund(300)

	fake.FailNext(errors.New("connection reset"))
	e.runJobs()

	if got := e.jobStatus(job); got != "queued" {
		t.Errorf("job status = %q, want queued for a retry", got)
	}
	if got := e.accountStatus(); got != "active" {
		t.Errorf("account status = %q, want active", got)
	}
}
