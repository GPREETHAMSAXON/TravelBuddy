-- Phase 3: identity verification (KYC) for buddies, passport checks for
-- travellers, badges, and the reviewer workflow.
--
-- Privacy rules built into this schema:
--   * No full government ID number is ever stored. Only the last 4
--     characters and a keyed HMAC fingerprint (to stop one ID being used by
--     several accounts) are kept.
--   * Aadhaar is verified only through DigiLocker: no Aadhaar number and no
--     Aadhaar images are stored.
--   * Document images live in a separate private bucket and are purged after
--     the decision (files_purged_at).

-- +goose Up

ALTER TABLE platform.uploads DROP CONSTRAINT uploads_purpose_check;
ALTER TABLE platform.uploads ADD CONSTRAINT uploads_purpose_check
    CHECK (purpose IN ('avatar', 'kyc_document', 'kyc_selfie', 'passport_page'));

CREATE TABLE verification.cases (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id          uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    kind             text        NOT NULL CHECK (kind IN ('buddy_identity', 'traveller_passport')),
    id_type          text        NOT NULL CHECK (id_type IN ('aadhaar', 'passport', 'voter_id', 'driving_licence')),
    id_last4         text        CHECK (id_last4 ~ '^[A-Z0-9]{1,4}$'),
    status           text        NOT NULL CHECK (status IN (
                                     'awaiting_user',          -- DigiLocker started, not finished
                                     'processing',             -- provider checks running
                                     'manual_review',          -- waiting for a reviewer
                                     'approved',
                                     'rejected',
                                     'resubmission_required')),
    risk_flags       text[]      NOT NULL DEFAULT '{}',
    provider         text        NOT NULL,
    provider_ref     text        NOT NULL DEFAULT '',
    doc_verdict      text        CHECK (doc_verdict IN ('pass', 'fail', 'unsure')),
    doc_name         text        NOT NULL DEFAULT '',
    doc_dob          date,
    doc_expiry       date,
    doc_country      text        NOT NULL DEFAULT '',     -- ISO 3166-1 alpha-3 from the document
    face_score       numeric(4, 3) CHECK (face_score BETWEEN 0 AND 1),
    liveness_passed  boolean,
    decision_reason  text        NOT NULL DEFAULT '',     -- shown to the user
    decided_by       uuid        REFERENCES identity.users (id),
    decided_at       timestamptz,
    files_purged_at  timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER cases_updated_at BEFORE UPDATE ON verification.cases
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();
-- At most one open case per user and kind.
CREATE UNIQUE INDEX cases_one_open_idx ON verification.cases (user_id, kind)
    WHERE status IN ('awaiting_user', 'processing', 'manual_review');
CREATE INDEX cases_queue_idx ON verification.cases (status, created_at);
CREATE INDEX cases_user_idx  ON verification.cases (user_id, created_at DESC);

-- Document images attached to a case (private KYC bucket).
CREATE TABLE verification.case_files (
    case_id      uuid   NOT NULL REFERENCES verification.cases (id) ON DELETE CASCADE,
    role         text   NOT NULL CHECK (role IN ('front', 'back', 'selfie', 'passport_page')),
    object_key   text   NOT NULL,
    content_type text   NOT NULL,
    size_bytes   bigint NOT NULL,
    PRIMARY KEY (case_id, role)
);

-- Everything that happened to a case, in order. Append-only.
CREATE TABLE verification.case_events (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    case_id       uuid        NOT NULL REFERENCES verification.cases (id) ON DELETE CASCADE,
    occurred_at   timestamptz NOT NULL DEFAULT now(),
    actor         text        NOT NULL CHECK (actor IN ('user', 'system', 'provider', 'reviewer')),
    actor_user_id uuid,
    event         text        NOT NULL,
    detail        jsonb       NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX case_events_case_idx ON verification.case_events (case_id, occurred_at);
CREATE TRIGGER case_events_append_only
    BEFORE UPDATE ON verification.case_events
    FOR EACH ROW EXECUTE FUNCTION platform.forbid_audit_change();

-- Keyed fingerprints of ID numbers: HMAC-SHA256(secret, type || number).
-- The same document on two accounts is flagged for review.
CREATE TABLE verification.id_fingerprints (
    id_type     text        NOT NULL,
    fingerprint bytea       NOT NULL,
    user_id     uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    case_id     uuid        NOT NULL REFERENCES verification.cases (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id_type, fingerprint, user_id)
);
CREATE INDEX id_fingerprints_lookup_idx ON verification.id_fingerprints (id_type, fingerprint);

-- Badges shown on profiles. "verified_buddy" is required before a buddy can
-- appear in search or accept bookings (Phases 4 and 5).
CREATE TABLE verification.badges (
    user_id    uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    badge      text        NOT NULL CHECK (badge IN ('verified_buddy', 'verified_explorer')),
    case_id    uuid        REFERENCES verification.cases (id) ON DELETE SET NULL,
    granted_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,                    -- e.g. passport expiry
    revoked_at timestamptz,
    PRIMARY KEY (user_id, badge)
);

-- DigiLocker hand-off: the random state ties the browser redirect back to
-- the user and case.
CREATE TABLE verification.digilocker_sessions (
    state       text        PRIMARY KEY CHECK (char_length(state) >= 32),
    case_id     uuid        NOT NULL REFERENCES verification.cases (id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    consumed_at timestamptz
);

-- +goose Down
DROP TABLE IF EXISTS verification.digilocker_sessions;
DROP TABLE IF EXISTS verification.badges;
DROP TABLE IF EXISTS verification.id_fingerprints;
DROP TABLE IF EXISTS verification.case_events;
DROP TABLE IF EXISTS verification.case_files;
DROP TABLE IF EXISTS verification.cases;
DELETE FROM platform.uploads WHERE purpose <> 'avatar';
ALTER TABLE platform.uploads DROP CONSTRAINT uploads_purpose_check;
ALTER TABLE platform.uploads ADD CONSTRAINT uploads_purpose_check CHECK (purpose IN ('avatar'));
