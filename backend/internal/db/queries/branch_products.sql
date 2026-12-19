-- name: UpsertBranchProduct :exec
-- A connector's product for one branch. sold_by is left alone: it isn't
-- mapped from any connector yet (weighed items W1). online_price is ours:
-- the sync never touches it.
INSERT INTO branch_products (
    branch_id, product_id, source, external_id,
    shop_price, cost_price, available, deleted,
    source_last_modified, raw, synced_at, updated_at
) VALUES (
    @branch_id, @product_id, @source, @external_id,
    @shop_price, @cost_price, @available, @deleted,
    @source_last_modified, @raw, now(), now()
)
ON CONFLICT (branch_id, source, external_id) DO UPDATE SET
    product_id = EXCLUDED.product_id,
    shop_price = EXCLUDED.shop_price,
    cost_price = EXCLUDED.cost_price,
    available = EXCLUDED.available,
    deleted = EXCLUDED.deleted,
    source_last_modified = EXCLUDED.source_last_modified,
    raw = EXCLUDED.raw,
    synced_at = now(),
    updated_at = now();
