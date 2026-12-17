-- +goose Up
-- Stripe Connect events name the shop by its Stripe account id. The unique
-- index from 0018 only covers active rows; events also need the connecting
-- and disabled ones (a disabled account still settles its payments).
CREATE INDEX vendor_payment_accounts_connect_lookup_idx
    ON vendor_payment_accounts (provider, provider_account_id, created_at DESC)
    WHERE provider_account_id IS NOT NULL;

-- +goose Down
DROP INDEX vendor_payment_accounts_connect_lookup_idx;
