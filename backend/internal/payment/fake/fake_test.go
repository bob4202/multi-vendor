package fake_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"ecommerce/backend/internal/payment"
	"ecommerce/backend/internal/payment/fake"
)

// newFake resets the shared memory and builds a provider, like the service would.
func newFake(t *testing.T) payment.Provider {
	t.Helper()
	fake.Reset()
	p, err := fake.New(payment.Credentials{ProviderAccountID: "acct_fake_test"})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// newSession starts a payment for the given amount and returns its ref.
func newSession(t *testing.T, p payment.Provider, amount int64) string {
	t.Helper()
	s, err := p.CreateSession(context.Background(), payment.SessionInput{
		PaymentID: uuid.New(),
		Amount:    amount,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s.ProviderRef
}

func TestCreateSessionSamePaymentSameRef(t *testing.T) {
	p := newFake(t)
	in := payment.SessionInput{PaymentID: uuid.New(), Amount: 2450}

	a, err := p.CreateSession(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.CreateSession(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if a.ProviderRef != b.ProviderRef {
		t.Fatalf("same payment id should give the same ref: %q vs %q", a.ProviderRef, b.ProviderRef)
	}
	if a.RedirectURL == "" {
		t.Fatal("redirect url should not be empty")
	}
}

func TestCaptureLessThanHold(t *testing.T) {
	p := newFake(t)
	ctx := context.Background()
	ref := newSession(t, p, 2450)

	if err := p.Capture(ctx, ref, 2210, "job-1"); err != nil {
		t.Fatal(err)
	}
	// Same key again: a safe retry, not a second capture.
	if err := p.Capture(ctx, ref, 2210, "job-1"); err != nil {
		t.Fatalf("same key should be a safe retry, got %v", err)
	}
	// A different key is a genuinely new capture.
	if err := p.Capture(ctx, ref, 100, "job-2"); !errors.Is(err, payment.ErrAlreadyCaptured) {
		t.Fatalf("want ErrAlreadyCaptured, got %v", err)
	}
}

func TestCaptureMoreThanHold(t *testing.T) {
	p := newFake(t)
	ref := newSession(t, p, 1000)

	err := p.Capture(context.Background(), ref, 1001, "job-1")
	if !errors.Is(err, payment.ErrNotCapturable) {
		t.Fatalf("want ErrNotCapturable, got %v", err)
	}
}

func TestVoid(t *testing.T) {
	p := newFake(t)
	ctx := context.Background()

	// Void, then capture: no longer possible.
	ref := newSession(t, p, 1000)
	if err := p.Void(ctx, ref, "void-1"); err != nil {
		t.Fatal(err)
	}
	if err := p.Capture(ctx, ref, 1000, "cap-1"); !errors.Is(err, payment.ErrNotCapturable) {
		t.Fatalf("want ErrNotCapturable after void, got %v", err)
	}

	// Capture, then void: too late, you must refund instead.
	ref2 := newSession(t, p, 1000)
	if err := p.Capture(ctx, ref2, 1000, "cap-2"); err != nil {
		t.Fatal(err)
	}
	if err := p.Void(ctx, ref2, "void-2"); !errors.Is(err, payment.ErrAlreadyCaptured) {
		t.Fatalf("want ErrAlreadyCaptured, got %v", err)
	}
}

func TestRefund(t *testing.T) {
	p := newFake(t)
	ctx := context.Background()
	ref := newSession(t, p, 2450)

	// Nothing captured yet, so nothing to refund.
	if _, err := p.Refund(ctx, ref, 100, "ref-0"); !errors.Is(err, payment.ErrNotRefundable) {
		t.Fatalf("want ErrNotRefundable, got %v", err)
	}

	if err := p.Capture(ctx, ref, 2210, "cap-1"); err != nil {
		t.Fatal(err)
	}

	first, err := p.Refund(ctx, ref, 500, "ref-1")
	if err != nil {
		t.Fatal(err)
	}
	again, err := p.Refund(ctx, ref, 500, "ref-1")
	if err != nil || again != first {
		t.Fatalf("same key should return the same refund ref: %q vs %q (err %v)", first, again, err)
	}

	// 2210 captured - 500 refunded = 1710 left.
	if _, err := p.Refund(ctx, ref, 1711, "ref-2"); !errors.Is(err, payment.ErrRefundTooLarge) {
		t.Fatalf("want ErrRefundTooLarge, got %v", err)
	}
	if _, err := p.Refund(ctx, ref, 1710, "ref-3"); err != nil {
		t.Fatalf("refunding the exact remainder should work, got %v", err)
	}
}

func TestZeroAmountsRejected(t *testing.T) {
	p := newFake(t)
	ctx := context.Background()
	ref := newSession(t, p, 1000)

	if err := p.Capture(ctx, ref, 0, "cap-0"); err == nil {
		t.Fatal("capturing 0 should fail")
	}
	if err := p.Capture(ctx, ref, 1000, "cap-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Refund(ctx, ref, 0, "ref-0"); err == nil {
		t.Fatal("refunding 0 should fail")
	}
}

func TestFailNextThenRetry(t *testing.T) {
	p := newFake(t)
	ctx := context.Background()
	ref := newSession(t, p, 1000)

	boom := errors.New("provider down")
	fake.FailNext(boom)
	if err := p.Capture(ctx, ref, 1000, "job-1"); !errors.Is(err, boom) {
		t.Fatalf("want injected error, got %v", err)
	}
	// The failure clears itself, so the retry with the same key works.
	if err := p.Capture(ctx, ref, 1000, "job-1"); err != nil {
		t.Fatalf("retry after failure should work, got %v", err)
	}
}

func TestParseEvent(t *testing.T) {
	pid := uuid.New()
	post := func(body string) (payment.Event, bool, error) { return fake.ParseEvent([]byte(body)) }

	good := `{"id":"evt_1","kind":"authorised","payment_id":"` + pid.String() + `","amount":2450}`
	ev, ok, err := post(good)
	if err != nil || !ok {
		t.Fatalf("good webhook: ok=%v err=%v", ok, err)
	}
	if ev.Kind != payment.EventAuthorised || ev.PaymentID != pid || ev.Amount != 2450 {
		t.Fatalf("unexpected event: %+v", ev)
	}
	if ev.ProviderRef != "fake_"+pid.String() {
		t.Fatalf("provider ref should default to the CreateSession ref, got %q", ev.ProviderRef)
	}

	// No event id: rejected.
	if _, _, err := post(`{"kind":"authorised","payment_id":"` + pid.String() + `"}`); err == nil {
		t.Fatal("an event without an id should be rejected")
	}

	// A failed event carries its decline code.
	failed := `{"id":"evt_3","kind":"failed","payment_id":"` + pid.String() + `","failure_code":"generic_decline"}`
	if ev, ok, err := post(failed); !ok || err != nil || ev.FailureCode != "generic_decline" {
		t.Fatalf("failed event should keep its code: %+v ok=%v err=%v", ev, ok, err)
	}

	// A kind we don't know: ignored, not an error.
	odd := `{"id":"evt_2","kind":"banana","payment_id":"` + pid.String() + `"}`
	if _, ok, err := post(odd); ok || err != nil {
		t.Fatalf("unknown kind should be ignored: ok=%v err=%v", ok, err)
	}
}

// The fake sign-up acts like Stripe's: the same key, the same account.
func TestOnboarderCreateAccount(t *testing.T) {
	o := fake.Onboarder{}
	a, live, err := o.CreateAccount(context.Background(), "connect-account-1")
	b, _, _ := o.CreateAccount(context.Background(), "connect-account-1")
	c, _, _ := o.CreateAccount(context.Background(), "connect-account-2")
	if err != nil || live || a != b || a == c || !strings.HasPrefix(a, "acct_fake_") {
		t.Fatalf("accounts %q %q %q live=%v err=%v", a, b, c, live, err)
	}
}

func TestCheckSessionStillOpen(t *testing.T) {
	p := newFake(t)
	ref := newSession(t, p, 2450)

	ev, ok, err := p.CheckSession(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("a session nobody paid should be still open, got %+v", ev)
	}
}

func TestCheckSessionOutcomes(t *testing.T) {
	for _, kind := range []payment.EventKind{payment.EventAuthorised, payment.EventFailed, payment.EventExpired} {
		t.Run(string(kind), func(t *testing.T) {
			p := newFake(t)
			ref := newSession(t, p, 2450)
			fake.SetSessionOutcome(ref, kind)

			ev, ok, err := p.CheckSession(context.Background(), ref)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				t.Fatal("want an event, got still open")
			}
			if ev.Kind != kind || ev.Amount != 2450 || ev.ProviderRef != ref || ev.ID == "" {
				t.Fatalf("unexpected event: %+v", ev)
			}
			// Capture later needs PaymentRef, and the event must point at our payment.
			if ev.PaymentRef != ref || "fake_"+ev.PaymentID.String() != ref {
				t.Fatalf("refs don't line up: %+v", ev)
			}
		})
	}
}

func TestCheckSessionPaidThenCapture(t *testing.T) {
	p := newFake(t)
	ref := newSession(t, p, 2450)
	fake.SetSessionOutcome(ref, payment.EventAuthorised)

	ev, _, err := p.CheckSession(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	// The PaymentRef from the check is the one Capture takes.
	if err := p.Capture(context.Background(), ev.PaymentRef, 2450, "cap-1"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckSessionUnknown(t *testing.T) {
	p := newFake(t)
	if _, _, err := p.CheckSession(context.Background(), "fake_nope"); err == nil {
		t.Fatal("want an error for a session that doesn't exist")
	}
}

func TestCheckSessionProviderDown(t *testing.T) {
	p := newFake(t)
	ref := newSession(t, p, 2450)
	fake.SetSessionOutcome(ref, payment.EventAuthorised)
	fake.FailNext(errors.New("provider down"))

	if _, _, err := p.CheckSession(context.Background(), ref); err == nil {
		t.Fatal("want the injected error")
	}
	// The next round works again.
	if _, ok, err := p.CheckSession(context.Background(), ref); err != nil || !ok {
		t.Fatalf("second check: ok=%v err=%v", ok, err)
	}
}
