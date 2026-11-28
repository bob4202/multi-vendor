package stripe

import (
	"context"
	"errors"
	"testing"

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
