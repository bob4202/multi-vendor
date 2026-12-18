-- +goose Up
-- Branches no longer have their own storefront key: the app's one key
-- (STOREFRONT_API_KEY) plus the address replaces it.
DROP INDEX IF EXISTS branches_storefront_api_key_hash_idx;
ALTER TABLE branches
    DROP COLUMN storefront_api_key_hash,
    DROP COLUMN storefront_api_key_prefix;

-- +goose Down
-- The old keys are gone; branches come back with none (issue new ones).
ALTER TABLE branches
    ADD COLUMN storefront_api_key_hash   BYTEA,
    ADD COLUMN storefront_api_key_prefix TEXT;
CREATE UNIQUE INDEX branches_storefront_api_key_hash_idx
    ON branches (storefront_api_key_hash)
    WHERE storefront_api_key_hash IS NOT NULL;
