-- +goose Up
-- One-hour delivery and collection slots (MV-12). Slots are worked out from
-- the opening hours, not stored; an order keeps the slot it booked.

-- The old "last orders" lead time now closes each slot that many minutes
-- before it starts. The 0-480 check stays with the column.
ALTER TABLE branch_info RENAME COLUMN last_order_minutes TO slot_cutoff_minutes;

-- How many orders one slot takes, delivery and collection together. 50 is
-- the platform limit.
ALTER TABLE branch_info
    ADD COLUMN slot_max_orders INTEGER NOT NULL DEFAULT 10
        CHECK (slot_max_orders BETWEEN 1 AND 50);

-- Branch-local times on fulfilment_date. NULL = an order from before slots.
ALTER TABLE orders
    ADD COLUMN slot_start TIME,
    ADD COLUMN slot_end TIME,
    ADD CONSTRAINT orders_slot_check CHECK (
        (slot_start IS NULL AND slot_end IS NULL)
        OR (slot_start IS NOT NULL AND slot_end IS NOT NULL AND slot_end > slot_start)
    );

-- Scheduled orders (placed while the shop is closed, or for a later day)
-- must be accepted before their slot starts, not within minutes of payment:
-- this is the slot's start. NULL = a "now" order, and every older order.
ALTER TABLE orders ADD COLUMN scheduled_for TIMESTAMPTZ;

-- Counting the orders in each slot at checkout and on the shop page.
CREATE INDEX orders_branch_slot_idx ON orders (branch_id, fulfilment_date, slot_start)
    WHERE slot_start IS NOT NULL;

-- +goose Down

DROP INDEX IF EXISTS orders_branch_slot_idx;
ALTER TABLE orders
    DROP COLUMN IF EXISTS scheduled_for,
    DROP CONSTRAINT IF EXISTS orders_slot_check,
    DROP COLUMN IF EXISTS slot_end,
    DROP COLUMN IF EXISTS slot_start;
ALTER TABLE branch_info DROP COLUMN IF EXISTS slot_max_orders;
ALTER TABLE branch_info RENAME COLUMN slot_cutoff_minutes TO last_order_minutes;
