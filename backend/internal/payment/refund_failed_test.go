package payment_test

import (
	"fmt"
	"testing"
)

// refundFailedWebhook delivers the provider's "refund failed" event for one
// refund (Stripe's refund.failed), with a new event id each time.
func (e *refundEnv) refundFailedWebhook(refundRef string, refundAmount int64) {
	e.t.Helper()
	e.events++
	body := fmt.Sprintf(`{"id":"evt_%s_%d","kind":"refund_failed","payment_id":%q,"refund_ref":%q,"refund_amount":%d}`,
		e.paymentID, e.events, e.paymentID, refundRef, refundAmount)
	e.deliver(body)
}

func (e *refundEnv) failedRefundNotes() int {
	e.t.Helper()
	var n int
	err := e.pool.QueryRow(e.ctx, `
		SELECT count(*) FROM order_status_events e JOIN payments p ON p.order_id = e.order_id
		WHERE p.id = $1 AND e.kind = 'payment' AND e.note LIKE 'The refund of % failed%'`, e.paymentID).Scan(&n)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

// MV-6: a refund that fails after Stripe accepted it stops counting, the
// shop is told once in the order history and can refund again.
func TestRefundFailsLater(t *testing.T) {
	e := newRefundEnv(t, 2210)
	job := e.queueRefund(500)
	e.runJobs()
	e.wantJobDone(job)
	e.want(500, "partially_refunded")
	refundRef := "fake_refund_" + job.String()

	e.refundFailedWebhook(refundRef, 500)
	e.want(0, "captured")
	if n := e.failedRefundNotes(); n != 1 {
		t.Errorf("history notes after the failure = %d, want 1", n)
	}

	// Resent, and a late "refund created" for the same refund: no change.
	e.refundFailedWebhook(refundRef, 500)
	e.refundWebhook(refundRef, 500, 500)
	e.want(0, "captured")
	if n := e.failedRefundNotes(); n != 1 {
		t.Errorf("history notes after resends = %d, want 1", n)
	}

	// The shop refunds again; only the new refund counts.
	again := e.queueRefund(500)
	e.runJobs()
	e.wantJobDone(again)
	e.want(500, "partially_refunded")
}

// The failure can arrive before the refund was ever recorded (webhooks come
// in any order): the refund must never count.
func TestRefundFailedBeforeCreated(t *testing.T) {
	e := newRefundEnv(t, 2210)
	e.refundFailedWebhook("re_dashboard_1", 700)
	e.want(0, "captured")
	e.refundWebhook("re_dashboard_1", 700, 700)
	e.want(0, "captured")
}

// One of two refunds fails: the other still counts, and a full refund that
// partly failed is "partially refunded" again.
func TestOneOfTwoRefundsFails(t *testing.T) {
	e := newRefundEnv(t, 1000)
	e.refundWebhook("re_a", 400, 400)
	e.refundWebhook("re_b", 600, 1000)
	e.want(1000, "refunded")
	e.refundFailedWebhook("re_b", 600)
	e.want(400, "partially_refunded")
}
