package httpapi

import (
	"errors"
	"net/http"
	"time"

	"ecommerce/backend/internal/payment"
)

// paymentAccountResponse is the shop's account on the payment provider.
type paymentAccountResponse struct {
	Provider    string    `json:"provider"`
	Live        bool      `json:"live"`
	DisplayName *string   `json:"display_name"`
	Status      string    `json:"status"`
	LastError   *string   `json:"last_error"`
	ConnectedAt time.Time `json:"connected_at"`
}

func toPaymentAccountResponse(a payment.Account) paymentAccountResponse {
	nilIfEmpty := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	return paymentAccountResponse{
		Provider:    a.Provider,
		Live:        a.Live,
		DisplayName: nilIfEmpty(a.DisplayName),
		Status:      a.Status,
		LastError:   nilIfEmpty(a.LastError),
		ConnectedAt: a.ConnectedAt,
	}
}

func (s *Server) handleVendorGetPayments(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	acc, err := s.payments.CurrentAccount(r.Context(), p.Vendor.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if acc == nil {
		writeJSON(w, http.StatusOK, nil) // card isn't set up
		return
	}
	writeJSON(w, http.StatusOK, toPaymentAccountResponse(*acc))
}

type onboardingResponse struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// POST /v1/vendor/payments/stripe/onboarding: a Stripe sign-up link for the
// owner. A second click reuses the same Stripe account. On a server without
// Stripe, the fake provider signs the shop up at once and the "link" is
// the portal's return page.
func (s *Server) handleVendorStripeOnboarding(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	link, err := s.payments.StartStripeOnboarding(r.Context(), p.Vendor.ID, p.User.ID)
	switch {
	case errors.Is(err, payment.ErrOnboardingOff):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, payment.ErrAlreadyConnected):
		writeError(w, http.StatusConflict, "card payments are already set up")
	case errors.Is(err, payment.ErrProviderUnavailable):
		s.logger.Warn("stripe unavailable during onboarding", "vendor_id", p.Vendor.ID, "error", err)
		writeError(w, http.StatusBadGateway, "Stripe didn't respond; try again in a moment")
	case err != nil:
		s.internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, onboardingResponse{URL: link.URL, ExpiresAt: link.ExpiresAt})
	}
}

func (s *Server) handleVendorDisconnectPayments(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if err := s.payments.DisconnectAccount(r.Context(), p.Vendor.ID, p.User.ID); err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
