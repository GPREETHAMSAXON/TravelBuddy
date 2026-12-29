-- +goose Up
-- Notifications people choose and admins send: per-user preferences,
-- offers (discounts shown at meal times), admin campaigns, and a record of
-- every offer, nudge, campaign and reminder sent (for caps, opens and clicks).
CREATE SCHEMA engage;

-- What a user wants to hear about. Bookings, payments and SOS are always on.
CREATE TABLE engage.preferences (
    user_id     uuid        PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    chat        boolean     NOT NULL DEFAULT true,
    reminders   boolean     NOT NULL DEFAULT true,  -- trip tomorrow, trip in an hour
    offers      boolean     NOT NULL DEFAULT true,  -- discounts and campaigns
    meal_ideas  boolean     NOT NULL DEFAULT true,  -- breakfast, lunch, snacks, dinner ideas
    quiet_start smallint    NOT NULL DEFAULT 1320 CHECK (quiet_start BETWEEN 0 AND 1439), -- minutes after midnight IST
    quiet_end   smallint    NOT NULL DEFAULT 480  CHECK (quiet_end BETWEEN 0 AND 1439),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER preferences_updated_at BEFORE UPDATE ON engage.preferences
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- A discount or deal, shown in meal-time nudges and campaigns.
CREATE TABLE engage.offers (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    title          text        NOT NULL CHECK (char_length(trim(title)) BETWEEN 1 AND 80),
    body           text        NOT NULL CHECK (char_length(trim(body)) BETWEEN 1 AND 240),
    discount_label text        CHECK (char_length(discount_label) <= 24),  -- '20% OFF', 'Flat ₹100 off'
    code           text        CHECK (code ~ '^[A-Z0-9]{3,20}$'),
    image_path     text,       -- in the public content bucket
    link           text        CHECK (link ~ '^(tb://|https://)'),
    city           text,       -- NULL = every city
    slots          text[]      NOT NULL DEFAULT '{}'
                               CHECK (slots <@ ARRAY['breakfast', 'lunch', 'snacks', 'dinner']::text[]),
    starts_at      timestamptz,
    ends_at        timestamptz,
    is_active      boolean     NOT NULL DEFAULT true,
    created_by     uuid        REFERENCES identity.users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT offers_window_check CHECK (ends_at > starts_at)
);
CREATE INDEX offers_live_idx ON engage.offers (is_active, ends_at);
CREATE INDEX offers_created_by_idx ON engage.offers (created_by);
CREATE TRIGGER offers_updated_at BEFORE UPDATE ON engage.offers
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- A message an admin writes for an audience, sent now or at a set time.
CREATE TABLE engage.campaigns (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    title      text        NOT NULL CHECK (char_length(trim(title)) BETWEEN 1 AND 80),
    body       text        NOT NULL CHECK (char_length(trim(body)) BETWEEN 1 AND 240),
    category   text        NOT NULL DEFAULT 'offers' CHECK (category IN ('offers', 'announcement')),
    image_path text,
    link       text        CHECK (link ~ '^(tb://|https://)'),
    actions    jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(actions) = 'array' AND jsonb_array_length(actions) <= 3),
    audience   jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(audience) = 'object'),
    offer_id   uuid        REFERENCES engage.offers (id) ON DELETE SET NULL,
    status     text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'scheduled', 'sending', 'sent', 'cancelled')),
    send_at    timestamptz,
    sent_at    timestamptz,
    targeted   integer     NOT NULL DEFAULT 0,
    created_by uuid        REFERENCES identity.users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (status <> 'scheduled' OR send_at IS NOT NULL)
);
CREATE INDEX campaigns_due_idx ON engage.campaigns (send_at) WHERE status IN ('scheduled', 'sending');
CREATE INDEX campaigns_offer_idx ON engage.campaigns (offer_id);
CREATE INDEX campaigns_created_by_idx ON engage.campaigns (created_by);
CREATE TRIGGER campaigns_updated_at BEFORE UPDATE ON engage.campaigns
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- Every offer, nudge, campaign and reminder sent to someone.
CREATE TABLE engage.deliveries (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    kind            text        NOT NULL CHECK (kind IN ('meal', 'campaign', 'reminder')),
    campaign_id     uuid        REFERENCES engage.campaigns (id) ON DELETE CASCADE,
    offer_id        uuid        REFERENCES engage.offers (id) ON DELETE SET NULL,
    notification_id uuid        REFERENCES platform.notifications (id) ON DELETE SET NULL,
    dedupe_key      text        NOT NULL,  -- 'lunch:2026-12-29', 'campaign:<id>', 'trip24:<booking>'
    sent_on         date        NOT NULL DEFAULT (now() AT TIME ZONE 'Asia/Kolkata')::date,
    created_at      timestamptz NOT NULL DEFAULT now(),
    opened_at       timestamptz,
    action          text        CHECK (char_length(action) <= 24),
    UNIQUE (user_id, dedupe_key)
);
CREATE INDEX deliveries_campaign_idx     ON engage.deliveries (campaign_id);
CREATE INDEX deliveries_offer_idx        ON engage.deliveries (offer_id);
CREATE INDEX deliveries_notification_idx ON engage.deliveries (notification_id);
CREATE INDEX deliveries_daily_idx        ON engage.deliveries (user_id, sent_on) WHERE kind IN ('meal', 'campaign');

-- One row: how meal-time ideas run.
CREATE TABLE engage.settings (
    id          boolean     PRIMARY KEY DEFAULT true CHECK (id),
    meal_ideas  boolean     NOT NULL DEFAULT true,
    slots       jsonb       NOT NULL DEFAULT '{"breakfast":"08:30","lunch":"12:45","snacks":"16:45","dinner":"19:45"}'
                            CHECK (jsonb_typeof(slots) = 'object'),
    daily_cap   smallint    NOT NULL DEFAULT 2 CHECK (daily_cap BETWEEN 0 AND 6),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO engage.settings DEFAULT VALUES;
CREATE TRIGGER settings_updated_at BEFORE UPDATE ON engage.settings
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- +goose Down
DROP SCHEMA IF EXISTS engage CASCADE;
