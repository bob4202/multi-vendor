package stripe

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	stripeapi "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"ecommerce/backend/internal/payment"
)

// webhookEvents are the payment events paymentEvent turns into ours. The
// Connect webhook subscribes to them (connectWebhookEvents). Adding one?
// Add its case to the switch below too (TestWebhookEventsAreHandled checks).
var webhookEvents = []stripeapi.EventType{
	stripeapi.EventTypePaymentIntentAmountCapturableUpdated,
	stripeapi.EventTypePaymentIntentPaymentFailed,
	stripeapi.EventTypePaymentIntentSucceeded,
	stripeapi.EventTypePaymentIntentCanceled,
	stripeapi.EventTypeCheckoutSessionExpired,
	stripeapi.EventTypeRefundCreated,
	stripeapi.EventTypeRefundFailed,
	stripeapi.EventTypeRefundUpdated,
}

// verifyWebhook checks the signature on the raw body before anything is
// decoded. The webhook may run on an older Stripe API version than this
// library; the fields we read are the same in all of them.
func verifyWebhook(r *http.Request, body []byte, secret string) (stripeapi.Event, error) {
	e, err := webhook.ConstructEventWithOptions(body, r.Header.Get("Stripe-Signature"), secret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
	if err != nil {
		return e, fmt.Errorf("stripe webhook: %w", err)
	}
	if e.Data == nil {
		return e, fmt.Errorf("stripe webhook %s: no data object", e.ID)
	}
	return e, nil
}

// paymentEvent turns one checked Stripe event into ours
// (payments-guide.md, "Webhook events to map").
//
//   - err: the body is bad (the webhook answers 400)
//   - ok = false: an event we don't use, or a payment that isn't ours
//     (the webhook answers 200, so Stripe stops sending it)
func paymentEvent(e stripeapi.Event, body []byte) (payment.Event, bool, error) {
	ev := payment.Event{ID: e.ID, Raw: body}
	var metadata map[string]string

	switch e.Type {
	case stripeapi.EventTypePaymentIntentAmountCapturableUpdated,
		stripeapi.EventTypePaymentIntentPaymentFailed,
		stripeapi.EventTypePaymentIntentSucceeded,
		stripeapi.EventTypePaymentIntentCanceled:
		var pi stripeapi.PaymentIntent
		if err := json.Unmarshal(e.Data.Raw, &pi); err != nil {
			return payment.Event{}, false, fmt.Errorf("stripe webhook %s: decode payment intent: %w", e.ID, err)
		}
		metadata = pi.Metadata
		ev.ProviderRef = pi.ID
		ev.PaymentRef = pi.ID

		switch e.Type {
		case stripeapi.EventTypePaymentIntentAmountCapturableUpdated:
			// Only a real hold counts: the card is held and there's money
			// to capture.
			if pi.Status != stripeapi.PaymentIntentStatusRequiresCapture || pi.AmountCapturable <= 0 {
				return payment.Event{}, false, nil
			}
			ev.Kind = payment.EventAuthorised
			ev.Amount = pi.AmountCapturable
		case stripeapi.EventTypePaymentIntentPaymentFailed:
			ev.Kind = payment.EventFailed
			// latest_charge is only an id in webhooks; the error is on the intent.
			if le := pi.LastPaymentError; le != nil {
				ev.FailureCode = string(le.DeclineCode) // the detail, e.g. generic_decline
				if ev.FailureCode == "" {
					ev.FailureCode = string(le.Code) // e.g. expired_card has no decline code
				}
			}
		case stripeapi.EventTypePaymentIntentSucceeded:
			ev.Kind = payment.EventCaptured
			ev.Amount = pi.AmountReceived
		case stripeapi.EventTypePaymentIntentCanceled:
			ev.Kind = payment.EventVoided
		}

	case stripeapi.EventTypeCheckoutSessionExpired:
		var cs stripeapi.CheckoutSession
		if err := json.Unmarshal(e.Data.Raw, &cs); err != nil {
			return payment.Event{}, false, fmt.Errorf("stripe webhook %s: decode checkout session: %w", e.ID, err)
		}
		metadata = cs.Metadata
		ev.Kind = payment.EventExpired
		ev.ProviderRef = cs.ID
		if cs.PaymentIntent != nil {
			ev.PaymentRef = cs.PaymentIntent.ID
		}

	case stripeapi.EventTypeRefundCreated:
		var rf stripeapi.Refund
		if err := json.Unmarshal(e.Data.Raw, &rf); err != nil {
			return payment.Event{}, false, fmt.Errorf("stripe webhook %s: decode refund: %w", e.ID, err)
		}
		// One refund, made by our refund job or in the shop's Stripe
		// dashboard. rf.ID is what Refund returned to the job, so the two
		// count it once (payment_refunds). A refund that didn't go through
		// isn't money back.
		if rf.Status == stripeapi.RefundStatusFailed || rf.Status == stripeapi.RefundStatusCanceled || rf.PaymentIntent == nil {
			return payment.Event{}, false, nil
		}
		metadata = rf.Metadata
		ev.Kind = payment.EventRefunded
		ev.PaymentRef = rf.PaymentIntent.ID
		ev.RefundRef = rf.ID
		ev.RefundAmount = rf.Amount

	case stripeapi.EventTypeRefundFailed, stripeapi.EventTypeRefundUpdated:
		// A refund Stripe accepted (and we counted) that later failed, e.g.
		// the card was closed, or was canceled (that only comes as
		// refund.updated). The money stayed with the shop. Other updates
		// don't change what we count.
		var rf stripeapi.Refund
		if err := json.Unmarshal(e.Data.Raw, &rf); err != nil {
			return payment.Event{}, false, fmt.Errorf("stripe webhook %s: decode refund: %w", e.ID, err)
		}
		if rf.PaymentIntent == nil {
			return payment.Event{}, false, nil
		}
		if e.Type == stripeapi.EventTypeRefundUpdated && rf.Status != stripeapi.RefundStatusCanceled && rf.Status != stripeapi.RefundStatusFailed {
			return payment.Event{}, false, nil
		}
		metadata = rf.Metadata
		ev.Kind = payment.EventRefundFailed
		ev.PaymentRef = rf.PaymentIntent.ID
		ev.RefundRef = rf.ID
		ev.RefundAmount = rf.Amount
		if rf.FailureReason != "" {
			ev.FailureCode = string(rf.FailureReason)
		}

	default:
		return payment.Event{}, false, nil
	}

	// No payment_id of ours: a payment made some other way on the shop's
	// own Stripe account (their till, another website). Not ours to handle,
	// and an error would only make Stripe resend it for days.
	id, err := uuid.Parse(metadata["payment_id"])
	if err != nil {
		// A refund carries no metadata of ours: applyEvent finds the
		// payment by its payment intent instead.
		if ev.Kind == payment.EventRefunded || ev.Kind == payment.EventRefundFailed {
			return ev, true, nil
		}
		return payment.Event{}, false, nil
	}
	ev.PaymentID = id
	return ev, true, nil
}
