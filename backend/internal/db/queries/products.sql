-- name: UpsertProductByPLU :one
-- Finds-or-creates the vendor's product for a PLU (products_vendor_plu_key),
-- refreshing its descriptive fields from whichever of the vendor's branches
-- synced most recently. Other vendors' catalogues are never touched.
-- category_ref is the source's category id; it is linked to our category
-- via categories_source_ref_idx (EnsureCategories creates it first).
INSERT INTO products (vendor_id, plu, name, sku, barcode, category_id)
    VALUES (@vendor_id, @plu, @name, @sku, @barcode,
        (SELECT id FROM categories WHERE source_ref = sqlc.narg(category_ref)::text))
ON CONFLICT (vendor_id, plu)
    DO UPDATE SET
        name = EXCLUDED.name,
        sku = EXCLUDED.sku,
        barcode = EXCLUDED.barcode,
        category_id = EXCLUDED.category_id,
        updated_at = now()
    RETURNING
        id;

-- name: CreateProductWithoutPLU :one
-- Used when the source record has no PLU, so it can't be matched to an
-- existing product; each such record gets its own catalog row.
INSERT INTO products (vendor_id, plu, name, sku, barcode, category_id)
    VALUES (@vendor_id, NULL, @name, @sku, @barcode,
        (SELECT id FROM categories WHERE source_ref = sqlc.narg(category_ref)::text))
RETURNING
    id;

-- name: UpdateProductDescriptive :one
-- Refreshes descriptive fields on a product row already linked via
-- branch_products, for records that still have no PLU to match on.
UPDATE
    products
SET
    name = @name,
    sku = @sku,
    barcode = @barcode,
    category_id = (SELECT id FROM categories WHERE source_ref = sqlc.narg(category_ref)::text),
    updated_at = now()
WHERE
    products.id = @id
RETURNING
    products.id;

-- name: GetProductIDByBranchExternalID :one
SELECT
    product_id
FROM
    branch_products
WHERE
    branch_id = $1
    AND source = $2
    AND external_id = $3;

-- name: ListBranchProducts :many
-- price is what customers pay: the online price, or the shop price when
-- there is none.
-- Storefront/admin product listing for one branch: filters by category
-- (category_id) and/or a name search, merges editorial
-- content (branch override wins over the shared product content), and
-- resolves the category's display name. include_unavailable=false (the
-- storefront path) restricts to sellable, non-deleted rows.
SELECT
    products.id,
    products.plu,
    products.name,
    products.barcode,
    products.category_id,
    categories.name AS category_name,
    COALESCE(branch_products.online_price, branch_products.shop_price) AS price,
    branch_products.shop_price,
    branch_products.online_price,
    branch_products.available,
    branch_products.sold_by,
    branch_products.deleted,
    COALESCE(branch_product_content.description_override, product_content.description) AS description,
    COALESCE(branch_product_content.image_urls_override, product_content.image_urls) AS image_urls,
    COALESCE(branch_product_content.is_upsell, FALSE) AS is_upsell
FROM
    branch_products
    JOIN products ON products.id = branch_products.product_id
    LEFT JOIN categories ON categories.id = products.category_id
    LEFT JOIN product_content ON product_content.product_id = products.id
    LEFT JOIN branch_product_content ON branch_product_content.branch_id = branch_products.branch_id
        AND branch_product_content.product_id = products.id
WHERE
    branch_products.branch_id = sqlc.arg (branch_id)
    AND (sqlc.narg (category)::uuid IS NULL
        OR products.category_id = sqlc.narg (category))
    AND (sqlc.narg (search)::text IS NULL
        OR products.name ILIKE '%' || sqlc.narg (search)::text || '%')
    AND (sqlc.arg (include_unavailable)::boolean
        OR (branch_products.deleted = FALSE
            AND branch_products.available))
    AND (NOT sqlc.arg (featured_only)::boolean
        OR COALESCE(branch_product_content.is_upsell, FALSE))
ORDER BY
    CASE WHEN sqlc.arg (sort)::text = 'price_asc' THEN
        COALESCE(branch_products.online_price, branch_products.shop_price)
    END ASC NULLS LAST,
    CASE WHEN sqlc.arg (sort)::text = 'price_desc' THEN
        COALESCE(branch_products.online_price, branch_products.shop_price)
    END DESC NULLS LAST,
    products.name,
    products.id
