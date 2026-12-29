-- Phase 4: catalog API, buddy matching, wishlist and trip cart.

-- +goose Up

-- Buddies set an hourly rate (the booking screens show "₹250 / hour").
-- A buddy without a rate does not appear in matching.
ALTER TABLE profile.buddies
    ADD COLUMN hourly_rate_paise bigint CHECK (hourly_rate_paise BETWEEN 5000 AND 500000);

-- Trip lengths the booking screens offer. Minutes live in code.
ALTER TABLE profile.reference_items DROP CONSTRAINT reference_items_kind_check;
ALTER TABLE profile.reference_items ADD CONSTRAINT reference_items_kind_check
    CHECK (kind IN ('language', 'interest', 'background', 'purpose', 'stay_duration',
                    'experience', 'gender', 'country', 'trip_duration'));
INSERT INTO profile.reference_items (kind, code, label, audiences, sort_order) VALUES
    ('trip_duration', 'one_to_three_hours',  '1 – 3 Hours', '{traveller,buddy}', 10),
    ('trip_duration', 'three_to_five_hours', '3 – 5 Hours', '{traveller,buddy}', 20),
    ('trip_duration', 'half_day',            'Half Day',    '{traveller,buddy}', 30),
    ('trip_duration', 'full_day',            'Full Day',    '{traveller,buddy}', 40)
ON CONFLICT (kind, code) DO NOTHING;

-- Catalog photos uploaded by admins.
ALTER TABLE platform.uploads DROP CONSTRAINT uploads_purpose_check;
ALTER TABLE platform.uploads ADD CONSTRAINT uploads_purpose_check
    CHECK (purpose IN ('avatar', 'kyc_document', 'kyc_selfie', 'passport_page', 'catalog_image'));

-- image_key is either an S3 key ("catalog/...") or, for seed data, a path to
-- an image bundled in the app ("assets/images/..."). The thumbnail is only
-- set for uploaded images.
ALTER TABLE catalog.places      ADD COLUMN image_thumb_key text NOT NULL DEFAULT '';
ALTER TABLE catalog.experiences ADD COLUMN image_thumb_key text NOT NULL DEFAULT '';

-- Search over experiences, like places.
ALTER TABLE catalog.experiences ADD COLUMN search tsvector GENERATED ALWAYS AS (
    setweight(to_tsvector('simple', coalesce(title, '')), 'A') ||
    setweight(to_tsvector('english', coalesce(summary, '')), 'B') ||
    setweight(to_tsvector('english', coalesce(description, '')), 'C')
) STORED;
CREATE INDEX experiences_search_idx ON catalog.experiences USING gin (search);
CREATE INDEX experiences_title_trgm ON catalog.experiences USING gin (title gin_trgm_ops);
CREATE INDEX places_category_idx    ON catalog.places (city_id, category_slug) WHERE is_published;

-- Wishlist: places and experiences a traveller saved.
CREATE TABLE booking.wishlist_items (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id       uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    place_id      uuid        REFERENCES catalog.places (id) ON DELETE CASCADE,
    experience_id uuid        REFERENCES catalog.experiences (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((place_id IS NULL) <> (experience_id IS NULL))
);
CREATE UNIQUE INDEX wishlist_place_idx      ON booking.wishlist_items (user_id, place_id) WHERE place_id IS NOT NULL;
CREATE UNIQUE INDEX wishlist_experience_idx ON booking.wishlist_items (user_id, experience_id) WHERE experience_id IS NOT NULL;
CREATE INDEX wishlist_user_idx              ON booking.wishlist_items (user_id, created_at DESC);
-- Recent saves feed "Trending Destinations".
CREATE INDEX wishlist_recent_place_idx      ON booking.wishlist_items (place_id, created_at) WHERE place_id IS NOT NULL;

-- Trip cart: what the traveller plans to book. Phase 5 turns items into
-- bookings. Prices are estimates until then.
CREATE TABLE booking.cart_items (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id       uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    place_id      uuid        REFERENCES catalog.places (id) ON DELETE CASCADE,
    experience_id uuid        REFERENCES catalog.experiences (id) ON DELETE CASCADE,
    buddy_id      uuid        REFERENCES identity.users (id) ON DELETE SET NULL,
    on_date       date        NOT NULL,
    start_minute  smallint    CHECK (start_minute BETWEEN 0 AND 1439),
    trip_duration text        NOT NULL CHECK (trip_duration IN ('one_to_three_hours', 'three_to_five_hours', 'half_day', 'full_day')),
    travellers    smallint    NOT NULL DEFAULT 1 CHECK (travellers BETWEEN 1 AND 10),
    note          text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((place_id IS NULL) <> (experience_id IS NULL))
);
CREATE INDEX cart_user_idx ON booking.cart_items (user_id, created_at);

-- +goose Down
DROP TABLE IF EXISTS booking.cart_items;
DROP TABLE IF EXISTS booking.wishlist_items;
DROP INDEX IF EXISTS catalog.places_category_idx;
DROP INDEX IF EXISTS catalog.experiences_title_trgm;
DROP INDEX IF EXISTS catalog.experiences_search_idx;
ALTER TABLE catalog.experiences DROP COLUMN IF EXISTS search;
ALTER TABLE catalog.experiences DROP COLUMN IF EXISTS image_thumb_key;
ALTER TABLE catalog.places      DROP COLUMN IF EXISTS image_thumb_key;
DELETE FROM platform.uploads WHERE purpose = 'catalog_image';
ALTER TABLE platform.uploads DROP CONSTRAINT uploads_purpose_check;
ALTER TABLE platform.uploads ADD CONSTRAINT uploads_purpose_check
    CHECK (purpose IN ('avatar', 'kyc_document', 'kyc_selfie', 'passport_page'));
DELETE FROM profile.reference_items WHERE kind = 'trip_duration';
ALTER TABLE profile.reference_items DROP CONSTRAINT reference_items_kind_check;
ALTER TABLE profile.reference_items ADD CONSTRAINT reference_items_kind_check
    CHECK (kind IN ('language', 'interest', 'background', 'purpose', 'stay_duration',
                    'experience', 'gender', 'country'));
ALTER TABLE profile.buddies DROP COLUMN IF EXISTS hourly_rate_paise;
