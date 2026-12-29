-- +goose Up
-- Phase 7: emergency contacts, SOS incidents, live location and alerts.

-- People to alert when the user presses SOS (up to five, in order).
CREATE TABLE safety.emergency_contacts (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id      uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    position     smallint    NOT NULL CHECK (position BETWEEN 1 AND 5),
    name         text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    phone_e164   text        NOT NULL CHECK (phone_e164 ~ '^\+[1-9][0-9]{6,14}$'),
    relationship text        NOT NULL DEFAULT '' CHECK (char_length(relationship) <= 40),
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, position),
    UNIQUE (user_id, phone_e164)
);

CREATE TABLE safety.incidents (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    -- The app's ID for this press of the button: a retry on a weak network
    -- finds the incident it already opened.
    client_id       text        NOT NULL CHECK (char_length(client_id) BETWEEN 8 AND 64),
    booking_id      uuid        REFERENCES booking.bookings (id) ON DELETE SET NULL,
    status          text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    note            text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    -- The public live-tracking link carries this random token (128 bits).
    -- It only shows this incident, and stops showing location once resolved.
    share_token     text        NOT NULL UNIQUE,
    last_location   geography(Point, 4326),
    last_accuracy_m real,
    last_ping_at    timestamptz,
    opened_at       timestamptz NOT NULL DEFAULT now(),
    acknowledged_at timestamptz,
    acknowledged_by uuid        REFERENCES identity.users (id) ON DELETE SET NULL,
    escalated_at    timestamptz,  -- ops involved police or another service; pings are kept
    escalation_note text        NOT NULL DEFAULT '' CHECK (char_length(escalation_note) <= 1000),
    ops_reminded_at timestamptz,  -- ops re-alerted because nobody acknowledged
    resolved_at     timestamptz,
    resolved_by     text        CHECK (resolved_by IN ('user', 'ops')),
    outcome         text        CHECK (outcome IN ('safe', 'false_alarm', 'handled')),
    resolution_note text        NOT NULL DEFAULT '' CHECK (char_length(resolution_note) <= 1000),
    UNIQUE (user_id, client_id),
    CHECK ((status = 'resolved') = (resolved_at IS NOT NULL))
);
-- One open incident per user: pressing SOS again returns it.
CREATE UNIQUE INDEX incidents_one_open_idx ON safety.incidents (user_id) WHERE status = 'open';
CREATE INDEX incidents_status_idx ON safety.incidents (status, opened_at DESC);

-- Location while an incident is open, every 10 seconds. Kept 90 days
-- unless the incident was escalated.
CREATE TABLE safety.location_pings (
    incident_id uuid        NOT NULL REFERENCES safety.incidents (id) ON DELETE CASCADE,
    at          timestamptz NOT NULL,   -- when the phone took the fix
    location    geography(Point, 4326) NOT NULL,
    accuracy_m  real        CHECK (accuracy_m >= 0),
    battery_pct smallint    CHECK (battery_pct BETWEEN 0 AND 100),
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (incident_id, at)
);

-- One SMS or push per contact per incident and message kind
-- (trusted_contacts_notified): the alert, and the all-clear afterwards.
CREATE TABLE safety.alerts (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    incident_id     uuid        NOT NULL REFERENCES safety.incidents (id) ON DELETE CASCADE,
    contact_name    text        NOT NULL,
    phone_e164      text        NOT NULL,
    kind            text        NOT NULL DEFAULT 'sos' CHECK (kind IN ('sos', 'all_clear')),
    channel         text        NOT NULL CHECK (channel IN ('sms', 'push')),
    contact_user_id uuid        REFERENCES identity.users (id) ON DELETE SET NULL,  -- push: the contact's account
    status          text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed')),
    attempts        smallint    NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    sent_at         timestamptz,
    last_error      text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (incident_id, phone_e164, channel, kind)
);
CREATE INDEX alerts_due_idx ON safety.alerts (next_attempt_at) WHERE status = 'pending';

-- The 112 call itself happens on the phone; this records that it did.
CREATE TABLE safety.emergency_calls (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id     uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    incident_id uuid        REFERENCES safety.incidents (id) ON DELETE SET NULL,
    number      text        NOT NULL CHECK (number ~ '^[0-9]{3,6}$'),
    location    geography(Point, 4326),
    called_at   timestamptz NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX emergency_calls_user_idx ON safety.emergency_calls (user_id, called_at DESC);

-- +goose Down
DROP TABLE IF EXISTS safety.emergency_calls;
DROP TABLE IF EXISTS safety.alerts;
DROP TABLE IF EXISTS safety.location_pings;
DROP TABLE IF EXISTS safety.incidents;
DROP TABLE IF EXISTS safety.emergency_contacts;
