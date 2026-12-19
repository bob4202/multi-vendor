-- +goose Up
-- Every vendor has its own private catalogue. Before this, products were
-- shared by PLU across all vendors, so one vendor's sync could rename
-- another vendor's product. A product row that several vendors use is
-- split: the first vendor keeps the row, every other vendor gets its own
-- copy, and their rows (branch products, content, orders) move to the copy.

ALTER TABLE products ADD COLUMN vendor_id UUID REFERENCES vendors (id) ON DELETE RESTRICT;
ALTER TABLE products DROP CONSTRAINT products_plu_key;

-- Every (product, vendor) pair in use anywhere.
CREATE TEMP TABLE product_vendors ON COMMIT DROP AS
SELECT DISTINCT product_id, vendor_id FROM (
    SELECT bp.product_id, b.vendor_id
    FROM branch_products bp JOIN branches b ON b.id = bp.branch_id
    UNION ALL
    SELECT bpc.product_id, b.vendor_id
    FROM branch_product_content bpc JOIN branches b ON b.id = bpc.branch_id
    UNION ALL
    SELECT oi.product_id, b.vendor_id
    FROM order_items oi JOIN orders o ON o.id = oi.order_id JOIN branches b ON b.id = o.branch_id
    UNION ALL
    SELECT os.product_id, b.vendor_id
    FROM order_substitutions os JOIN orders o ON o.id = os.order_id JOIN branches b ON b.id = o.branch_id
) used;

-- The first vendor (by id, so the result is repeatable) keeps the row.
UPDATE products SET vendor_id = owner.vendor_id
FROM (
    SELECT DISTINCT ON (product_id) product_id, vendor_id
    FROM product_vendors ORDER BY product_id, vendor_id
) owner
WHERE owner.product_id = products.id;

-- Every other vendor gets a copy.
CREATE TEMP TABLE product_copies ON COMMIT DROP AS
SELECT pv.product_id AS old_id, pv.vendor_id, gen_random_uuid() AS new_id
FROM product_vendors pv JOIN products p ON p.id = pv.product_id
WHERE pv.vendor_id <> p.vendor_id;

INSERT INTO products (id, vendor_id, plu, name, sku, barcode, category_id, created_at, updated_at)
SELECT c.new_id, c.vendor_id, p.plu, p.name, p.sku, p.barcode, p.category_id, p.created_at, p.updated_at
FROM product_copies c JOIN products p ON p.id = c.old_id;

INSERT INTO product_content (product_id, description, image_urls, created_at, updated_at)
SELECT c.new_id, pc.description, pc.image_urls, pc.created_at, pc.updated_at
FROM product_copies c JOIN product_content pc ON pc.product_id = c.old_id;

-- Point each vendor's rows at its own copy.
UPDATE branch_products SET product_id = c.new_id
FROM branches b, product_copies c
WHERE b.id = branch_products.branch_id
  AND c.old_id = branch_products.product_id AND c.vendor_id = b.vendor_id;

UPDATE branch_product_content SET product_id = c.new_id
FROM branches b, product_copies c
WHERE b.id = branch_product_content.branch_id
  AND c.old_id = branch_product_content.product_id AND c.vendor_id = b.vendor_id;

UPDATE order_items SET product_id = c.new_id
FROM orders o, branches b, product_copies c
WHERE o.id = order_items.order_id AND b.id = o.branch_id
  AND c.old_id = order_items.product_id AND c.vendor_id = b.vendor_id;

UPDATE order_substitutions SET product_id = c.new_id
FROM orders o, branches b, product_copies c
WHERE o.id = order_substitutions.order_id AND b.id = o.branch_id
  AND c.old_id = order_substitutions.product_id AND c.vendor_id = b.vendor_id;

-- Rows nobody uses have no vendor: nothing points at them, so remove them.
DELETE FROM products WHERE vendor_id IS NULL;

ALTER TABLE products
    ALTER COLUMN vendor_id SET NOT NULL,
    ADD CONSTRAINT products_vendor_plu_key UNIQUE (vendor_id, plu);
-- Find a product by barcode inside one vendor's catalogue. Not unique: stock
-- systems can give two products the same barcode.
CREATE INDEX products_vendor_barcode_idx ON products (vendor_id, barcode) WHERE barcode IS NOT NULL;

-- +goose Down
-- Back to one shared row per PLU: the oldest row for each PLU is kept and
-- every row pointing at another copy moves to it. Products without a PLU
-- stay as separate rows (the old shape allowed that too).
CREATE TEMP TABLE product_keepers ON COMMIT DROP AS
SELECT id, first_value(id) OVER (PARTITION BY plu ORDER BY created_at, id) AS keeper
FROM products WHERE plu IS NOT NULL;
DELETE FROM product_keepers WHERE id = keeper;

UPDATE branch_products SET product_id = k.keeper
FROM product_keepers k WHERE k.id = branch_products.product_id;
UPDATE branch_product_content SET product_id = k.keeper
FROM product_keepers k WHERE k.id = branch_product_content.product_id;
UPDATE order_items SET product_id = k.keeper
FROM product_keepers k WHERE k.id = order_items.product_id;
UPDATE order_substitutions SET product_id = k.keeper
FROM product_keepers k WHERE k.id = order_substitutions.product_id;
DELETE FROM products USING product_keepers k WHERE products.id = k.id;

DROP INDEX products_vendor_barcode_idx;
ALTER TABLE products
    DROP CONSTRAINT products_vendor_plu_key,
    DROP COLUMN vendor_id,
    ADD CONSTRAINT products_plu_key UNIQUE (plu);
