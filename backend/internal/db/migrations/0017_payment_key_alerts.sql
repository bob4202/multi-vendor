-- +goose Up
-- Payment key alerts (MV-92): email the owners and platform admins when a
-- payment key is connected, changed or removed in the vendor portal.
ALTER TABLE payment_alerts DROP CONSTRAINT payment_alerts_kind_check;
ALTER TABLE payment_alerts ADD CONSTRAINT payment_alerts_kind_check CHECK (kind IN (
    'capture_failed', 'job_failed', 'account_invalid',
    'key_connected', 'key_changed', 'key_removed'
));

-- +goose Down
-- The old rule doesn't allow key alerts, so remove them first.
DELETE FROM payment_alerts WHERE kind IN ('key_connected', 'key_changed', 'key_removed');
ALTER TABLE payment_alerts DROP CONSTRAINT payment_alerts_kind_check;
ALTER TABLE payment_alerts ADD CONSTRAINT payment_alerts_kind_check CHECK (kind IN (
    'capture_failed', 'job_failed', 'account_invalid'
));
