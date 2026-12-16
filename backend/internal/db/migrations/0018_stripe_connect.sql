-- +goose Up
-- Stripe Connect, step 1 (MV-96). A Connect account keeps only the shop's
-- Stripe account id (acct_…): the platform's key and webhook secret come from
-- the environment. Pasted-key rows keep working until Connect 5 (MV-100)
-- removes them, so this only adds and loosens.
ALTER TABLE vendor_payment_accounts ADD COLUMN provider_account_id TEXT;

-- A Connect row has no key of its own.
ALTER TABLE vendor_payment_accounts ALTER COLUMN secret_key_enc DROP NOT NULL;
ALTER TABLE vendor_payment_accounts ALTER COLUMN secret_key_last4 DROP NOT NULL;

-- Every row is one kind or the other: a pasted key, or a Connect account.
ALTER TABLE vendor_payment_accounts ADD CONSTRAINT vendor_payment_accounts_kind_check CHECK (
    secret_key_enc IS NOT NULL OR provider_account_id IS NOT NULL
);

-- An active row must be reachable by webhooks: its own (pasted key) or the
-- platform's one Connect webhook, which finds it by provider_account_id.
ALTER TABLE vendor_payment_accounts DROP CONSTRAINT vendor_payment_accounts_active_webhook_check;
ALTER TABLE vendor_payment_accounts ADD CONSTRAINT vendor_payment_accounts_active_webhook_check CHECK (
    status <> 'active' OR webhook_secret_enc IS NOT NULL OR provider_account_id IS NOT NULL
);

-- One Stripe account is active for one vendor only. Connect webhooks find
-- the shop with it (MV-99).
CREATE UNIQUE INDEX vendor_payment_accounts_provider_account_idx
    ON vendor_payment_accounts (provider, provider_account_id)
    WHERE status = 'active';

-- +goose Down
-- Connect rows have no key, so the old rules can't hold. Refuse instead of
-- deleting payment data.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM vendor_payment_accounts WHERE provider_account_id IS NOT NULL) THEN
        RAISE EXCEPTION 'Stripe Connect accounts exist; remove them before rolling back 0018';
    END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX IF EXISTS vendor_payment_accounts_provider_account_idx;
ALTER TABLE vendor_payment_accounts DROP CONSTRAINT vendor_payment_accounts_active_webhook_check;
ALTER TABLE vendor_payment_accounts ADD CONSTRAINT vendor_payment_accounts_active_webhook_check CHECK (
    status <> 'active' OR webhook_secret_enc IS NOT NULL
);
ALTER TABLE vendor_payment_accounts DROP CONSTRAINT vendor_payment_accounts_kind_check;
ALTER TABLE vendor_payment_accounts ALTER COLUMN secret_key_last4 SET NOT NULL;
ALTER TABLE vendor_payment_accounts ALTER COLUMN secret_key_enc SET NOT NULL;
ALTER TABLE vendor_payment_accounts DROP COLUMN provider_account_id;
