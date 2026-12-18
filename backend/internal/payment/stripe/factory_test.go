package stripe

import (
	"testing"

	"ecommerce/backend/internal/payment"
)

// A shop's provider uses the platform's key and acts for the shop's acct_.
func TestNewFactory(t *testing.T) {
	build := NewFactory("sk_live_platform")

	p, err := build(payment.Credentials{ProviderAccountID: "acct_shop"})
	if err != nil {
		t.Fatalf("connect account: %v", err)
	}
	if s := p.(*Stripe); s.account != "acct_shop" || !s.live {
		t.Errorf("provider = account %q live %v", s.account, s.live)
	}

	if _, err := build(payment.Credentials{}); err == nil {
		t.Error("a provider with no shop account was built: it would charge the platform")
	}
	if _, err := NewFactory("")(payment.Credentials{ProviderAccountID: "acct_shop"}); err == nil {
		t.Error("a provider without a platform key was built")
	}
}
