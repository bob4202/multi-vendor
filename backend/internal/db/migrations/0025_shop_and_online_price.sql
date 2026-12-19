-- +goose Up
-- Two prices. shop_price: the price in the shop; the source controls it.
-- online_price: what customers pay in the app; we control it (MV-90).
-- NULL = same as the shop price.
ALTER TABLE branch_products RENAME COLUMN price TO shop_price;
ALTER TABLE branch_products ADD COLUMN online_price BIGINT
    CONSTRAINT branch_products_online_price_check CHECK (online_price >= 0);

-- +goose Down
-- One price again: keep what customers were paying.
UPDATE branch_products SET shop_price = online_price WHERE online_price IS NOT NULL;
ALTER TABLE branch_products DROP COLUMN online_price;
ALTER TABLE branch_products RENAME COLUMN shop_price TO price;
