-- Phase 2: traveller and buddy profiles, weekly availability, uploads,
-- avatars, and the reference lists the onboarding screens show.

-- +goose Up

-- Reference lists. Each option has a stable code (stored on profiles) and a
-- display label (shown by the app). Retiring an option sets is_active false;
-- codes are never reused.
CREATE TABLE profile.reference_items (
    kind       text    NOT NULL CHECK (kind IN ('language', 'interest', 'background', 'purpose',
                                                'stay_duration', 'experience', 'gender', 'country')),
    code       text    NOT NULL CHECK (code ~ '^[a-z0-9_]+$'),
    label      text    NOT NULL,
    audiences  text[]  NOT NULL DEFAULT '{traveller,buddy}'
                       CHECK (audiences <@ ARRAY['traveller', 'buddy']::text[]),
    sort_order integer NOT NULL DEFAULT 0,
    is_active  boolean NOT NULL DEFAULT true,
    PRIMARY KEY (kind, code)
);

INSERT INTO profile.reference_items (kind, code, label, audiences, sort_order) VALUES
    -- Languages (ISO 639-1 codes).
    ('language', 'en', 'English', '{traveller,buddy}', 10),
    ('language', 'hi', 'Hindi', '{traveller,buddy}', 20),
    ('language', 'te', 'Telugu', '{traveller,buddy}', 30),
    ('language', 'ta', 'Tamil', '{traveller,buddy}', 40),
    ('language', 'kn', 'Kannada', '{traveller,buddy}', 50),
    ('language', 'ml', 'Malayalam', '{traveller,buddy}', 60),
    ('language', 'mr', 'Marathi', '{traveller,buddy}', 70),
    ('language', 'bn', 'Bengali', '{traveller,buddy}', 80),
    ('language', 'gu', 'Gujarati', '{traveller,buddy}', 90),
    ('language', 'pa', 'Punjabi', '{traveller,buddy}', 100),
    ('language', 'es', 'Spanish', '{traveller,buddy}', 110),
    ('language', 'fr', 'French', '{traveller,buddy}', 120),
    ('language', 'de', 'German', '{traveller,buddy}', 130),
    ('language', 'ja', 'Japanese', '{traveller,buddy}', 140),
    ('language', 'zh', 'Mandarin', '{traveller,buddy}', 150),
    ('language', 'ar', 'Arabic', '{traveller,buddy}', 160),
    ('language', 'ko', 'Korean', '{traveller,buddy}', 170),

    -- One interest taxonomy for both sides, so travellers can be matched
    -- with buddies. The buddy screen shows 8 of these, the traveller screen 10.
    ('interest', 'beaches', 'Beaches', '{buddy}', 10),
    ('interest', 'culture', 'History & Culture', '{traveller,buddy}', 20),
    ('interest', 'heritage', 'Heritage', '{buddy}', 30),
    ('interest', 'food', 'Food & Cuisine', '{traveller,buddy}', 40),
    ('interest', 'street_food', 'Street Food', '{traveller}', 50),
    ('interest', 'adventure', 'Adventure', '{traveller,buddy}', 60),
    ('interest', 'nature', 'Nature & Trekking', '{traveller,buddy}', 70),
    ('interest', 'photography', 'Photography', '{traveller,buddy}', 80),
    ('interest', 'nightlife', 'Nightlife', '{traveller,buddy}', 90),
    ('interest', 'shopping', 'Shopping', '{traveller}', 100),
    ('interest', 'art_museums', 'Art & Museums', '{traveller}', 110),
    ('interest', 'yoga_wellness', 'Yoga & Wellness', '{traveller}', 120),

    ('background', 'student', 'Student', '{traveller,buddy}', 10),
    ('background', 'professional', 'Professional', '{traveller,buddy}', 20),
    ('background', 'local_expert', 'Local Expert', '{traveller,buddy}', 30),
    ('background', 'retired', 'Retired', '{traveller,buddy}', 40),
    ('background', 'artist', 'Artist', '{traveller,buddy}', 50),
    ('background', 'entrepreneur', 'Entrepreneur', '{traveller,buddy}', 60),

    ('purpose', 'leisure', 'Leisure / Tourism', '{traveller}', 10),
    ('purpose', 'business', 'Business / Corporate', '{traveller}', 20),
    ('purpose', 'friends_family', 'Friends & Family', '{traveller}', 30),
    ('purpose', 'medical', 'Medical Tourism', '{traveller}', 40),
    ('purpose', 'education', 'Education', '{traveller}', 50),
    ('purpose', 'other', 'Other Purposes', '{traveller}', 60),

    ('stay_duration', 'few_hours', 'A few hours', '{traveller}', 10),
    ('stay_duration', 'half_day', 'Half a day', '{traveller}', 20),
    ('stay_duration', 'one_day', '1 day', '{traveller}', 30),
    ('stay_duration', 'two_three_days', '2–3 days', '{traveller}', 40),
    ('stay_duration', 'flexible', 'Customizable', '{traveller}', 50),

    ('experience', 'under_1_year', 'Less than 1 Year', '{buddy}', 10),
    ('experience', 'one_to_three_years', '1 – 3 Years', '{buddy}', 20),
    ('experience', 'three_to_five_years', '3 – 5 Years', '{buddy}', 30),
    ('experience', 'five_plus_years', '5+ Years', '{buddy}', 40),

    ('gender', 'male', 'Male', '{traveller,buddy}', 10),
    ('gender', 'female', 'Female', '{traveller,buddy}', 20),
    ('gender', 'other', 'Other', '{traveller,buddy}', 30),
    ('gender', 'prefer_not_to_say', 'Prefer not to say', '{traveller,buddy}', 40),

    -- Countries (ISO 3166-1 alpha-2, lower case), as listed in the app.
    ('country', 'in', 'India', '{traveller}', 10),
    ('country', 'us', 'United States', '{traveller}', 20),
    ('country', 'gb', 'United Kingdom', '{traveller}', 30),
    ('country', 'de', 'Germany', '{traveller}', 40),
    ('country', 'fr', 'France', '{traveller}', 50),
    ('country', 'au', 'Australia', '{traveller}', 60),
    ('country', 'ca', 'Canada', '{traveller}', 70),
    ('country', 'jp', 'Japan', '{traveller}', 80),
    ('country', 'sg', 'Singapore', '{traveller}', 90),
    ('country', 'ae', 'UAE', '{traveller}', 100),
    ('country', 'it', 'Italy', '{traveller}', 110),
    ('country', 'es', 'Spain', '{traveller}', 120),
    ('country', 'br', 'Brazil', '{traveller}', 130),
    ('country', 'cn', 'China', '{traveller}', 140),
    ('country', 'kr', 'South Korea', '{traveller}', 150),
    ('country', 'nl', 'Netherlands', '{traveller}', 160),
    ('country', 'se', 'Sweden', '{traveller}', 170);

