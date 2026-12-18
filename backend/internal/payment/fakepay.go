package payment

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"ecommerce/backend/internal/db"
)

// The fake provider's hosted page (/fake-pay/{ref}), for local development.
// It plays the provider's side: Pay or Decline sends the event for the
// shop's account down the same path as Stripe's Connect webhook.

const fakeProvider = "fake"

var ErrFakePaymentNotFound = errors.New("fake payment not found")

// FakeCheckout is what the fake page shows.
type FakeCheckout struct {
	Reference string // the order's
	Amount    int64
	Status    string // the payment's
}

func (s *Service) fakePayment(ctx context.Context, providerRef string) (db.Payment, error) {
	if !s.providers.Has(fakeProvider) {
		return db.Payment{}, ErrFakePaymentNotFound
	}
	// Outside a transaction the lock is released at once: this is a read.
	p, err := s.queries.LockPaymentByProviderRef(ctx, db.LockPaymentByProviderRefParams{
		Provider: fakeProvider, ProviderRef: &providerRef,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Payment{}, ErrFakePaymentNotFound
	}
	return p, err
}

// FakeCheckoutInfo loads the payment behind a fake page.
func (s *Service) FakeCheckoutInfo(ctx context.Context, providerRef string) (FakeCheckout, error) {
	p, err := s.fakePayment(ctx, providerRef)
	if err != nil {
		return FakeCheckout{}, err
	}
	order, err := s.queries.GetOrderByID(ctx, p.OrderID)
	if err != nil {
		return FakeCheckout{}, err
	}
	return FakeCheckout{Reference: order.Reference, Amount: p.AmountAuthorised, Status: p.Status}, nil
}

// SimulateFakeEvent sends the event the fake provider would send for this
// payment: EventAuthorised for Pay, EventFailed for Decline.
func (s *Service) SimulateFakeEvent(ctx context.Context, providerRef string, kind EventKind) error {
	p, err := s.fakePayment(ctx, providerRef)
	if err != nil {
		return err
	}
	shop, err := s.queries.GetProviderAccountID(ctx, p.PaymentAccountID)
	if err != nil {
		return err
	}

	body, err := json.Marshal(map[string]any{"kind": kind, "payment_id": p.ID, "provider_ref": providerRef})
	if err != nil {
		return err
	}
	ev := Event{
		ID:          "evt_" + uuid.NewString(),
		Kind:        kind,
		PaymentID:   p.ID,
		ProviderRef: providerRef,
		PaymentRef:  providerRef, // the fake captures by the same ref
		Amount:      p.AmountAuthorised,
		Raw:         body,
	}
	if kind == EventFailed {
		ev.FailureCode = "generic_decline" // what Stripe's decline test card sends
	}
	return s.applyConnectEvent(ctx, fakeProvider, ConnectEvent{ID: ev.ID, Account: shop, Payment: ev})
}
