-- Extensions and one schema per module.
-- Requires PostgreSQL 18 (uuidv7() is built in from 18).

-- +goose Up
CREATE EXTENSION IF NOT EXISTS postgis;     -- geography points, distance search
CREATE EXTENSION IF NOT EXISTS vector;      -- pgvector embeddings for the AI assistant
CREATE EXTENSION IF NOT EXISTS pg_trgm;     -- typo-tolerant name search
CREATE EXTENSION IF NOT EXISTS citext;      -- case-insensitive emails and slugs
CREATE EXTENSION IF NOT EXISTS btree_gist;  -- exclusion constraints against double-booking

CREATE SCHEMA IF NOT EXISTS platform;
CREATE SCHEMA IF NOT EXISTS identity;
CREATE SCHEMA IF NOT EXISTS profile;
CREATE SCHEMA IF NOT EXISTS availability;
CREATE SCHEMA IF NOT EXISTS verification;
CREATE SCHEMA IF NOT EXISTS catalog;
CREATE SCHEMA IF NOT EXISTS booking;
CREATE SCHEMA IF NOT EXISTS messaging;
CREATE SCHEMA IF NOT EXISTS payment;
CREATE SCHEMA IF NOT EXISTS review;
CREATE SCHEMA IF NOT EXISTS safety;
CREATE SCHEMA IF NOT EXISTS assistant;

-- Shared trigger: keep updated_at current on every UPDATE.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION platform.set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS platform.set_updated_at();
DROP SCHEMA IF EXISTS assistant, safety, review, payment, messaging, booking,
    catalog, verification, availability, profile, identity, platform CASCADE;
-- Extensions are left installed: other databases on the server may use them.
