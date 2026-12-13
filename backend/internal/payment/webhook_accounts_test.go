package payment_test

// PAY-31: Stripe sends every event to every endpoint, so a shop that
// reconnected gets each event on its old account's URL too. The ignored
// copy must not make the right account's copy a duplicate. Requires
// DATABASE_URL.

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// oldAccount adds a disabled account for the same vendor, as left behind
// by a reconnect.
func (e *refundEnv) oldAccount() uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(e.ctx, `
		INSERT INTO vendor_payment_accounts (vendor_id, provider, live, secret_key_enc,
			secret_key_last4, webhook_id, webhook_secret_enc, status)
		SELECT vendor_id, provider, live, secret_key_enc, secret_key_last4,
			'fake_webhook_old', webhook_secret_enc, 'disabled'
		FROM vendor_payment_accounts WHERE id = $1
		RETURNING id`, e.accountID).Scan(&id)
	if err != nil {
		e.t.Fatalf("create old account: %v", err)
	}
	return id
}

func (e *refundEnv) sendTo(accountID uuid.UUID, body string) {
	e.t.Helper()
	req := httptest.NewRequest("POST", "/v1/webhooks/fake/"+accountID.String(), strings.NewReader(body))
	req.Header.Set("X-Fake-Secret", webhookSecret)
	if err := e.svc.HandleWebhook(e.ctx, "fake", accountID, req, []byte(body)); err != nil {
		e.t.Fatalf("webhook to %s: %v", accountID, err)
	}
}

func TestEventOnOldAccountFirstStillApplies(t *testing.T) {
	e := newRefundEnv(t, 2210)
	old := e.oldAccount()
	body := fmt.Sprintf(`{"id":"evt_both_%s","kind":"refunded","payment_id":%q,"amount":500,"refund_ref":"re_both_%s","refund_amount":500}`,
		e.paymentID, e.paymentID, e.paymentID)

	e.sendTo(old, body)
	e.want(0, "captured") // ignored: not the account the payment was made with
	e.sendTo(e.accountID, body)
	e.want(500, "partially_refunded")
	e.sendTo(e.accountID, body) // a resend on the right account is still a duplicate
	e.want(500, "partially_refunded")
}

// The dashboard-refund path finds the payment by its ref, scoped to the
// account, so the old account's copy finds nothing at all.
func TestDashboardRefundOnOldAccountFirstStillApplies(t *testing.T) {
	e := newRefundEnv(t, 2210)
	old := e.oldAccount()
	var paymentRef string
	if err := e.pool.QueryRow(e.ctx, `SELECT payment_ref FROM payments WHERE id = $1`, e.paymentID).Scan(&paymentRef); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"id":"evt_dash_both_%s","kind":"refunded","payment_ref":%q,"refund_ref":"re_dash_both_%s","refund_amount":300}`,
		e.paymentID, paymentRef, e.paymentID)

	e.sendTo(old, body)
	e.sendTo(e.accountID, body)
	e.want(300, "partially_refunded")
}
