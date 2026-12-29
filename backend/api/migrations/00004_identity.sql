-- Phase 1: identity. Accounts, sign-in methods, OTP challenges, sessions,
-- devices and consent records.

-- +goose Up

CREATE TABLE identity.users (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    status            text        NOT NULL DEFAULT 'active'
                                  CHECK (status IN ('active', 'suspended', 'deleted')),
    display_name      text        NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 100),
    email             citext      UNIQUE,
    email_verified_at timestamptz,
    phone_e164        text        UNIQUE CHECK (phone_e164 ~ '^\+[1-9][0-9]{6,14}$'),
    phone_verified_at timestamptz,
    password_hash     text,                     -- argon2id PHC string; NULL for Google/phone-only accounts
    roles             text[]      NOT NULL DEFAULT '{}'
                                  CHECK (roles <@ ARRAY['traveller', 'buddy', 'admin']::text[]),
    last_login_at     timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    deleted_at        timestamptz,
    CHECK (email IS NOT NULL OR phone_e164 IS NOT NULL OR status = 'deleted')
);
CREATE TRIGGER users_updated_at BEFORE UPDATE ON identity.users
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- Sign-in through another provider (Google now; Apple later).
CREATE TABLE identity.external_identities (
    provider   text        NOT NULL CHECK (provider IN ('google')),
    subject    text        NOT NULL,           -- the provider's stable user ID ("sub")
    user_id    uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    email      citext,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject)
);
CREATE INDEX external_identities_user_idx ON identity.external_identities (user_id);

-- One-time codes. Only an HMAC of the code is stored.
CREATE TABLE identity.otp_challenges (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    purpose      text        NOT NULL CHECK (purpose IN ('verify_email', 'verify_phone', 'login_phone', 'reset_password')),
    channel      text        NOT NULL CHECK (channel IN ('email', 'sms')),
    destination  text        NOT NULL,         -- normalised email or E.164 phone
    user_id      uuid        REFERENCES identity.users (id) ON DELETE CASCADE,
    code_hash    bytea       NOT NULL,
    attempts     integer     NOT NULL DEFAULT 0,
    max_attempts integer     NOT NULL DEFAULT 5,
    expires_at   timestamptz NOT NULL,
    consumed_at  timestamptz,
    ip           inet,
    created_at   timestamptz NOT NULL DEFAULT now()
);
-- Send limits are counted per destination over a recent window.
CREATE INDEX otp_destination_recent_idx ON identity.otp_challenges (destination, created_at DESC);

-- Refresh-token sessions. Each sign-in starts a family; each refresh rotates
-- the token inside the family. Presenting an already-rotated token revokes
-- the whole family (stolen-token detection).
CREATE TABLE identity.sessions (
    id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    family_id          uuid        NOT NULL,
    user_id            uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    token_hash         bytea       NOT NULL UNIQUE,   -- SHA-256 of the refresh token
    family_expires_at  timestamptz NOT NULL,          -- absolute limit for the whole family
    expires_at         timestamptz NOT NULL,          -- this token's own limit
    rotated_at         timestamptz,
    revoked_at         timestamptz,
    revoke_reason      text,
    user_agent         text        NOT NULL DEFAULT '',
    ip                 inet,
    created_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_family_idx ON identity.sessions (family_id);
CREATE INDEX sessions_user_active_idx ON identity.sessions (user_id) WHERE revoked_at IS NULL;

-- Push-notification devices (FCM tokens).
CREATE TABLE identity.devices (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id      uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    platform     text        NOT NULL CHECK (platform IN ('android', 'ios', 'web')),
    fcm_token    text        NOT NULL UNIQUE CHECK (char_length(fcm_token) BETWEEN 20 AND 4096),
    app_version  text        NOT NULL DEFAULT '',
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX devices_user_idx ON identity.devices (user_id);

-- Consent records (DPDP): what was accepted, which version, when, from where.
CREATE TABLE identity.consents (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id     uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    document    text        NOT NULL CHECK (document IN ('terms', 'privacy')),
    version     text        NOT NULL CHECK (char_length(version) BETWEEN 1 AND 32),
    accepted_at timestamptz NOT NULL DEFAULT now(),
    ip          inet,
    user_agent  text        NOT NULL DEFAULT ''
);
CREATE INDEX consents_user_idx ON identity.consents (user_id, document, accepted_at DESC);

-- +goose Down
DROP TABLE IF EXISTS identity.consents;
DROP TABLE IF EXISTS identity.devices;
DROP TABLE IF EXISTS identity.sessions;
DROP TABLE IF EXISTS identity.otp_challenges;
DROP TABLE IF EXISTS identity.external_identities;
DROP TABLE IF EXISTS identity.users;
