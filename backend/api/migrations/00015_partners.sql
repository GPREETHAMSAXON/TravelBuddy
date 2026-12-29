-- +goose Up
-- Phase 10: partner offers (hotels, transport, car rentals) are fetched
-- live and never stored. Only clicks on "book with partner" are kept, to
-- reconcile commission; the user is forgotten when the account is erased.
CREATE SCHEMA partner;

CREATE TABLE partner.clicks (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        REFERENCES identity.users (id) ON DELETE SET NULL,
    vertical   text        NOT NULL CHECK (vertical IN ('hotels', 'transport', 'rentals')),
    provider   text        NOT NULL CHECK (provider ~ '^[a-z0-9_]{2,30}$'),
    ref        text        NOT NULL CHECK (char_length(ref) <= 200),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX clicks_created_idx  ON partner.clicks (created_at);
CREATE INDEX clicks_provider_idx ON partner.clicks (provider, created_at);
-- Account erasure clears user_id; without this it would scan the table.
CREATE INDEX clicks_user_idx     ON partner.clicks (user_id) WHERE user_id IS NOT NULL;

-- +goose Down
DROP SCHEMA IF EXISTS partner CASCADE;
