package stripe

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	stripeapi "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"ecommerce/backend/internal/payment"
)

// connectEvent builds a Connect webhook body: like stripeEvent, plus the
// shop's account ("" = an event about the platform itself).
func connectEvent(t *testing.T, typ, account string, object map[string]any) []byte {
	t.Helper()
	ev := map[string]any{
		"id": "evt_" + uuid.NewString()[:8], "object": "event", "api_version": "2020-08-27",
		"type": typ, "data": map[string]any{"object": object},
	}
	if account != "" {
		ev["account"] = account
	}
	body, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func parseConnect(t *testing.T, body []byte, secret string) (payment.ConnectEvent, bool, error) {
	t.Helper()
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: secret})
	r := httptest.NewRequest("POST", "/v1/webhooks/stripe/connect", bytes.NewReader(body))
	r.Header.Set("Stripe-Signature", signed.Header)
	o := &Onboarder{webhookSecret: testWebhookSecret}
	return o.ParseConnectWebhook(r, body)
}

func TestParseConnectWebhook(t *testing.T) {
	paymentID := uuid.New()
	intent := map[string]any{
		"id": "pi_1", "object": "payment_intent", "metadata": map[string]any{"payment_id": paymentID.String()},
		"status": "requires_capture", "amount_capturable": 1000,
	}

	// Signed with another secret: refused before anything is read.
	if _, _, err := parseConnect(t, connectEvent(t, "account.updated", "acct_1", map[string]any{"charges_enabled": true}), "whsec_wrong"); err == nil {
		t.Error("a wrongly signed event was accepted")
	}

	tests := []struct {
		name    string
		body    []byte
		ok      bool
		change  payment.AccountChange
		payment payment.EventKind
	}{
		{"ready", connectEvent(t, "account.updated", "acct_1", map[string]any{"object": "account", "id": "acct_1", "charges_enabled": true}), true, payment.AccountReady, ""},
		{"details still missing", connectEvent(t, "account.updated", "acct_1", map[string]any{"object": "account", "id": "acct_1", "charges_enabled": false}), false, "", ""},
		{"shop disconnected us", connectEvent(t, "account.application.deauthorized", "acct_1", map[string]any{"object": "application", "id": "ca_1"}), true, payment.AccountLost, ""},
		{"card held", connectEvent(t, "payment_intent.amount_capturable_updated", "acct_1", intent), true, "", payment.EventAuthorised},
		{"platform's own event", connectEvent(t, "payment_intent.amount_capturable_updated", "", intent), false, "", ""},
		{"event we don't use", connectEvent(t, "customer.created", "acct_1", map[string]any{"object": "customer", "id": "cus_1"}), false, "", ""},
	}
	for _, tt := range tests {
		ce, ok, err := parseConnect(t, tt.body, testWebhookSecret)
		if err != nil || ok != tt.ok {
			t.Errorf("%s: ok = %v, err = %v; want ok = %v", tt.name, ok, err, tt.ok)
			continue
		}
		if !ok {
			continue
		}
		if ce.Account != "acct_1" || ce.Change != tt.change || ce.Payment.Kind != tt.payment {
			t.Errorf("%s: got %+v", tt.name, ce)
		}
		if tt.payment != "" && ce.Payment.PaymentID != paymentID {
			t.Errorf("%s: payment id %s, want %s", tt.name, ce.Payment.PaymentID, paymentID)
		}
	}
}

// Every event the Connect webhook subscribes to is one we use.
func TestConnectWebhookEventsAreHandled(t *testing.T) {
	meta := map[string]any{"payment_id": uuid.NewString()}
	intent := map[string]any{
		"id": "pi_1", "object": "payment_intent", "metadata": meta,
		"status": "requires_capture", "amount_capturable": 1000,
	}
	objects := map[stripeapi.EventType]map[string]any{
		stripeapi.EventTypeCheckoutSessionExpired:         {"id": "cs_1", "object": "checkout.session", "metadata": meta},
		stripeapi.EventTypeRefundCreated:                  {"id": "re_1", "object": "refund", "payment_intent": "pi_1", "amount": 100, "status": "succeeded"},
		stripeapi.EventTypeRefundFailed:                   {"id": "re_1", "object": "refund", "payment_intent": "pi_1", "amount": 100, "status": "failed", "failure_reason": "expired_or_canceled_card"},
		stripeapi.EventTypeRefundUpdated:                  {"id": "re_1", "object": "refund", "payment_intent": "pi_1", "amount": 100, "status": "canceled"},
		stripeapi.EventTypeAccountUpdated:                 {"id": "acct_1", "object": "account", "charges_enabled": true},
		stripeapi.EventTypeAccountApplicationDeauthorized: {"id": "ca_1", "object": "application"},
	}
	for _, typ := range connectWebhookEvents {
		obj, ok := objects[typ]
		if !ok {
			obj = intent
		}
		_, handled, err := parseConnect(t, connectEvent(t, string(typ), "acct_1", obj), testWebhookSecret)
		if err != nil || !handled {
			t.Errorf("%s: handled = %v, err = %v; add it to ParseConnectWebhook or drop it from connectWebhookEvents", typ, handled, err)
		}
	}
}
