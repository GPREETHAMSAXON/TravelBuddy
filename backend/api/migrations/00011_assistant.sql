-- +goose Up
-- Phase 8: the AI travel assistant.

CREATE TABLE assistant.sessions (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    city_id         uuid        NOT NULL REFERENCES catalog.cities (id),
    area            text        NOT NULL DEFAULT '' CHECK (char_length(area) <= 80), -- e.g. 'Araku Valley'
    title           text        NOT NULL DEFAULT '' CHECK (char_length(title) <= 120),
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_message_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_idx ON assistant.sessions (user_id, last_message_at DESC);

-- Every turn, with what it cost and which tools it used, for evals and
-- cost tracking.
CREATE TABLE assistant.messages (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    session_id    uuid        NOT NULL REFERENCES assistant.sessions (id) ON DELETE CASCADE,
    user_id       uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    role          text        NOT NULL CHECK (role IN ('user', 'assistant')),
    content       text        NOT NULL CHECK (char_length(content) <= 20000),
    quick_action  text,       -- user turns started from a quick-action button
    cards         jsonb       NOT NULL DEFAULT '[]',  -- places, buddies, fares, itinerary shown with the reply
    tool_calls    jsonb       NOT NULL DEFAULT '[]',  -- [{name, input, ok, ms}]
    status        text        NOT NULL DEFAULT 'complete' CHECK (status IN ('complete', 'failed', 'blocked', 'stopped')),
    model         text        NOT NULL DEFAULT '',
    input_tokens  integer     NOT NULL DEFAULT 0,
    output_tokens integer     NOT NULL DEFAULT 0,
    cost_micros   bigint      NOT NULL DEFAULT 0,     -- US dollars x 1,000,000
    latency_ms    integer     NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX messages_session_idx ON assistant.messages (session_id, created_at);
CREATE INDEX messages_user_recent_idx ON assistant.messages (user_id, created_at DESC) WHERE role = 'user';

CREATE TABLE assistant.feedback (
    message_id uuid        PRIMARY KEY REFERENCES assistant.messages (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    rating     text        NOT NULL CHECK (rating IN ('up', 'down')),
    reason     text        CHECK (reason IN ('wrong', 'unhelpful', 'unsafe', 'outdated', 'other')),
    comment    text        NOT NULL DEFAULT '' CHECK (char_length(comment) <= 1000),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Retrieval: places, experiences and approved buddy bios, embedded at 512
-- dimensions (the model is recorded per row; changing it re-embeds).
CREATE TABLE assistant.embeddings (
    source_type  text        NOT NULL CHECK (source_type IN ('place', 'experience', 'buddy')),
    source_id    uuid        NOT NULL,
    city_id      uuid        NOT NULL REFERENCES catalog.cities (id) ON DELETE CASCADE,
    title        text        NOT NULL,
    content      text        NOT NULL,
    content_hash text        NOT NULL,
    model        text        NOT NULL,
    embedding    vector(512) NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_type, source_id)
);
CREATE INDEX embeddings_vector_idx ON assistant.embeddings USING hnsw (embedding vector_cosine_ops);
CREATE INDEX embeddings_city_idx ON assistant.embeddings (city_id);

-- Spend per user per day (India date), for limits.
CREATE TABLE assistant.usage_daily (
    user_id     uuid    NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    day         date    NOT NULL,
    messages    integer NOT NULL DEFAULT 0,
    cost_micros bigint  NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, day)
);

-- Typical fares for estimates. Not quotes: every answer labels them.
CREATE TABLE assistant.fare_rates (
    city_id        uuid     NOT NULL REFERENCES catalog.cities (id) ON DELETE CASCADE,
    vehicle        text     NOT NULL CHECK (vehicle IN ('bike_taxi', 'auto', 'mini_cab', 'sedan', 'suv')),
    label          text     NOT NULL,
    base_paise     integer  NOT NULL CHECK (base_paise >= 0),   -- includes base_km
    base_km        numeric(4,1) NOT NULL DEFAULT 0,
    per_km_paise   integer  NOT NULL CHECK (per_km_paise >= 0),
    min_paise      integer  NOT NULL DEFAULT 0,
    night_percent  smallint NOT NULL DEFAULT 0,                  -- extra, 22:00 to 06:00
    seats          smallint NOT NULL,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (city_id, vehicle)
);

-- +goose Down
DROP TABLE IF EXISTS assistant.fare_rates;
DROP TABLE IF EXISTS assistant.usage_daily;
DROP TABLE IF EXISTS assistant.embeddings;
DROP TABLE IF EXISTS assistant.feedback;
DROP TABLE IF EXISTS assistant.messages;
DROP TABLE IF EXISTS assistant.sessions;
