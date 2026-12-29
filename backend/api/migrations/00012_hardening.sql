-- +goose Up
-- Phase 9: two-factor authentication, and indexes for launch load.

CREATE TABLE identity.mfa_totp (
    user_id      uuid        PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    secret_enc   bytea       NOT NULL,  -- AES-GCM, key derived from OTP_SECRET
    confirmed_at timestamptz,           -- null until the first code is checked
    last_step    bigint,                -- last accepted time step: a code works once
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE identity.mfa_recovery_codes (
    user_id   uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    code_hash bytea       NOT NULL,
    used_at   timestamptz,
    PRIMARY KEY (user_id, code_hash)
);

-- A session family (one sign-in, across refreshes) that passed a second factor.
CREATE TABLE identity.session_mfa (
    family_id   uuid        PRIMARY KEY,
    user_id     uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    verified_at timestamptz NOT NULL
);
CREATE INDEX session_mfa_user_idx ON identity.session_mfa (user_id);

-- Text ids from the API (path values, JSON) used to be compared as
-- "id::text = $1", which can't use the primary key: every booking, chat and
-- payment lookup was a sequential scan at launch volume. Queries
-- now compare "id = platform.as_uuid($1)", which is index-friendly and, like
-- the old form, simply matches nothing for a malformed id instead of erroring.
-- +goose StatementBegin
CREATE FUNCTION platform.as_uuid(t text) RETURNS uuid
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN CASE WHEN t ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN t::uuid END;
-- +goose StatementEnd

-- Foreign keys whose referencing side had no index. Without one, deleting a
-- user or a booking scans the whole child table once per deleted row (removing
-- 20k load-test users with 500k chat messages ran for over ten minutes), and
-- the data export's "messages you sent" query was a full scan.
-- At launch these tables are small, so a plain CREATE INDEX is quick.
CREATE INDEX messages_sender_idx         ON messaging.messages (sender_id);
CREATE INDEX reads_user_idx              ON messaging.reads (user_id);
CREATE INDEX reviews_author_idx          ON review.reviews (author_id);
CREATE INDEX feedback_user_idx           ON assistant.feedback (user_id);
CREATE INDEX otp_challenges_user_idx     ON identity.otp_challenges (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX journal_booking_idx         ON payment.journal (booking_id) WHERE booking_id IS NOT NULL;
CREATE INDEX refunds_booking_idx         ON payment.refunds (booking_id);
CREATE INDEX refunds_payment_idx         ON payment.refunds (payment_id);
CREATE INDEX payments_order_idx          ON payment.payments (order_id);
CREATE INDEX cart_items_buddy_idx        ON booking.cart_items (buddy_id) WHERE buddy_id IS NOT NULL;
CREATE INDEX incidents_booking_idx       ON safety.incidents (booking_id) WHERE booking_id IS NOT NULL;
CREATE INDEX incidents_acknowledged_idx  ON safety.incidents (acknowledged_by) WHERE acknowledged_by IS NOT NULL;
CREATE INDEX alerts_contact_user_idx     ON safety.alerts (contact_user_id) WHERE contact_user_id IS NOT NULL;
CREATE INDEX emergency_calls_incident_idx ON safety.emergency_calls (incident_id) WHERE incident_id IS NOT NULL;
CREATE INDEX cases_decided_by_idx        ON verification.cases (decided_by) WHERE decided_by IS NOT NULL;
CREATE INDEX badges_case_idx             ON verification.badges (case_id) WHERE case_id IS NOT NULL;
CREATE INDEX digilocker_user_idx         ON verification.digilocker_sessions (user_id);
CREATE INDEX digilocker_case_idx         ON verification.digilocker_sessions (case_id);
CREATE INDEX id_fingerprints_user_idx    ON verification.id_fingerprints (user_id);
CREATE INDEX id_fingerprints_case_idx    ON verification.id_fingerprints (case_id);

-- +goose Down
DROP INDEX IF EXISTS verification.id_fingerprints_case_idx;
DROP INDEX IF EXISTS verification.id_fingerprints_user_idx;
DROP INDEX IF EXISTS verification.digilocker_case_idx;
DROP INDEX IF EXISTS verification.digilocker_user_idx;
DROP INDEX IF EXISTS verification.badges_case_idx;
DROP INDEX IF EXISTS verification.cases_decided_by_idx;
DROP INDEX IF EXISTS safety.emergency_calls_incident_idx;
DROP INDEX IF EXISTS safety.alerts_contact_user_idx;
DROP INDEX IF EXISTS safety.incidents_acknowledged_idx;
DROP INDEX IF EXISTS safety.incidents_booking_idx;
DROP INDEX IF EXISTS booking.cart_items_buddy_idx;
DROP INDEX IF EXISTS payment.payments_order_idx;
DROP INDEX IF EXISTS payment.refunds_payment_idx;
DROP INDEX IF EXISTS payment.refunds_booking_idx;
DROP INDEX IF EXISTS payment.journal_booking_idx;
DROP INDEX IF EXISTS identity.otp_challenges_user_idx;
DROP INDEX IF EXISTS assistant.feedback_user_idx;
DROP INDEX IF EXISTS review.reviews_author_idx;
DROP INDEX IF EXISTS messaging.reads_user_idx;
DROP INDEX IF EXISTS messaging.messages_sender_idx;
DROP FUNCTION IF EXISTS platform.as_uuid(text);
DROP TABLE IF EXISTS identity.session_mfa;
DROP TABLE IF EXISTS identity.mfa_recovery_codes;
DROP TABLE IF EXISTS identity.mfa_totp;
