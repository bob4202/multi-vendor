-- name: UpsertBranchProduct :exec
-- A connector's product for one branch. sold_by is left alone: it isn't
-- mapped from any connector yet (weighed items W1). online_price is ours:
-- the sync never touches it. A product the branch already sells by hand
-- (a live 'manual' row) is left alone: the hand-typed row wins, so the
-- branch never lists one product twice.
INSERT INTO branch_products (
    branch_id, product_id, source, external_id,
    shop_price, cost_price, available, deleted,
    source_last_modified, raw, synced_at, updated_at
)
SELECT @branch_id, @product_id, @source, @external_id,
    @shop_price, @cost_price, @available, @deleted,
    @source_last_modified, @raw, now(), now()
WHERE NOT EXISTS (
    SELECT 1 FROM branch_products
    WHERE product_id = @product_id AND branch_id = @branch_id
      AND source = 'manual' AND deleted = false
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

-- name: CreateManualBranchProduct :one
-- Links a hand-typed product to a branch. Returns no row when the branch
-- already sells this product (the caller answers 409). Safe from races
-- only inside the LockVendor transaction. Uses branch_products_product_idx.
INSERT INTO branch_products (
    branch_id, product_id, source, shop_price, online_price, cost_price, sold_by, available
)
SELECT @branch_id, @product_id, 'manual', sqlc.narg(shop_price), sqlc.narg(online_price),
    sqlc.narg(cost_price), @sold_by, @available
WHERE NOT EXISTS (
    SELECT 1 FROM branch_products
    WHERE product_id = @product_id AND branch_id = @branch_id AND deleted = false
)
RETURNING id;
