package httpapi

import (
	"errors"
	"io"
	"net/http"

	"ecommerce/backend/internal/payment"
)

// Stripe's events are a few KB; this leaves plenty of room.
const maxWebhookBody = 1 << 20

// POST /v1/webhooks/stripe/connect - the platform's one Stripe Connect
// webhook: every shop's payment and account events, signed with
// STRIPE_CONNECT_WEBHOOK_SECRET.
func (s *Server) handleConnectWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read body")
		return
	}
	err = s.payments.HandleConnectWebhook(r.Context(), r, body)
	switch {
	case errors.Is(err, payment.ErrAccountNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, payment.ErrBadWebhook):
		s.logger.Warn("connect webhook rejected", "error", err)
		writeError(w, http.StatusBadRequest, "invalid webhook")
	case err != nil:
		s.internalError(w, r, err) // 500: Stripe retries later
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
	}
}
