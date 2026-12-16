package stripe

import (
	"testing"

	"ecommerce/backend/internal/payment"
)

// MV-96: a Connect account uses the platform's key and keeps the shop's
// acct_… id; a pasted-key account still uses its own key.
func TestNewFactory(t *testing.T) {
	build := NewFactory("sk_live_platform", "whsec_platform")

	p, err := build(payment.Credentials{ProviderAccountID: "acct_shop"})
	if err != nil {
		t.Fatalf("connect account: %v", err)
	}
	s := p.(*Stripe)
	if s.account != "acct_shop" || !s.live || s.webhookSecret != "whsec_platform" {
		t.Errorf("connect provider = account %q live %v secret %q", s.account, s.live, s.webhookSecret)
	}

	p, err = build(payment.Credentials{SecretKey: "sk_test_shop", WebhookSecret: "whsec_shop"})
	if err != nil {
		t.Fatalf("pasted key: %v", err)
	}
	s = p.(*Stripe)
	if s.account != "" || s.live || s.webhookSecret != "whsec_shop" {
		t.Errorf("pasted-key provider = account %q live %v secret %q", s.account, s.live, s.webhookSecret)
	}

	if _, err := NewFactory("", "")(payment.Credentials{ProviderAccountID: "acct_shop"}); err == nil {
		t.Error("a Connect account without a platform key was built")
	}
}
