-- +goose Up
-- Connect 5 (MV-100): every payment account is a shop's account on the
-- provider (Stripe Connect, or the fake one that acts like it). Shops no
-- longer paste keys, so the key and per-shop webhook columns go.

-- The fake provider acts like Connect: each vendor gets a fake shop
-- account id. All of a vendor's fake rows share it, as reconnecting to
-- the same Stripe account would.
UPDATE vendor_payment_accounts
SET provider_account_id = 'acct_fake_' || replace(vendor_id::text, '-', '')
WHERE provider = 'fake' AND provider_account_id IS NULL;

-- Stripe pasted-key rows can't be used without their key: turn them off.
-- They stay for the payments that point at them, with an id that no
-- Stripe account has, so nothing can be charged through them. The owner
-- connects with Stripe Connect instead.
UPDATE vendor_payment_accounts
SET status = 'disabled',
    provider_account_id = 'retired_key_' || replace(id::text, '-', ''),
    last_error = 'Pasted keys are no longer used. Connect with Stripe instead.'
WHERE provider_account_id IS NULL;

ALTER TABLE vendor_payment_accounts DROP CONSTRAINT vendor_payment_accounts_kind_check;
ALTER TABLE vendor_payment_accounts DROP CONSTRAINT vendor_payment_accounts_active_webhook_check;
ALTER TABLE vendor_payment_accounts
    DROP COLUMN secret_key_enc,
    DROP COLUMN secret_key_last4,
    DROP COLUMN webhook_id,
    DROP COLUMN webhook_secret_enc;
ALTER TABLE vendor_payment_accounts ALTER COLUMN provider_account_id SET NOT NULL;

-- +goose Down
-- The keys are gone for good; this only brings the columns back, empty.
ALTER TABLE vendor_payment_accounts ALTER COLUMN provider_account_id DROP NOT NULL;
ALTER TABLE vendor_payment_accounts
    ADD COLUMN secret_key_enc BYTEA,
    ADD COLUMN secret_key_last4 TEXT,
    ADD COLUMN webhook_id TEXT,
    ADD COLUMN webhook_secret_enc BYTEA;
ALTER TABLE vendor_payment_accounts ADD CONSTRAINT vendor_payment_accounts_kind_check CHECK (
    secret_key_enc IS NOT NULL OR provider_account_id IS NOT NULL
);
ALTER TABLE vendor_payment_accounts ADD CONSTRAINT vendor_payment_accounts_active_webhook_check CHECK (
    status <> 'active' OR webhook_secret_enc IS NOT NULL OR provider_account_id IS NOT NULL
);
