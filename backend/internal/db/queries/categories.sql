-- name: UpsertCategory :one
-- Names the category a source's department maps to.
INSERT INTO categories (source_ref, name, sort_order)
VALUES ($1, $2, $3)
ON CONFLICT (source_ref) DO UPDATE SET
    name = EXCLUDED.name,
    sort_order = EXCLUDED.sort_order,
    updated_at = now()
RETURNING *;

-- name: EnsureCategories :exec
-- One call per sync page: makes sure every source department has a
-- category. A new one is named after its ref until an admin renames it.
INSERT INTO categories (source_ref, name)
SELECT DISTINCT ref, ref FROM unnest(@refs::text[]) AS ref
ON CONFLICT (source_ref) DO NOTHING;

-- name: ListCategories :many
SELECT * FROM categories ORDER BY sort_order, name;

-- name: ListBranchCategories :many
-- Categories actually in use by one branch's products - not every category
-- that exists, just the ones this branch currently sells (unless
-- include_unavailable is set, e.g. for admin visibility).
SELECT DISTINCT categories.id, categories.name, categories.sort_order
FROM branch_products
JOIN products ON products.id = branch_products.product_id
JOIN categories ON categories.id = products.category_id
WHERE branch_products.branch_id = sqlc.arg(branch_id)
  AND (sqlc.arg(include_unavailable)::boolean
       OR (branch_products.deleted = false AND branch_products.available))
ORDER BY categories.sort_order, categories.name;
