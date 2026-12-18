package stripe

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	stripeapi "github.com/stripe/stripe-go/v87"

	"ecommerce/backend/internal/payment"
)

// A refund Stripe creates already failed or canceled gave no money back:
// Refund must say so (MV-6), never hand back an id the job would count.
func TestRefundFailedOnTheSpot(t *testing.T) {
	for _, status := range []string{"failed", "canceled", "succeeded"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"re_1","object":"refund","amount":500,"status":"`+status+`"}`)
		}))
		backends := stripeapi.NewBackendsWithConfig(&stripeapi.BackendConfig{
			URL:           stripeapi.String(srv.URL),
			LeveledLogger: &stripeapi.LeveledLogger{Level: stripeapi.LevelNull},
		})
		s := &Stripe{client: stripeapi.NewClient("sk_test_offline", stripeapi.WithBackends(backends))}

		ref, err := s.Refund(context.Background(), "pi_1", 500, "idem-1")
		srv.Close()
		if status == "succeeded" {
			if err != nil || ref != "re_1" {
				t.Errorf("succeeded: got %q, %v; want re_1", ref, err)
			}
			continue
		}
		if !errors.Is(err, payment.ErrNotRefundable) || ref != "" {
			t.Errorf("%s: got %q, %v; want ErrNotRefundable and no id", status, ref, err)
		}
	}
}
