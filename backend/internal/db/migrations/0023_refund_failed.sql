-- +goose Up
-- A refund the provider accepted can still fail later (Stripe's
-- refund.failed: the card was closed, the bank sent it back). Then the
-- customer didn't get the money, so it must stop counting as refunded.
-- The row stays, marked failed, so the refund's id is still known: a late
-- "refund created" for it can't count it again.
ALTER TABLE payment_refunds ADD COLUMN failed_at TIMESTAMPTZ;

-- +goose Down
-- Failed refunds would count again: drop them first so the totals stay true.
DELETE FROM payment_refunds WHERE failed_at IS NOT NULL;
ALTER TABLE payment_refunds DROP COLUMN failed_at;
