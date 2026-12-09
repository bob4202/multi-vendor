package payment_test

// MV-1: a card payment whose webhook never came is found by the reconcile
// round and applied through the webhook's own path. Requires DATABASE_URL.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
)

// newStuckPayment turns the refund env into an order waiting for payment
// whose payment is still `created`, 15 minutes old: a lost webhook.
func newStuckPayment(t *testing.T, orderStatus string) (*refundEnv, uuid.UUID) {
	t.Helper()
	e := newRefundEnv(t, 2450)
	var orderID uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT order_id FROM payments WHERE id = $1`, e.paymentID).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if orderStatus == "awaiting_payment" {
		_, err := e.pool.Exec(e.ctx, `UPDATE orders SET status = 'awaiting_payment',
			payment_deadline = now() + interval '30 minutes' WHERE id = $1`, orderID)
		if err != nil {
			t.Fatal(err)
		}
	} else { // the deadline passed: ExpireUnpaidOrders already cancelled it
		_, err := e.pool.Exec(e.ctx, `UPDATE orders SET status = 'cancelled', cancelled_at = now(),
			rejection_reason = 'payment_not_completed' WHERE id = $1`, orderID)
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := e.pool.Exec(e.ctx, `UPDATE payments SET status = 'created', amount_captured = 0,
		captured_at = NULL, payment_ref = NULL, created_at = now() - interval '15 minutes'
		WHERE id = $1`, e.paymentID)
	if err != nil {
		t.Fatal(err)
	}
	// Don't leave a stuck payment behind for later rounds and test runs.
	t.Cleanup(func() {
		_, _ = e.pool.Exec(e.ctx, `UPDATE payments SET status = 'expired' WHERE id = $1 AND status = 'created'`, e.paymentID)
	})
	return e, orderID
}

func (e *refundEnv) reconcile() {
	e.t.Helper()
	if err := e.svc.ReconcileOnce(e.ctx); err != nil {
		e.t.Fatalf("reconcile: %v", err)
	}
}

func (e *refundEnv) wantPaymentAndOrder(orderID uuid.UUID, paymentStatus, orderStatus string) {
	e.t.Helper()
	var gotPayment, gotOrder string
	var paymentRef *string
	err := e.pool.QueryRow(e.ctx, `SELECT p.status, p.payment_ref, o.status FROM payments p
		JOIN orders o ON o.id = p.order_id WHERE p.id = $1`, e.paymentID).Scan(&gotPayment, &paymentRef, &gotOrder)
	if err != nil {
		e.t.Fatal(err)
	}
	if gotPayment != paymentStatus || gotOrder != orderStatus {
		e.t.Errorf("payment %s, order %s; want %s, %s", gotPayment, gotOrder, paymentStatus, orderStatus)
	}
	if paymentStatus == "authorised" && paymentRef == nil {
		e.t.Error("authorised payment has no payment_ref: capture would fail later")
	}
}

func (e *refundEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestReconcilePaidSessionWithoutWebhook(t *testing.T) {
	e, orderID := newStuckPayment(t, "awaiting_payment")
	fake.SetSessionOutcome("fake_"+e.paymentID.String(), payment.EventAuthorised)

	e.reconcile()
	e.wantPaymentAndOrder(orderID, "authorised", "pending")
}

func TestReconcileLeavesOpenSessionAlone(t *testing.T) {
	e, orderID := newStuckPayment(t, "awaiting_payment")

	e.reconcile()
	e.wantPaymentAndOrder(orderID, "created", "awaiting_payment")
}

func TestReconcileExpiredSession(t *testing.T) {
	e, orderID := newStuckPayment(t, "awaiting_payment")
	fake.SetSessionOutcome("fake_"+e.paymentID.String(), payment.EventExpired)

	e.reconcile()
	// The customer can still try again until the deadline.
	e.wantPaymentAndOrder(orderID, "expired", "awaiting_payment")
}

func TestReconcileThenLateWebhookAppliesOnce(t *testing.T) {
	e, orderID := newStuckPayment(t, "awaiting_payment")
	fake.SetSessionOutcome("fake_"+e.paymentID.String(), payment.EventAuthorised)
	e.reconcile()

	body := `{"id":"evt_late_` + e.paymentID.String() + `","kind":"authorised","payment_id":"` + e.paymentID.String() + `","amount":2450}`
	req := newWebhookRequest(e, body)
	if err := e.svc.HandleWebhook(e.ctx, "fake", e.accountID, req, []byte(body)); err != nil {
		t.Fatalf("webhook: %v", err)
	}

	e.wantPaymentAndOrder(orderID, "authorised", "pending")
	if n := e.count(`SELECT count(*) FROM order_status_events WHERE order_id = $1 AND to_status = 'pending'`, orderID); n != 1 {
		t.Errorf("order moved to pending %d times, want once", n)
	}
}

func TestReconcilePaidAfterDeadlineVoids(t *testing.T) {
	e, orderID := newStuckPayment(t, "cancelled")
	fake.SetSessionOutcome("fake_"+e.paymentID.String(), payment.EventAuthorised)

	e.reconcile()
	e.wantPaymentAndOrder(orderID, "authorised", "cancelled")
	if n := e.count(`SELECT count(*) FROM payment_jobs WHERE payment_id = $1 AND kind = 'void'`, e.paymentID); n != 1 {
		t.Errorf("void jobs = %d, want 1 (the hold must be released)", n)
	}
}

func newWebhookRequest(e *refundEnv, body string) *http.Request {
	r := httptest.NewRequest("POST", "/v1/webhooks/fake/"+e.accountID.String(), strings.NewReader(body))
	r.Header.Set("X-Fake-Secret", webhookSecret)
	return r
}
