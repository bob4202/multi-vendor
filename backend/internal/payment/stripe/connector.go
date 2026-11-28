package stripe

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	stripeapi "github.com/stripe/stripe-go/v87"

	"ecommerce/backend/internal/payment"
)

var _ payment.Connector = (*Stripe)(nil)

func (s *Stripe) VerifyCredentials(ctx context.Context) (payment.AccountInfo, error) {
	account, err := s.client.V1Accounts.Retrieve(ctx, nil)
	if err != nil {
		var e *stripeapi.Error
		if errors.As(err, &e) && e.HTTPStatusCode == http.StatusUnauthorized {
			return payment.AccountInfo{}, fmt.Errorf("stripe: verify key: %w", payment.ErrInvalidCredentials)
		}
		return payment.AccountInfo{}, fmt.Errorf("stripe: verify key: %w", err)
	}
	name := ""
	if account.BusinessProfile != nil {
		name = account.BusinessProfile.Name
	}
	if name == "" && account.Settings != nil && account.Settings.Dashboard != nil {
		name = account.Settings.Dashboard.DisplayName
	}

	return payment.AccountInfo{DisplayName: name, Live: s.live}, nil
}

func (s *Stripe) RegisterWebhook(ctx context.Context, url string) (webhookID, secret string, err error) {
	return "", "", nil
}

func (s *Stripe) DeleteWebhook(ctx context.Context, webhookID string) error {
	return nil
}
