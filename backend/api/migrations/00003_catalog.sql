-- Catalog: cities, categories, places, experiences.
-- Created in Phase 0 so seed data exists from day one; Phase 4 adds the API.

-- +goose Up
CREATE TABLE catalog.cities (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    slug         citext      NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9-]+$'),
    name         text        NOT NULL,
    state        text        NOT NULL,
    country_code char(2)     NOT NULL DEFAULT 'IN',
    timezone     text        NOT NULL DEFAULT 'Asia/Kolkata',
    center       geography(Point, 4326) NOT NULL,
    is_active    boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE catalog.categories (
    slug       text    PRIMARY KEY CHECK (slug ~ '^[a-z0-9-]+$'),
    name       text    NOT NULL,
    icon       text    NOT NULL DEFAULT '',
    sort_order integer NOT NULL DEFAULT 0
);

CREATE TABLE catalog.places (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    city_id           uuid        NOT NULL REFERENCES catalog.cities (id),
    slug              citext      NOT NULL CHECK (slug ~ '^[a-z0-9-]+$'),
    name              text        NOT NULL,
    category_slug     text        NOT NULL REFERENCES catalog.categories (slug),
    tagline           text        NOT NULL DEFAULT '',
    short_description text        NOT NULL DEFAULT '',
    description       text        NOT NULL DEFAULT '',
    location          geography(Point, 4326) NOT NULL,
    address           text        NOT NULL DEFAULT '',
    image_key         text        NOT NULL DEFAULT '',  -- S3 key; app asset path until Phase 4
    price_from_paise  bigint      CHECK (price_from_paise >= 0),
    price_note        text        NOT NULL DEFAULT '',  -- e.g. 'Ropeway and entry'
    featured_tag      text        NOT NULL DEFAULT '',  -- banner label, e.g. 'HERITAGE & CLIFFS'
    is_featured       boolean     NOT NULL DEFAULT false,
    trending_score    integer     NOT NULL DEFAULT 0,
    is_published      boolean     NOT NULL DEFAULT true,
    search            tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', coalesce(name, '')), 'A') ||
        setweight(to_tsvector('english', coalesce(tagline, '') || ' ' || coalesce(short_description, '')), 'B') ||
        setweight(to_tsvector('english', coalesce(description, '')), 'C')
    ) STORED,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (city_id, slug)
);
CREATE INDEX places_location_idx ON catalog.places USING gist (location);
CREATE INDEX places_search_idx   ON catalog.places USING gin (search);
CREATE INDEX places_name_trgm    ON catalog.places USING gin (name gin_trgm_ops);
CREATE INDEX places_city_feed    ON catalog.places (city_id, is_featured, trending_score DESC)
    WHERE is_published;

CREATE TABLE catalog.experiences (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    city_id          uuid        NOT NULL REFERENCES catalog.cities (id),
    slug             citext      NOT NULL CHECK (slug ~ '^[a-z0-9-]+$'),
    title            text        NOT NULL,
    summary          text        NOT NULL DEFAULT '',
    description      text        NOT NULL DEFAULT '',
    duration_days    integer     NOT NULL CHECK (duration_days BETWEEN 1 AND 30),
    tags             text[]      NOT NULL DEFAULT '{}',
    price_from_paise bigint      NOT NULL CHECK (price_from_paise >= 0),
    currency         char(3)     NOT NULL DEFAULT 'INR',
    image_key        text        NOT NULL DEFAULT '',
    is_featured      boolean     NOT NULL DEFAULT false,
    sort_order       integer     NOT NULL DEFAULT 0,
    is_published     boolean     NOT NULL DEFAULT true,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (city_id, slug)
);

CREATE TABLE catalog.experience_places (
    experience_id uuid    NOT NULL REFERENCES catalog.experiences (id) ON DELETE CASCADE,
    place_id      uuid    NOT NULL REFERENCES catalog.places (id),
    position      integer NOT NULL CHECK (position >= 0),
    PRIMARY KEY (experience_id, place_id)
);

CREATE TRIGGER cities_updated_at      BEFORE UPDATE ON catalog.cities      FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();
CREATE TRIGGER places_updated_at      BEFORE UPDATE ON catalog.places      FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();
CREATE TRIGGER experiences_updated_at BEFORE UPDATE ON catalog.experiences FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- +goose Down
DROP TABLE IF EXISTS catalog.experience_places;
DROP TABLE IF EXISTS catalog.experiences;
DROP TABLE IF EXISTS catalog.places;
DROP TABLE IF EXISTS catalog.categories;
DROP TABLE IF EXISTS catalog.cities;
