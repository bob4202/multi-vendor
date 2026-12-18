package stripe

import (
	"testing"
	"time"

	"github.com/google/uuid"
	stripeapi "github.com/stripe/stripe-go/v87"
)

// No network: live or test comes from the key's prefix.
func TestIsLiveKey(t *testing.T) {
	cases := []struct {
		key  string
		live bool
	}{
		{"sk_test_abc", false},
		{"rk_test_abc", false}, // the restricted key we ask shops for
		{"sk_live_abc", true},
		{"rk_live_abc", true},
		{"pk_test_abc", true}, // a publishable key isn't a test secret key: don't let it through as test
		{"something_else", true},
	}
	for _, c := range cases {
		if got := isLiveKey(c.key); got != c.live {
			t.Errorf("isLiveKey(%q) = %v, want %v", c.key, got, c.live)
		}
	}
}

// ours. Catches an event added to webhookEvents but not to the switch.
func TestWebhookEventsAreHandled(t *testing.T) {
	meta := map[string]any{"payment_id": uuid.NewString()}
	intent := map[string]any{
		"id": "pi_1", "object": "payment_intent", "metadata": meta,
		"status": "requires_capture", "amount_capturable": 1000,
	}
	objects := map[stripeapi.EventType]map[string]any{
		stripeapi.EventTypeCheckoutSessionExpired: {"id": "cs_1", "object": "checkout.session", "metadata": meta},
		stripeapi.EventTypeRefundCreated:          {"id": "re_1", "object": "refund", "payment_intent": "pi_1", "amount": 100, "status": "succeeded"},
		stripeapi.EventTypeRefundFailed:           {"id": "re_1", "object": "refund", "payment_intent": "pi_1", "amount": 100, "status": "failed", "failure_reason": "expired_or_canceled_card"},
		stripeapi.EventTypeRefundUpdated:          {"id": "re_1", "object": "refund", "payment_intent": "pi_1", "amount": 100, "status": "canceled"},
	}

	for _, typ := range webhookEvents {
		obj, ok := objects[typ]
		if !ok {
			obj = intent // the payment_intent.* events
		}
		_, handled, err := parse(t, stripeEvent(t, "evt_1", string(typ), obj), testWebhookSecret, time.Now())
		if err != nil || !handled {
			t.Errorf("%s: handled = %v, err = %v; add it to ParseWebhook's switch or drop it from webhookEvents", typ, handled, err)
		}
	}
}
