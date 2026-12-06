-- +goose Up
-- One row per refund the provider made, from our refund job or from the
-- provider's webhook (including refunds made in the provider's dashboard).
-- refund_id is the provider's id (Stripe re_…), so the job and the webhook
-- reporting the same refund can only insert it once; payments.amount_refunded
-- is the sum of these rows.
CREATE TABLE payment_refunds (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    payment_id uuid NOT NULL REFERENCES payments (id) ON DELETE RESTRICT,
    refund_id text NOT NULL UNIQUE,
    amount bigint NOT NULL CHECK (amount > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- The refunded total sums a payment's refunds.
CREATE INDEX payment_refunds_payment_idx ON payment_refunds (payment_id);

-- Refund webhooks find the payment by the provider's payment reference
-- (Stripe's payment intent): a refund doesn't carry our payment_id.
CREATE INDEX payments_account_payment_ref_idx ON payments (payment_account_id, payment_ref)
    WHERE payment_ref IS NOT NULL;

-- +goose Down

DROP INDEX IF EXISTS payments_account_payment_ref_idx;
DROP TABLE IF EXISTS payment_refunds;

