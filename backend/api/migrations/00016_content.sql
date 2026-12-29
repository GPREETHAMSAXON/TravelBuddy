-- +goose Up
-- App content managed in the admin panel (content-admin/, the panel built
-- by vijaysampath3): the Explore map's tags, destinations and hotels, the
-- Reels, and the Home screen's sections and their banners and cards.
--
-- The columns match the panel's original Supabase tables
-- (content-admin/supabase/migrations), so the panel and the app read the
-- same rows they always did; only the server changed. Images and videos
-- live in the public content bucket; *_path columns hold object names in it.
CREATE SCHEMA content;

-- Filter buttons above the Explore map. Each destination has one.
CREATE TABLE content.place_tags (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    name       text        NOT NULL UNIQUE
                           CHECK (char_length(trim(name)) BETWEEN 1 AND 24 AND lower(name) NOT IN ('all', 'hotels')),
    sort_order integer     NOT NULL DEFAULT 0,
    is_active  boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX place_tags_name_key_ci ON content.place_tags (lower(name));
CREATE TRIGGER place_tags_updated_at BEFORE UPDATE ON content.place_tags
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

INSERT INTO content.place_tags (name, sort_order) VALUES
    ('Beaches', 1), ('Viewpoints', 2), ('Heritage', 3), ('Nature', 4);

CREATE TABLE content.destinations (
    id               uuid             PRIMARY KEY DEFAULT uuidv7(),
    name             text             NOT NULL CHECK (length(trim(name)) > 0),
    description      text             NOT NULL,
    state            text             NOT NULL,
    city             text             NOT NULL,
    country          text             NOT NULL DEFAULT 'India',
    latitude         double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude        double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    image_paths      text[]           NOT NULL DEFAULT '{}', -- the first is the cover
    category         text             NOT NULL
                                      REFERENCES content.place_tags (name) ON UPDATE CASCADE,
    subtitle         text,
    rating_label     text,
    duration_label   text,
    distance_label   text,
    adult_price      integer          CHECK (adult_price >= 0),
    child_price      integer          CHECK (child_price >= 0),
    best_season      text,
    estimated_budget numeric(12, 2)   CHECK (estimated_budget >= 0),
    is_featured      boolean          NOT NULL DEFAULT false,
    is_active        boolean          NOT NULL DEFAULT true,
    created_at       timestamptz      NOT NULL DEFAULT now(),
    updated_at       timestamptz      NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX destinations_place_key
    ON content.destinations (lower(name), lower(city), lower(state), lower(country));
CREATE INDEX destinations_filter_idx  ON content.destinations (is_active, category);
CREATE INDEX destinations_created_idx ON content.destinations (created_at DESC);
CREATE INDEX destinations_category_idx ON content.destinations (category);
CREATE TRIGGER destinations_updated_at BEFORE UPDATE ON content.destinations
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

CREATE TABLE content.hotels (
    id              uuid             PRIMARY KEY DEFAULT uuidv7(),
    name            text             NOT NULL CHECK (length(trim(name)) > 0),
    address         text,
    city            text             NOT NULL,
    latitude        double precision NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude       double precision NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    description     text,
    phone           text,
    website         text,
    price_per_night integer          CHECK (price_per_night >= 0),
    rating_label    text,
    amenities       text[]           NOT NULL DEFAULT '{}',
    image_paths     text[]           NOT NULL DEFAULT '{}',
    source_id       text             UNIQUE, -- OpenStreetMap ID of imported hotels
    is_active       boolean          NOT NULL DEFAULT true,
    created_at      timestamptz      NOT NULL DEFAULT now(),
    updated_at      timestamptz      NOT NULL DEFAULT now()
);
CREATE INDEX hotels_created_idx ON content.hotels (created_at DESC);
CREATE TRIGGER hotels_updated_at BEFORE UPDATE ON content.hotels
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

CREATE TABLE content.reels (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    title       text        NOT NULL CHECK (length(trim(title)) > 0),
    location    text        NOT NULL,
    description text        NOT NULL,
    image_path  text        NOT NULL,  -- cover; without a video the reel is a still image
    video_path  text,
    tags        text[]      NOT NULL DEFAULT '{}',
    facts       jsonb       NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(facts) = 'array'), -- [{icon,label,value}]
    highlights  text[]      NOT NULL DEFAULT '{}',
    tips        text[]      NOT NULL DEFAULT '{}',
    sort_order  integer     NOT NULL DEFAULT 0,
    is_active   boolean     NOT NULL DEFAULT true,
    starts_at   timestamptz,
    ends_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT reels_schedule_check CHECK (ends_at > starts_at)
);
CREATE TRIGGER reels_updated_at BEFORE UPDATE ON content.reels
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- Sections of an app screen, and the banners, cards and categories in them.
CREATE TABLE content.app_content_sections (
    key        text        PRIMARY KEY CHECK (key ~ '^[a-z_]{1,40}$'),
    screen     text        NOT NULL,
    title      text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 40),
    is_visible boolean     NOT NULL DEFAULT true,
    sort_order integer     NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER app_content_sections_updated_at BEFORE UPDATE ON content.app_content_sections
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

INSERT INTO content.app_content_sections (key, screen, title, sort_order) VALUES
    ('category', 'home', 'Categories', 0),
    ('hero_banner', 'home', 'Featured banners', 1),
    ('featured_experience', 'home', 'Featured Experiences', 2),
    ('destination', 'home', 'Trending Destinations', 3),
    ('recommendation', 'home', 'AI Recommends For You', 4),
    ('plan_trip_banner', 'home', 'Plan My Trip', 5);

CREATE TABLE content.app_media_items (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    placement      text        NOT NULL REFERENCES content.app_content_sections (key),
    title          text        NOT NULL,
    subtitle       text,
    badge_text     text,
    caption        text,
    slogan         text,
    distance_label text,
    rating_label   text,
    duration_label text,
    price_label    text,
    adult_price    integer     CHECK (adult_price >= 0),
    child_price    integer     CHECK (child_price >= 0),
    tags           text[]      NOT NULL DEFAULT '{}',
    image_url      text        NOT NULL DEFAULT '', -- full public URL of storage_path; '' for icon-only categories
    storage_path   text,
    icon           text,
    color          text        CHECK (color ~ '^#[0-9A-Fa-f]{6}$'),
    link           text,
    sort_order     integer     NOT NULL DEFAULT 0,
    is_active      boolean     NOT NULL DEFAULT true,
    starts_at      timestamptz,
    ends_at        timestamptz,
    created_by     uuid        REFERENCES identity.users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT app_media_items_schedule_check CHECK (ends_at > starts_at)
);
CREATE INDEX app_media_items_placement_order_idx
    ON content.app_media_items (placement, sort_order, created_at DESC);
CREATE INDEX app_media_items_storage_path_idx ON content.app_media_items (storage_path);
CREATE INDEX app_media_items_created_by_idx ON content.app_media_items (created_by);
CREATE TRIGGER app_media_items_updated_at BEFORE UPDATE ON content.app_media_items
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

INSERT INTO content.app_media_items (placement, sort_order, title, icon, color, link) VALUES
    ('category', 1, 'Explore', 'explore', '#FF5E36', 'explore'),
    ('category', 2, 'Hotels', 'hotel', '#3B82F6', 'hotels'),
    ('category', 3, 'Transport', 'bus', '#10B981', 'coming_soon'),
    ('category', 4, 'Car Rentals', 'key', '#8B5CF6', 'coming_soon'),
    ('category', 5, 'All', 'grid', '#F59E0B', 'explore');

-- +goose Down
DROP SCHEMA IF EXISTS content CASCADE;
