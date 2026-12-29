-- Phase 5: bookings, chat and notifications.

-- +goose Up

-- Lifecycle:
--   requested -> accepted -> confirmed -> in_progress -> completed
--   requested -> declined | expired | cancelled
--   accepted, confirmed -> cancelled
--   in_progress, completed -> disputed
-- "accepted" waits for payment (Phase 6). Until payments exist, accepting
-- confirms straight away.
CREATE TABLE booking.bookings (
    id                    uuid        PRIMARY KEY DEFAULT uuidv7(),
    reference             text        NOT NULL UNIQUE CHECK (reference ~ '^TB-[0-9A-Z]{6}$'),
    traveller_id          uuid        NOT NULL REFERENCES identity.users (id),
    buddy_id              uuid        NOT NULL REFERENCES identity.users (id),
    city_id               uuid        NOT NULL REFERENCES catalog.cities (id),
    place_id              uuid        REFERENCES catalog.places (id),
    experience_id         uuid        REFERENCES catalog.experiences (id),
    start_at              timestamptz NOT NULL,
    end_at                timestamptz NOT NULL,
    trip_duration         text        NOT NULL CHECK (trip_duration IN ('one_to_three_hours', 'three_to_five_hours', 'half_day', 'full_day')),
    party_size            smallint    NOT NULL CHECK (party_size BETWEEN 1 AND 6),
    traveller_note        text        NOT NULL DEFAULT '' CHECK (char_length(traveller_note) <= 1000),
    buddy_note            text        NOT NULL DEFAULT '' CHECK (char_length(buddy_note) <= 1000),
    -- Quote, fixed when the request is made.
    hourly_rate_paise     bigint      NOT NULL CHECK (hourly_rate_paise > 0),
    base_paise            bigint      NOT NULL CHECK (base_paise >= 0),
    party_surcharge_paise bigint      NOT NULL CHECK (party_surcharge_paise >= 0),
    total_paise           bigint      NOT NULL CHECK (total_paise = base_paise + party_surcharge_paise),
    currency              char(3)     NOT NULL DEFAULT 'INR',
    status                text        NOT NULL DEFAULT 'requested' CHECK (status IN
                              ('requested', 'accepted', 'confirmed', 'in_progress', 'completed',
                               'declined', 'expired', 'cancelled', 'disputed')),
    expires_at            timestamptz NOT NULL,       -- an unanswered request expires then
    decline_reason        text,
    cancel_reason         text,
    cancel_note           text        NOT NULL DEFAULT '',
    cancelled_by          text        CHECK (cancelled_by IN ('traveller', 'buddy', 'admin', 'system')),
    idempotency_key       text        NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 100),
    accepted_at           timestamptz,
    confirmed_at          timestamptz,
    started_at            timestamptz,
    completed_at          timestamptz,
    closed_at             timestamptz,                -- declined, expired or cancelled
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CHECK (end_at > start_at),
    CHECK (traveller_id <> buddy_id),
    CHECK (place_id IS NULL OR experience_id IS NULL),
    UNIQUE (traveller_id, idempotency_key),
    -- A buddy can never hold two overlapping trips. Requests do not hold
    -- the slot; accepting one does.
    CONSTRAINT bookings_no_double_booking EXCLUDE USING gist (
        buddy_id WITH =, tstzrange(start_at, end_at) WITH &&
    ) WHERE (status IN ('accepted', 'confirmed', 'in_progress'))
);
CREATE INDEX bookings_traveller_idx ON booking.bookings (traveller_id, start_at DESC);
CREATE INDEX bookings_buddy_idx     ON booking.bookings (buddy_id, start_at DESC);
CREATE INDEX bookings_expiry_idx    ON booking.bookings (expires_at) WHERE status = 'requested';
CREATE INDEX bookings_active_idx    ON booking.bookings (end_at) WHERE status IN ('confirmed', 'in_progress');
CREATE TRIGGER bookings_updated_at
    BEFORE UPDATE ON booking.bookings
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- Every change of status, append-only.
CREATE TABLE booking.events (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    booking_id    uuid        NOT NULL REFERENCES booking.bookings (id) ON DELETE CASCADE,
    occurred_at   timestamptz NOT NULL DEFAULT now(),
    actor         text        NOT NULL CHECK (actor IN ('traveller', 'buddy', 'admin', 'system')),
    actor_user_id uuid,
    from_status   text,
    to_status     text        NOT NULL,
    detail        jsonb       NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX booking_events_idx ON booking.events (booking_id, occurred_at);

-- +goose StatementBegin
CREATE FUNCTION booking.forbid_event_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'booking.events is append-only';
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER booking_events_append_only
    BEFORE UPDATE OR DELETE ON booking.events
    FOR EACH ROW WHEN (pg_trigger_depth() = 0)
    EXECUTE FUNCTION booking.forbid_event_change();

-- Bookings take at most 6 people; the cart follows.
UPDATE booking.cart_items SET travellers = 6 WHERE travellers > 6;
ALTER TABLE booking.cart_items DROP CONSTRAINT cart_items_travellers_check;
ALTER TABLE booking.cart_items ADD CONSTRAINT cart_items_travellers_check CHECK (travellers BETWEEN 1 AND 6);

-- Chat: one conversation per booking, opened with the request.
CREATE TABLE messaging.conversations (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    booking_id      uuid        NOT NULL UNIQUE REFERENCES booking.bookings (id) ON DELETE CASCADE,
    traveller_id    uuid        NOT NULL REFERENCES identity.users (id),
    buddy_id        uuid        NOT NULL REFERENCES identity.users (id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_message_at timestamptz
);
CREATE INDEX conversations_traveller_idx ON messaging.conversations (traveller_id, last_message_at DESC NULLS LAST);
CREATE INDEX conversations_buddy_idx     ON messaging.conversations (buddy_id, last_message_at DESC NULLS LAST);

CREATE TABLE messaging.messages (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    conversation_id uuid        NOT NULL REFERENCES messaging.conversations (id) ON DELETE CASCADE,
    sender_id       uuid        REFERENCES identity.users (id),   -- NULL: system message
    body            text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    masked          boolean     NOT NULL DEFAULT false,           -- contact details were hidden
    client_id       text        CHECK (char_length(client_id) BETWEEN 8 AND 64),
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX messages_conversation_idx ON messaging.messages (conversation_id, id DESC);
-- A retried send with the same client_id is stored once.
CREATE UNIQUE INDEX messages_client_idx ON messaging.messages (conversation_id, sender_id, client_id)
    WHERE client_id IS NOT NULL;

CREATE TABLE messaging.reads (
    conversation_id uuid        NOT NULL REFERENCES messaging.conversations (id) ON DELETE CASCADE,
    user_id         uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    last_read_id    uuid        NOT NULL,
    read_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, user_id)
);

-- In-app notifications (the bell). Push is sent from the same outbox event.
CREATE TABLE platform.notifications (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    kind       text        NOT NULL,
    title      text        NOT NULL,
    body       text        NOT NULL,
    data       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    outbox_id  uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at    timestamptz,
    UNIQUE (outbox_id, user_id)
);
CREATE INDEX notifications_user_idx ON platform.notifications (user_id, created_at DESC);
CREATE INDEX notifications_unread_idx ON platform.notifications (user_id) WHERE read_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS platform.notifications;
DROP TABLE IF EXISTS messaging.reads;
DROP TABLE IF EXISTS messaging.messages;
DROP TABLE IF EXISTS messaging.conversations;
ALTER TABLE booking.cart_items DROP CONSTRAINT cart_items_travellers_check;
ALTER TABLE booking.cart_items ADD CONSTRAINT cart_items_travellers_check CHECK (travellers BETWEEN 1 AND 10);
DROP TABLE IF EXISTS booking.events;
DROP FUNCTION IF EXISTS booking.forbid_event_change();
DROP TABLE IF EXISTS booking.bookings;
