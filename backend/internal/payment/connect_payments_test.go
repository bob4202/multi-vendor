package payment_test

// A Connect account has no keys of its own. Every path that talks to the
// provider (checkout, jobs, reconcile) must use the shop's account, not
// try to decrypt a key. Requires DATABASE_URL.

import (
	"testing"

	"github.com/google/uuid"

	"ecommerce/backend/internal/payment"
)

func TestConnectAccountPaymentsUseShopAccount(t *testing.T) {
	e := newRefundEnv(t, 1000)
	acct := "acct_test_" + uuid.NewString()[:8]
	if _, err := e.pool.Exec(e.ctx, `UPDATE vendor_payment_accounts
		SET secret_key_enc = NULL, secret_key_last4 = NULL, webhook_id = NULL,
		    webhook_secret_enc = NULL, provider_account_id = $1
		WHERE id = $2`, acct, e.accountID); err != nil {
		t.Fatal(err)
	}

	job := e.queueRefund(400)
	e.runJobs()

	e.wantJobDone(job)
	if e.creds.ProviderAccountID != acct || e.creds.SecretKey != "" || e.creds.AccountID != e.accountID {
		t.Errorf("refund: provider built with %+v, want the shop's account %s and no key", e.creds, acct)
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
	if e.creds.ProviderAccountID != acct || e.creds.SecretKey != "" {
		t.Errorf("checkout: provider built with %+v, want the shop's account %s and no key", e.creds, acct)
	}
}
