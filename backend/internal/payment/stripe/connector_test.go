package stripe

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	stripeapi "github.com/stripe/stripe-go/v87"

	"ecommerce/backend/internal/payment"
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

// New stores the result, so VerifyCredentials can report it.
func TestNewSetsLive(t *testing.T) {
	for key, want := range map[string]bool{"rk_test_x": false, "sk_live_x": true} {
		p, err := New(payment.Credentials{SecretKey: key})
		if err != nil {
			t.Fatalf("New(%q): %v", key, err)
		}
		if got := p.(*Stripe).live; got != want {
			t.Errorf("New(%q).live = %v, want %v", key, got, want)
		}
	}
}

func TestVerifyCredentials(t *testing.T) {
	p := testProvider(t).(*Stripe)

	info, err := p.VerifyCredentials(context.Background())
	if err != nil {
		t.Fatalf("VerifyCredentials: %v", err)
	}
	if info.Live {
		t.Error("Live = true for a test key")
	}
	t.Logf("account name: %q", info.DisplayName) // may be empty on a fresh test account
}

func TestVerifyCredentialsRejectsBadKey(t *testing.T) {
	testKey(t) // calls Stripe, so only with a key set

	p, err := New(payment.Credentials{SecretKey: "sk_test_not_a_real_key"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = p.(*Stripe).VerifyCredentials(context.Background())
	if !errors.Is(err, payment.ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
	if want := "stripe: verify key: payment: invalid credentials"; err.Error() != want {
		t.Errorf("text = %q, want %q (nothing from Stripe's response, no key)", err.Error(), want)
	}
}

// No network: every event we subscribe to is one ParseWebhook turns into
// ours. Catches an event added to webhookEvents but not to the switch.
func TestWebhookEventsAreHandled(t *testing.T) {
	meta := map[string]any{"payment_id": uuid.NewString()}
	intent := map[string]any{
		"id": "pi_1", "object": "payment_intent", "metadata": meta,
		"status": "requires_capture", "amount_capturable": 1000,
	}
	objects := map[stripeapi.EventType]map[string]any{
		stripeapi.EventTypeCheckoutSessionExpired: {"id": "cs_1", "object": "checkout.session", "metadata": meta},
		stripeapi.EventTypeChargeRefunded:         {"id": "ch_1", "object": "charge", "metadata": meta, "payment_intent": "pi_1", "amount_refunded": 100},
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

// No network: a missing url or id is our bug, caught before calling Stripe.
func TestConnectorRefusesEmptyInput(t *testing.T) {
	p, _ := New(payment.Credentials{SecretKey: "sk_test_x"})
	s := p.(*Stripe)
	if _, _, err := s.RegisterWebhook(context.Background(), ""); err == nil {
		t.Error("RegisterWebhook with no url: want an error")
	}
	if err := s.DeleteWebhook(context.Background(), ""); err == nil {
		t.Error("DeleteWebhook with no id: want an error")
	}
}

// With a test key: register an endpoint in the test account, check what
// Stripe stored, delete it, and delete it again.
func TestRegisterAndDeleteWebhook(t *testing.T) {
	s := testProvider(t).(*Stripe)
	ctx := context.Background()

	// Stripe needs a public https URL; nothing is ever sent to it in a test.
	url := "https://example.com/v1/webhooks/stripe/" + uuid.NewString()
	id, secret, err := s.RegisterWebhook(ctx, url)
	if err != nil {
		t.Fatalf("RegisterWebhook: %v", err)
	}
	// Leave nothing behind in the dashboard, even if a check below fails.
	t.Cleanup(func() { _ = s.DeleteWebhook(context.Background(), id) })

	if !strings.HasPrefix(id, "we_") {
		t.Errorf("id = %q, want a we_ id", id)
	}
	if !strings.HasPrefix(secret, "whsec_") {
		t.Error("secret isn't a whsec_ signing secret") // never print it
	}

	got, err := s.client.V1WebhookEndpoints.Retrieve(ctx, id, nil)
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}
	if got.URL != url {
		t.Errorf("URL = %q, want %q", got.URL, url)
	}
	if got.APIVersion != stripeapi.APIVersion {
		t.Errorf("APIVersion = %q, want %q", got.APIVersion, stripeapi.APIVersion)
	}
	want := make([]string, len(webhookEvents))
	for i, e := range webhookEvents {
		want[i] = string(e)
	}
	slices.Sort(want)
	events := slices.Sorted(slices.Values(got.EnabledEvents))
	if !slices.Equal(events, want) {
		t.Errorf("events = %v, want %v", events, want)
	}

	if err := s.DeleteWebhook(ctx, id); err != nil {
		t.Fatalf("DeleteWebhook: %v", err)
	}
	if err := s.DeleteWebhook(ctx, id); err != nil {
		t.Errorf("second DeleteWebhook = %v, want nil (already gone is done)", err)
	}
}