-- Cities a buddy can choose (from the buddy screen). Only active cities are
-- shown to travellers; the others collect buddies ahead of launch there.
-- Centres are approximate.
INSERT INTO catalog.cities (slug, name, state, center, is_active) VALUES
    ('visakhapatnam', 'Visakhapatnam', 'Andhra Pradesh', ST_SetSRID(ST_MakePoint(83.2185, 17.6868), 4326)::geography, true),
    ('hyderabad', 'Hyderabad', 'Telangana', ST_SetSRID(ST_MakePoint(78.4867, 17.3850), 4326)::geography, false),
    ('vijayawada', 'Vijayawada', 'Andhra Pradesh', ST_SetSRID(ST_MakePoint(80.6480, 16.5062), 4326)::geography, false),
    ('tirupati', 'Tirupati', 'Andhra Pradesh', ST_SetSRID(ST_MakePoint(79.4192, 13.6288), 4326)::geography, false),
    ('bengaluru', 'Bengaluru', 'Karnataka', ST_SetSRID(ST_MakePoint(77.5946, 12.9716), 4326)::geography, false),
    ('chennai', 'Chennai', 'Tamil Nadu', ST_SetSRID(ST_MakePoint(80.2707, 13.0827), 4326)::geography, false),
    ('kochi', 'Kochi', 'Kerala', ST_SetSRID(ST_MakePoint(76.2673, 9.9312), 4326)::geography, false),
    ('goa', 'Goa', 'Goa', ST_SetSRID(ST_MakePoint(73.8278, 15.4909), 4326)::geography, false),
    ('mumbai', 'Mumbai', 'Maharashtra', ST_SetSRID(ST_MakePoint(72.8777, 19.0760), 4326)::geography, false)
ON CONFLICT (slug) DO NOTHING;

