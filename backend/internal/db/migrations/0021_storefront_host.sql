-- +goose Up
-- One storefront app serves every store: it finds the branch from the web
-- address the customer used. That address is the host of the branch's
-- storefront URL (already set by admins for links in emails), so the host is
-- worked out from it here and can't drift. Port is left out:
-- http://leeds.localhost:3000 -> leeds.localhost.

-- Before this, several branches could share one URL (the seed gave every
-- demo branch http://localhost:3000). Keep it on the oldest branch per host;
-- the others lose it and an admin sets a new one.
UPDATE branches b
SET storefront_url = NULL
WHERE storefront_url IS NOT NULL
  AND EXISTS (
    SELECT 1 FROM branches o
    WHERE o.storefront_url IS NOT NULL
      AND lower(substring(o.storefront_url FROM '^https?://([^/:?#]+)'))
        = lower(substring(b.storefront_url FROM '^https?://([^/:?#]+)'))
      AND (o.created_at, o.id) < (b.created_at, b.id)
  );

ALTER TABLE branches
    ADD COLUMN storefront_host TEXT
        GENERATED ALWAYS AS (lower(substring(storefront_url FROM '^https?://([^/:?#]+)'))) STORED;

-- One branch per address; also the index GetBranchByStorefrontHost uses.
CREATE UNIQUE INDEX branches_storefront_host_key ON branches (storefront_host);

-- +goose Down
DROP INDEX IF EXISTS branches_storefront_host_key;
ALTER TABLE branches DROP COLUMN IF EXISTS storefront_host;
