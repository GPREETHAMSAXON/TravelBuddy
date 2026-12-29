-- +goose Up
-- Phase 10: the recommendation model. It holds item pairs and counts only,
-- never who did what; training replaces the rows each night.
CREATE SCHEMA recommend;

-- Items are "p:<place id>" or "e:<experience id>".
CREATE TABLE recommend.neighbours (
    item      text NOT NULL CHECK (item ~ '^[pe]:'),
    neighbour text NOT NULL CHECK (neighbour ~ '^[pe]:'),
    score     real NOT NULL CHECK (score > 0),
    PRIMARY KEY (item, neighbour)
);

CREATE TABLE recommend.popularity (
    item  text PRIMARY KEY CHECK (item ~ '^[pe]:'),
    score real NOT NULL CHECK (score BETWEEN 0 AND 1)
);

-- One row per training run, with its offline evaluation.
CREATE TABLE recommend.models (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    trained_at   timestamptz NOT NULL DEFAULT now(),
    interactions integer     NOT NULL,
    travellers   integer     NOT NULL,
    items        integer     NOT NULL,
    pairs        integer     NOT NULL,
    duration_ms  integer     NOT NULL,
    evaluation   jsonb       NOT NULL
);
CREATE INDEX models_trained_idx ON recommend.models (trained_at DESC);

-- +goose Down
DROP SCHEMA IF EXISTS recommend CASCADE;
