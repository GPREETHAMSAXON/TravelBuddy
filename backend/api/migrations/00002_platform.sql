-- Cross-cutting tables: transactional outbox, audit log, feature flags.

-- +goose Up

-- Outbox: a module writes its domain change and an outbox row in the same
-- transaction; a River worker publishes the row (push, WebSocket, email)
-- afterwards. Nothing is announced that was not committed, and nothing
-- committed is lost.
CREATE TABLE platform.outbox (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    topic          text        NOT NULL,            -- e.g. 'booking.requested'
    aggregate_type text        NOT NULL,            -- e.g. 'booking'
    aggregate_id   uuid        NOT NULL,
    payload        jsonb       NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    available_at   timestamptz NOT NULL DEFAULT now(),
    attempts       integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    published_at   timestamptz,
    last_error     text
);
CREATE INDEX outbox_pending_idx ON platform.outbox (available_at)
    WHERE published_at IS NULL;
CREATE INDEX outbox_aggregate_idx ON platform.outbox (aggregate_type, aggregate_id);

-- Audit log: every admin action, KYC decision and security event. Append-only.
CREATE TABLE platform.audit_log (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    occurred_at   timestamptz NOT NULL DEFAULT now(),
    actor_user_id uuid,                              -- NULL for system actions
    actor_role    text        NOT NULL,              -- 'admin' | 'system' | 'user'
    action        text        NOT NULL,              -- e.g. 'kyc.approved'
    target_type   text        NOT NULL,
    target_id     text        NOT NULL,
    request_id    text,
    ip            inet,
    metadata      jsonb       NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX audit_log_target_idx ON platform.audit_log (target_type, target_id, occurred_at DESC);
CREATE INDEX audit_log_actor_idx  ON platform.audit_log (actor_user_id, occurred_at DESC);

-- +goose StatementBegin
CREATE FUNCTION platform.forbid_audit_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'platform.audit_log is append-only';
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER audit_log_append_only
    BEFORE UPDATE OR DELETE ON platform.audit_log
    FOR EACH ROW EXECUTE FUNCTION platform.forbid_audit_change();

-- Feature flags: the app moves from mock data to real data screen by screen.
CREATE TABLE platform.feature_flags (
    key             text        PRIMARY KEY CHECK (key ~ '^[a-z0-9_.-]+$'),
    enabled         boolean     NOT NULL DEFAULT false,
    rollout_percent integer     NOT NULL DEFAULT 100 CHECK (rollout_percent BETWEEN 0 AND 100),
    description     text        NOT NULL DEFAULT '',
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER feature_flags_updated_at
    BEFORE UPDATE ON platform.feature_flags
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- +goose Down
DROP TABLE IF EXISTS platform.feature_flags;
DROP TRIGGER IF EXISTS audit_log_append_only ON platform.audit_log;
DROP FUNCTION IF EXISTS platform.forbid_audit_change();
DROP TABLE IF EXISTS platform.audit_log;
DROP TABLE IF EXISTS platform.outbox;
