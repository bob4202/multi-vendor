-- +goose Up
-- Products use our own fields. Each connector maps its record into them;
-- whatever else the system sends stays in branch_products.raw. Dropped
-- columns below are all still in raw, so nothing synced is lost.

-- Categories get our own id. source_ref is the stock system's department
-- id, kept only so the sync can find the category.
ALTER TABLE categories DROP CONSTRAINT categories_pkey;
ALTER TABLE categories RENAME COLUMN department_uuid TO source_ref;
ALTER TABLE categories ALTER COLUMN source_ref DROP NOT NULL;
ALTER TABLE categories ADD COLUMN id UUID NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY;
CREATE UNIQUE INDEX categories_source_ref_idx ON categories (source_ref);

-- Departments that products use but nobody named yet: the name is the ref
-- until an admin renames it (the API showed the ref as the name before).
INSERT INTO categories (source_ref, name)
SELECT DISTINCT secondary_department_uuid, secondary_department_uuid
FROM products
WHERE secondary_department_uuid IS NOT NULL
ON CONFLICT (source_ref) DO NOTHING;

ALTER TABLE products ADD COLUMN category_id UUID REFERENCES categories (id) ON DELETE SET NULL;
UPDATE products SET category_id = categories.id
FROM categories WHERE categories.source_ref = products.secondary_department_uuid;
CREATE INDEX products_category_idx ON products (category_id);

ALTER TABLE products RENAME COLUMN product_code TO sku;
ALTER TABLE products
    DROP COLUMN department_uuid,
    DROP COLUMN secondary_department_uuid,
    DROP COLUMN product_type_uuid,
    DROP COLUMN vat_rate_uuid,
    DROP COLUMN pricebase_uuid,
    DROP COLUMN open_priced;

-- source: the connector name (branches.inventory_provider) or 'manual'.
ALTER TABLE branch_products ADD COLUMN source TEXT;
UPDATE branch_products SET source = branches.inventory_provider
FROM branches WHERE branches.id = branch_products.branch_id;
ALTER TABLE branch_products
    ALTER COLUMN source SET NOT NULL,
    ADD CONSTRAINT branch_products_source_check CHECK (source ~ '^[a-z0-9_-]+$'),
    ALTER COLUMN external_id DROP NOT NULL,
    ALTER COLUMN raw DROP NOT NULL,
    ADD CONSTRAINT branch_products_external_id_check CHECK (source = 'manual' OR external_id IS NOT NULL),
    DROP CONSTRAINT branch_products_branch_id_external_id_key,
    ADD CONSTRAINT branch_products_source_external_id_key UNIQUE (branch_id, source, external_id);

ALTER TABLE branch_products RENAME COLUMN price1 TO price;
ALTER TABLE branch_products RENAME COLUMN can_be_sold TO available;
UPDATE branch_products SET available = false WHERE available IS NULL;
ALTER TABLE branch_products
    ALTER COLUMN available SET NOT NULL,
    ALTER COLUMN available SET DEFAULT true,
    ADD COLUMN sold_by TEXT NOT NULL DEFAULT 'item'
        CONSTRAINT branch_products_sold_by_check CHECK (sold_by IN ('item', 'weight')),
    DROP COLUMN supplier_uuid,
    DROP COLUMN price2, DROP COLUMN price3, DROP COLUMN price4, DROP COLUMN price5,
    DROP COLUMN price6, DROP COLUMN price7, DROP COLUMN price8, DROP COLUMN price9,
    DROP COLUMN price10,
    DROP COLUMN minimum_stock,
    DROP COLUMN maximum_stock,
    DROP COLUMN can_be_sold_special_orders,
    DROP COLUMN can_be_supplied,
    DROP COLUMN can_be_produced,
    DROP COLUMN track_stock,
    DROP COLUMN track_availability;

-- +goose Down
-- Brings the old shape back. Manual products are removed (the old shape
-- can't hold them). The dropped stock-system fields come back empty: run a
-- full sync to fill them again from the stock system.
DELETE FROM branch_products WHERE source = 'manual';

ALTER TABLE branch_products
    DROP COLUMN sold_by,
    ALTER COLUMN available DROP DEFAULT,
    ALTER COLUMN available DROP NOT NULL;
ALTER TABLE branch_products RENAME COLUMN available TO can_be_sold;
ALTER TABLE branch_products RENAME COLUMN price TO price1;
ALTER TABLE branch_products
    ADD COLUMN supplier_uuid TEXT,
    ADD COLUMN price2 BIGINT, ADD COLUMN price3 BIGINT, ADD COLUMN price4 BIGINT,
    ADD COLUMN price5 BIGINT, ADD COLUMN price6 BIGINT, ADD COLUMN price7 BIGINT,
    ADD COLUMN price8 BIGINT, ADD COLUMN price9 BIGINT, ADD COLUMN price10 BIGINT,
    ADD COLUMN minimum_stock INTEGER,
    ADD COLUMN maximum_stock INTEGER,
    ADD COLUMN can_be_sold_special_orders BOOLEAN,
    ADD COLUMN can_be_supplied BOOLEAN,
    ADD COLUMN can_be_produced BOOLEAN,
    ADD COLUMN track_stock BOOLEAN,
    ADD COLUMN track_availability BOOLEAN,
    DROP CONSTRAINT branch_products_source_external_id_key,
    ADD CONSTRAINT branch_products_branch_id_external_id_key UNIQUE (branch_id, external_id),
    DROP CONSTRAINT branch_products_external_id_check,
    ALTER COLUMN external_id SET NOT NULL;
UPDATE branch_products SET raw = '{}' WHERE raw IS NULL;
ALTER TABLE branch_products ALTER COLUMN raw SET NOT NULL, DROP COLUMN source;

ALTER TABLE products
    ADD COLUMN department_uuid TEXT,
    ADD COLUMN secondary_department_uuid TEXT,
    ADD COLUMN product_type_uuid TEXT,
    ADD COLUMN vat_rate_uuid TEXT,
    ADD COLUMN pricebase_uuid TEXT,
    ADD COLUMN open_priced BOOLEAN;
ALTER TABLE products RENAME COLUMN sku TO product_code;
UPDATE products SET secondary_department_uuid = categories.source_ref
FROM categories WHERE categories.id = products.category_id;
DROP INDEX products_category_idx;
ALTER TABLE products DROP COLUMN category_id;

DELETE FROM categories WHERE source_ref IS NULL;
DROP INDEX categories_source_ref_idx;
ALTER TABLE categories DROP COLUMN id;
ALTER TABLE categories ALTER COLUMN source_ref SET NOT NULL;
ALTER TABLE categories RENAME COLUMN source_ref TO department_uuid;
ALTER TABLE categories ADD PRIMARY KEY (department_uuid);