-- Traveller profile: basic details, buddy preferences, trip intent.
CREATE TABLE profile.travellers (
    user_id         uuid        PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    nationality     text,                      -- reference_items kind 'country'
    date_of_birth   date,
    gender          text,                      -- kind 'gender'
    pref_languages  text[]      NOT NULL DEFAULT '{}',
    pref_age_min    smallint    NOT NULL DEFAULT 18 CHECK (pref_age_min BETWEEN 18 AND 99),
    pref_age_max    smallint    NOT NULL DEFAULT 45 CHECK (pref_age_max BETWEEN 18 AND 99),
    pref_gender     text,                      -- 'male' | 'female' | NULL = no preference
    pref_background text,                      -- kind 'background', NULL = any
    interests       text[]      NOT NULL DEFAULT '{}',
    trip_purpose    text,                      -- kind 'purpose'
    stay_duration   text,                      -- kind 'stay_duration'
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (pref_age_min <= pref_age_max)
);
CREATE TRIGGER travellers_updated_at BEFORE UPDATE ON profile.travellers
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

-- Buddy profile. Gender, background and languages are not on the current
-- buddy screens but travellers filter on them, so the API accepts them.
CREATE TABLE profile.buddies (
    user_id       uuid        PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    city_id       uuid        REFERENCES catalog.cities (id),
    date_of_birth date,
    gender        text,
    background    text,
    experience    text,                        -- kind 'experience'
    about         text        NOT NULL DEFAULT '' CHECK (char_length(about) <= 1000),
    languages     text[]      NOT NULL DEFAULT '{}',
    interests     text[]      NOT NULL DEFAULT '{}',
    areas         text[]      NOT NULL DEFAULT '{}', -- free text, e.g. 'Rushikonda Beach'
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER buddies_updated_at BEFORE UPDATE ON profile.buddies
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();
-- Matching (Phase 4) filters by city and overlapping languages/interests.
CREATE INDEX buddies_city_idx      ON profile.buddies (city_id);
CREATE INDEX buddies_languages_idx ON profile.buddies USING gin (languages);
CREATE INDEX buddies_interests_idx ON profile.buddies USING gin (interests);

-- Profile photo. Keys point at processed JPEGs in the media bucket.
CREATE TABLE profile.avatars (
    user_id    uuid        PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    large_key  text        NOT NULL,
    small_key  text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Weekly availability, in the buddy's city time zone. Minutes since
-- midnight; a day can have several slots (the "Add time slot" button), and
-- slots on the same day may not overlap.
CREATE TABLE availability.weekly_slots (
    id           uuid     PRIMARY KEY DEFAULT uuidv7(),
    buddy_id     uuid     NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    weekday      smallint NOT NULL CHECK (weekday BETWEEN 1 AND 7), -- ISO: 1 = Monday
    start_minute smallint NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
    end_minute   smallint NOT NULL CHECK (end_minute BETWEEN 1 AND 1440),
    CHECK (start_minute < end_minute),
    EXCLUDE USING gist (
        buddy_id WITH =,
        weekday WITH =,
        int4range(start_minute, end_minute) WITH &&
    )
);

-- One-off changes: a day off, or extra hours on a specific date.
CREATE TABLE availability.exceptions (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    buddy_id     uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    on_date      date        NOT NULL,
    available    boolean     NOT NULL,           -- false = unavailable
    start_minute smallint    CHECK (start_minute BETWEEN 0 AND 1439),
    end_minute   smallint    CHECK (end_minute BETWEEN 1 AND 1440),
    note         text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((start_minute IS NULL) = (end_minute IS NULL)),
    CHECK (start_minute IS NULL OR start_minute < end_minute),
    CHECK (available = false OR start_minute IS NOT NULL) -- extra hours need times
);
CREATE INDEX exceptions_buddy_date_idx ON availability.exceptions (buddy_id, on_date);

-- Direct-to-S3 uploads. The app asks for an upload, PUTs the file to the
-- presigned URL, then hands the upload ID to the endpoint that uses it.
CREATE TABLE platform.uploads (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id      uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    purpose      text        NOT NULL CHECK (purpose IN ('avatar')),
    object_key   text        NOT NULL UNIQUE,
    content_type text        NOT NULL,
    size_bytes   bigint      NOT NULL CHECK (size_bytes > 0),
    status       text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'consumed')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    consumed_at  timestamptz
);
CREATE INDEX uploads_user_recent_idx ON platform.uploads (user_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS platform.uploads;
DROP TABLE IF EXISTS availability.exceptions;
DROP TABLE IF EXISTS availability.weekly_slots;
DROP TABLE IF EXISTS profile.avatars;
DROP TABLE IF EXISTS profile.buddies;
DROP TABLE IF EXISTS profile.travellers;
DROP TABLE IF EXISTS profile.reference_items;
DELETE FROM catalog.cities
WHERE slug IN ('hyderabad', 'vijayawada', 'tirupati', 'bengaluru', 'chennai', 'kochi', 'goa', 'mumbai');
