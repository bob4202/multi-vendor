package httpapi

import (
	"errors"
	"net/http"
	"time"

	"ecommerce/backend/internal/payment"
)

// paymentAccountResponse is the shop's payment account. Never the key.
type paymentAccountResponse struct {
	Provider    string    `json:"provider"`
	Live        bool      `json:"live"`
	DisplayName *string   `json:"display_name"`
	KeyLast4    string    `json:"key_last4"`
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
		KeyLast4:    a.KeyLast4,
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

type connectPaymentsRequest struct {
	Provider  string `json:"provider"`
	SecretKey string `json:"secret_key"`
}

func (s *Server) handleVendorConnectPayments(w http.ResponseWriter, r *http.Request) {
	var req connectPaymentsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p := principalFromContext(r.Context())
	acc, err := s.payments.ConnectAccount(r.Context(), payment.ConnectInput{
		VendorID:  p.Vendor.ID,
		UserID:    p.User.ID,
		Provider:  req.Provider,
		SecretKey: req.SecretKey,
	})
	var verr *payment.ValidationError
	switch {
	case errors.As(err, &verr):
		writeIssues(w, "please fix the highlighted fields", verr.Issues)
	case errors.Is(err, payment.ErrConnectConflict):
		writeError(w, http.StatusConflict, "another connection finished at the same time; reload and try again")
	case errors.Is(err, payment.ErrProviderUnavailable):
		s.logger.Warn("payment provider unavailable during connect", "vendor_id", p.Vendor.ID, "error", err)
		writeError(w, http.StatusBadGateway, "the payment provider didn't respond; try again in a moment")
	case err != nil:
		s.internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, toPaymentAccountResponse(acc))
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
