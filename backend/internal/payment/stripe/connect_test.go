package stripe

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	stripeapi "github.com/stripe/stripe-go/v87"

	"ecommerce/backend/internal/payment"
)

// recorder stands in for Stripe's servers: it keeps the account each
// request was sent for and answers with an empty object.
type recorder struct {
	accounts []string
	fail     error // returned by every call when set
}

func (r *recorder) note(p *stripeapi.Params) {
	acct := "" // "" = sent as the platform itself
	if p != nil && p.StripeAccount != nil {
		acct = *p.StripeAccount
	}
	r.accounts = append(r.accounts, acct)
}

func (r *recorder) Call(_, _, _ string, params stripeapi.ParamsContainer, _ stripeapi.LastResponseSetter) error {
	r.note(params.GetParams())
	return r.fail
}

func (r *recorder) CallStreaming(_, _, _ string, params stripeapi.ParamsContainer, _ stripeapi.StreamingLastResponseSetter) error {
	r.note(params.GetParams())
	return nil
}

func (r *recorder) CallRaw(_, _, _ string, _ []byte, params *stripeapi.Params, _ stripeapi.LastResponseSetter) error {
	r.note(params)
	return nil
}

func (r *recorder) CallMultipart(_, _, _, _ string, _ *bytes.Buffer, params *stripeapi.Params, _ stripeapi.LastResponseSetter) error {
	r.note(params)
	return nil
}

func (r *recorder) SetMaxNetworkRetries(int64) {}

// MV-98: a call without the shop's account would take the money into the
// platform's own Stripe balance. Every payment call must name the shop.
func TestConnectCallsNameTheShop(t *testing.T) {
	rec := &recorder{}
	all := &stripeapi.Backends{API: rec, Connect: rec, Uploads: rec, MeterEvents: rec}
	s := &Stripe{
		client:  stripeapi.NewClient("sk_test_platform", stripeapi.WithBackends(accountBackends(all, "acct_shop"))),
		account: "acct_shop",
	}
	ctx := context.Background()

	_, _ = s.CreateSession(ctx, payment.SessionInput{
		PaymentID: uuid.New(), Amount: 1000, Currency: "gbp", Reference: "Order",
		SuccessURL: "https://shop.test/ok", CancelURL: "https://shop.test/cancel",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	_, _, _ = s.CheckSession(ctx, "cs_1") // the empty answer is an error; only the request matters
	_ = s.Capture(ctx, "pi_1", 1000, "cap")
	_ = s.Void(ctx, "pi_1", "void")
	_, _ = s.Refund(ctx, "pi_1", 500, "ref")

	if len(rec.accounts) != 5 {
		t.Fatalf("%d requests, want 5", len(rec.accounts))
	}
	for i, acct := range rec.accounts {
		if acct != "acct_shop" {
			t.Errorf("request %d sent for %q, want acct_shop", i+1, acct)
		}
	}

	// A request with no params can't name the shop, so it's never sent.
	if err := (onAccount{rec, "acct_shop"}).CallRaw("POST", "/v1/x", "k", nil, nil, nil); !errors.Is(err, errNoParams) {
		t.Errorf("CallRaw without params = %v, want errNoParams", err)
	}
}

// The factory must build a Connect provider on the shop's account.
func TestFactoryUsesShopAccount(t *testing.T) {
	p, err := NewFactory("sk_test_platform", "whsec_x")(payment.Credentials{ProviderAccountID: "acct_shop"})
	if err != nil {
		t.Fatal(err)
	}
	c := p.(*Stripe).client
	for name, b := range map[string]stripeapi.Backend{
		"checkout sessions": c.V1CheckoutSessions.B,
		"payment intents":   c.V1PaymentIntents.B,
		"refunds":           c.V1Refunds.B,
	} {
		if on, ok := b.(onAccount); !ok || on.account != "acct_shop" {
			t.Errorf("%s backend = %T, want onAccount for acct_shop", name, b)
		}
	}
}

// PAY-28 with Connect: only account_invalid means the shop cut us off. A
// 401 or 403 is our platform key, and must not turn every shop's card off.
func TestConnectErrors(t *testing.T) {
	connect := &Stripe{account: "acct_shop"}
	pasted := &Stripe{}
	tests := []struct {
		name    string
		s       *Stripe
		err     *stripeapi.Error
		revoked bool
	}{
		{"connect: shop disconnected us", connect, &stripeapi.Error{HTTPStatusCode: 403, Code: stripeapi.ErrorCodeAccountInvalid}, true},
		{"connect: platform key revoked", connect, &stripeapi.Error{HTTPStatusCode: 401}, false},
		{"connect: platform key lacks permission", connect, &stripeapi.Error{HTTPStatusCode: 403}, false},
		{"pasted key: revoked", pasted, &stripeapi.Error{HTTPStatusCode: 401}, true},
	}
	for _, tt := range tests {
		got := tt.s.fail(opCapture, tt.err)
		if errors.Is(got, payment.ErrInvalidCredentials) != tt.revoked {
			t.Errorf("%s: %v, want revoked=%v", tt.name, got, tt.revoked)
		}
	}

	// The usual mapping still applies on a Connect account.
	got := connect.fail(opCapture, &stripeapi.Error{HTTPStatusCode: 400, Code: stripeapi.ErrorCodeChargeAlreadyCaptured})
	if !errors.Is(got, payment.ErrAlreadyCaptured) {
		t.Errorf("already captured on Connect = %v, want ErrAlreadyCaptured", got)
	}
}

// A sign-up link for an account that disconnected us must say so, so
// onboarding starts a new account instead of failing with 502 forever.
func TestOnboardingLinkLostAccount(t *testing.T) {
	for _, tt := range []struct {
		err  *stripeapi.Error
		lost bool
	}{
		{&stripeapi.Error{HTTPStatusCode: 403, Code: stripeapi.ErrorCodeAccountInvalid}, true},
		{&stripeapi.Error{HTTPStatusCode: 500}, false},
	} {
		rec := &recorder{fail: tt.err}
		all := &stripeapi.Backends{API: rec, Connect: rec, Uploads: rec, MeterEvents: rec}
		o := &Onboarder{client: stripeapi.NewClient("sk_test_platform", stripeapi.WithBackends(all))}
		_, _, err := o.OnboardingLink(context.Background(), "acct_gone", "https://p.test/r", "https://p.test/f")
		if errors.Is(err, payment.ErrAccountLost) != tt.lost {
			t.Errorf("HTTP %d %q: err = %v, want lost=%v", tt.err.HTTPStatusCode, tt.err.Code, err, tt.lost)
		}
	}
}

// Stripe refuses new Connect accounts on v1; this is the v2 shape agreed
// for MV-11: a merchant the shop owns, which pays its own fees and losses.
func TestAccountParams(t *testing.T) {
	p := accountParams()
	if *p.Dashboard != "full" || *p.Identity.Country != "gb" ||
		*p.Defaults.Responsibilities.FeesCollector != "stripe" ||
		*p.Defaults.Responsibilities.LossesCollector != "stripe" ||
		!*p.Configuration.Merchant.Capabilities.CardPayments.Requested {
		t.Errorf("account params = %+v", p)
	}
}
