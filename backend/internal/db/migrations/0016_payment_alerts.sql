-- +goose Up
-- Payment problem alerts (MV-5): emails to every platform admin and the
-- vendor's owners when a capture or refund/void job gives up, or a shop's
-- payment account turns invalid. Same outbox pattern as notification_outbox:
-- a row is written in the same transaction as the change it announces and
-- the notification worker sends it, so an alert is never lost.

CREATE TABLE payment_alerts (
    id              BIGSERIAL PRIMARY KEY,
    kind            TEXT NOT NULL
        CONSTRAINT payment_alerts_kind_check CHECK (kind IN ('capture_failed', 'job_failed', 'account_invalid')),
    vendor_id       UUID NOT NULL REFERENCES vendors(id) ON DELETE CASCADE,
    branch_id       UUID REFERENCES branches(id) ON DELETE SET NULL,
    order_id        UUID REFERENCES orders(id) ON DELETE SET NULL,
    payment_id      UUID REFERENCES payments(id) ON DELETE SET NULL,
    account_id      UUID REFERENCES vendor_payment_accounts(id) ON DELETE SET NULL,
    -- A job gives up once; UNIQUE makes a second insert for it a no-op.
    payment_job_id  UUID UNIQUE REFERENCES payment_jobs(id) ON DELETE SET NULL,
    detail          JSONB NOT NULL DEFAULT '{}', -- message, amount, job_kind
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error      TEXT,
    sent_at         TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX payment_alerts_due_idx ON payment_alerts (next_attempt_at)
    WHERE sent_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS payment_alerts;
