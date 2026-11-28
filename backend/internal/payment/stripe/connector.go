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

// RegisterWebhook creates our endpoint in the shop's Stripe account for
// exactly the events ParseWebhook handles. Stripe shows the signing secret
// only in this response, so the caller must store it straight away.
func (s *Stripe) RegisterWebhook(ctx context.Context, url string) (webhookID, secret string, err error) {
	if url == "" {
		return "", "", errors.New("stripe: register webhook: no url")
	}

	events := make([]*string, len(webhookEvents))
	for i, e := range webhookEvents {
		events[i] = stripeapi.String(string(e))
	}

	endpoint, err := s.client.V1WebhookEndpoints.Create(ctx, &stripeapi.WebhookEndpointCreateParams{
		URL:           stripeapi.String(url),
		EnabledEvents: events,
		// Events arrive in the shape this library expects, whatever version
		// the shop's account is set to.
		APIVersion: stripeapi.String(stripeapi.APIVersion),
	})
	if err != nil {
		return "", "", fmt.Errorf("stripe: register webhook: %w", err)
	}
	return endpoint.ID, endpoint.Secret, nil
}

// DeleteWebhook removes our endpoint from the shop's Stripe account.
// Already gone (deleted by hand in the dashboard, or a retried cleanup)
// counts as done, like Void on a cancelled hold.
func (s *Stripe) DeleteWebhook(ctx context.Context, webhookID string) error {
	if webhookID == "" {
		return errors.New("stripe: delete webhook: no id")
	}

	_, err := s.client.V1WebhookEndpoints.Delete(ctx, webhookID, nil)
	if err != nil {
		var e *stripeapi.Error
		if errors.As(err, &e) && e.HTTPStatusCode == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("stripe: delete webhook: %w", err)
	}
	return nil
}
