package payment_test

// Every path that talks to the provider (checkout, jobs) must act for the
// shop's account. Requires DATABASE_URL.

import (
	"testing"

	"github.com/google/uuid"

	"ecommerce/backend/internal/payment"
)

func TestConnectAccountPaymentsUseShopAccount(t *testing.T) {
	e := newRefundEnv(t, 1000)
	acct := e.shop

	job := e.queueRefund(400)
	e.runJobs()

	e.wantJobDone(job)
	if e.creds.ProviderAccountID != acct || e.creds.AccountID != e.accountID {
		t.Errorf("refund: provider built with %+v, want the shop's account %s", e.creds, acct)
	}

	// Checkout: the Pay button on a new order at the same branch.
	var branchID, orderID uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT branch_id FROM payments WHERE id = $1`, e.paymentID).Scan(&branchID); err != nil {
		t.Fatal(err)
	}
	ref := "C-" + uuid.NewString()[:8]
	if err := e.pool.QueryRow(e.ctx, `
		INSERT INTO orders (branch_id, reference, status, fulfilment_type, fulfilment_date,
			customer_name, customer_email, customer_phone, subtotal, delivery_fee, total,
			idempotency_key, request_hash, payment_deadline)
		VALUES ($1, $2, 'awaiting_payment', 'collection', current_date,
			'Test', 'test@example.com', '07700900000', 1800, 0, 1800, $2, '\x00', now() + interval '30 minutes')
		RETURNING id`, branchID, ref).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	e.creds = payment.Credentials{}
	if _, err := e.svc.StartCheckout(e.ctx, payment.CheckoutParams{
		BranchID: branchID, OrderID: orderID,
		SuccessURL: "https://shop.example.test/ok", CancelURL: "https://shop.example.test/cancel",
	}); err != nil {
		t.Fatalf("checkout: %v", err)
	}
	if e.creds.ProviderAccountID != acct {
		t.Errorf("checkout: provider built with %+v, want the shop's account %s", e.creds, acct)
	}
}

// The fake Pay page sends its event down the Connect path: found by the
// shop's account, then applied. The order goes to the shop.
func TestFakePayButton(t *testing.T) {
	e, orderID := newStuckPayment(t, "awaiting_payment")
	if err := e.svc.SimulateFakeEvent(e.ctx, "fake_"+e.paymentID.String(), payment.EventAuthorised); err != nil {
		t.Fatalf("pay: %v", err)
	}
	e.wantPaymentAndOrder(orderID, "authorised", "pending")
}