LIMIT sqlc.arg (page_limit)
OFFSET sqlc.arg (page_offset);

-- name: CountBranchProducts :one
SELECT
    count(*)
FROM
    branch_products
    JOIN products ON products.id = branch_products.product_id
    LEFT JOIN branch_product_content ON branch_product_content.branch_id = branch_products.branch_id
        AND branch_product_content.product_id = products.id
WHERE
    branch_products.branch_id = sqlc.arg (branch_id)
    AND (sqlc.narg (category)::uuid IS NULL
        OR products.category_id = sqlc.narg (category))
    AND (sqlc.narg (search)::text IS NULL
        OR products.name ILIKE '%' || sqlc.narg (search)::text || '%')
    AND (sqlc.arg (include_unavailable)::boolean
        OR (branch_products.deleted = FALSE
            AND branch_products.available))
    AND (NOT sqlc.arg (featured_only)::boolean
        OR COALESCE(branch_product_content.is_upsell, FALSE));

-- name: GetBranchProduct :one
-- Single-product detail, same shape/joins as ListBranchProducts.
SELECT
    products.id,
    products.plu,
    products.name,
    products.barcode,
    products.category_id,
    categories.name AS category_name,
    COALESCE(branch_products.online_price, branch_products.shop_price) AS price,
    branch_products.available,
    branch_products.sold_by,
    branch_products.deleted,
    COALESCE(branch_product_content.description_override, product_content.description) AS description,
    COALESCE(branch_product_content.image_urls_override, product_content.image_urls) AS image_urls,
    COALESCE(branch_product_content.is_upsell, FALSE) AS is_upsell
FROM
    branch_products
    JOIN products ON products.id = branch_products.product_id
    LEFT JOIN categories ON categories.id = products.category_id
    LEFT JOIN product_content ON product_content.product_id = products.id
    LEFT JOIN branch_product_content ON branch_product_content.branch_id = branch_products.branch_id
        AND branch_product_content.product_id = products.id
WHERE
    branch_products.branch_id = $1
    AND products.id = $2
-- A branch can hold an old deleted row next to a live one: show the live one.
ORDER BY
    branch_products.deleted
LIMIT 1;

-- name: ListBranchProductsByID :many
-- Storefront/admin product listing for one branch: filters by ID
SELECT
    products.id,
    products.plu,
    products.name,
    products.barcode,
    products.category_id,
    categories.name AS category_name,
    COALESCE(branch_products.online_price, branch_products.shop_price) AS price,
    branch_products.available,
    branch_products.sold_by,
    branch_products.deleted,
    COALESCE(branch_product_content.description_override, product_content.description) AS description,
    COALESCE(branch_product_content.image_urls_override, product_content.image_urls) AS image_urls,
    COALESCE(branch_product_content.is_upsell, FALSE) AS is_upsell
FROM
    branch_products
    JOIN products ON products.id = branch_products.product_id
    LEFT JOIN categories ON categories.id = products.category_id
    LEFT JOIN product_content ON product_content.product_id = products.id
    LEFT JOIN branch_product_content ON branch_product_content.branch_id = branch_products.branch_id
        AND branch_product_content.product_id = products.id
WHERE
    branch_products.branch_id = @branch_id
    AND products.id = ANY (@ids::uuid[])
    AND branch_products.deleted = FALSE
    AND branch_products.available;


-- name: FindVendorProduct :one
-- Finds a product in one vendor's own catalogue by PLU or barcode. A PLU
-- match wins, because PLU is unique per vendor and barcode isn't.
-- Uses products_vendor_plu_key and products_vendor_barcode_idx.
SELECT id FROM products
WHERE vendor_id = @vendor_id
  AND (plu = sqlc.narg(plu)::text OR barcode = sqlc.narg(barcode)::text)
ORDER BY plu = sqlc.narg(plu)::text DESC NULLS LAST, created_at
LIMIT 1;

-- name: CreateManualProduct :one
-- A product typed in by hand. category_id is our own id; an unknown one
-- fails the foreign key (23503).
INSERT INTO products (vendor_id, plu, name, sku, barcode, category_id)
VALUES (@vendor_id, sqlc.narg(plu), @name, sqlc.narg(sku), sqlc.narg(barcode), sqlc.narg(category_id))
RETURNING id;
