-- +goose Up
-- Phase 10: Hindi and Telugu content, and cities run as configuration.
--
-- Translations live beside the English text in an i18n column:
-- {"hi": {"name": "..."}, "te": {...}}. English stays in the normal columns
-- and is the fallback for any field not translated.

ALTER TABLE catalog.cities      ADD COLUMN i18n jsonb NOT NULL DEFAULT '{}';
ALTER TABLE catalog.categories  ADD COLUMN i18n jsonb NOT NULL DEFAULT '{}';
ALTER TABLE catalog.places      ADD COLUMN i18n jsonb NOT NULL DEFAULT '{}';
ALTER TABLE catalog.experiences ADD COLUMN i18n jsonb NOT NULL DEFAULT '{}';
ALTER TABLE profile.reference_items ADD COLUMN i18n jsonb NOT NULL DEFAULT '{}';

ALTER TABLE catalog.cities      ADD CONSTRAINT cities_i18n_check      CHECK (jsonb_typeof(i18n) = 'object' AND i18n - 'hi' - 'te' = '{}'::jsonb);
ALTER TABLE catalog.categories  ADD CONSTRAINT categories_i18n_check  CHECK (jsonb_typeof(i18n) = 'object' AND i18n - 'hi' - 'te' = '{}'::jsonb);
ALTER TABLE catalog.places      ADD CONSTRAINT places_i18n_check      CHECK (jsonb_typeof(i18n) = 'object' AND i18n - 'hi' - 'te' = '{}'::jsonb);
ALTER TABLE catalog.experiences ADD CONSTRAINT experiences_i18n_check CHECK (jsonb_typeof(i18n) = 'object' AND i18n - 'hi' - 'te' = '{}'::jsonb);
ALTER TABLE profile.reference_items ADD CONSTRAINT reference_items_i18n_check CHECK (jsonb_typeof(i18n) = 'object' AND i18n - 'hi' - 'te' = '{}'::jsonb);

-- Search in Hindi and Telugu: names and taglines in both scripts, as words
-- (tsvector, 'simple' config: no stemming for these scripts) and as
-- trigrams for typos.
ALTER TABLE catalog.places ADD COLUMN i18n_text text GENERATED ALWAYS AS (
    coalesce(i18n->'hi'->>'name', '') || ' ' || coalesce(i18n->'hi'->>'tagline', '') || ' ' ||
    coalesce(i18n->'te'->>'name', '') || ' ' || coalesce(i18n->'te'->>'tagline', '')) STORED;
ALTER TABLE catalog.experiences ADD COLUMN i18n_text text GENERATED ALWAYS AS (
    coalesce(i18n->'hi'->>'title', '') || ' ' || coalesce(i18n->'hi'->>'summary', '') || ' ' ||
    coalesce(i18n->'te'->>'title', '') || ' ' || coalesce(i18n->'te'->>'summary', '')) STORED;
CREATE INDEX places_i18n_search_idx ON catalog.places USING gin (to_tsvector('simple', i18n_text));
CREATE INDEX places_i18n_trgm ON catalog.places USING gin (i18n_text gin_trgm_ops);
CREATE INDEX experiences_i18n_search_idx ON catalog.experiences USING gin (to_tsvector('simple', i18n_text));

-- Each account's language for notifications and the assistant.
ALTER TABLE identity.users ADD COLUMN locale text NOT NULL DEFAULT 'en' CHECK (locale IN ('en', 'hi', 'te'));

-- City settings that used to be assumptions: shown on the SOS screen and in
-- the ops desk. 112 works everywhere in India; the control room is local.
ALTER TABLE catalog.cities ADD COLUMN emergency_number text NOT NULL DEFAULT '112' CHECK (emergency_number ~ '^[0-9]{3,15}$');
ALTER TABLE catalog.cities ADD COLUMN police_control_room text NOT NULL DEFAULT '' CHECK (police_control_room ~ '^[0-9 +-]{0,20}$');
UPDATE catalog.cities SET police_control_room = '100' WHERE slug = 'visakhapatnam';

-- Reference list labels.
UPDATE profile.reference_items r SET i18n = v.t FROM (VALUES
    ('background', 'student', '{"hi": {"label": "छात्र"}, "te": {"label": "విద్యార్థి"}}'::jsonb),
    ('background', 'professional', '{"hi": {"label": "पेशेवर"}, "te": {"label": "వృత్తి నిపుణులు"}}'::jsonb),
    ('background', 'local_expert', '{"hi": {"label": "स्थानीय विशेषज्ञ"}, "te": {"label": "స్థానిక నిపుణులు"}}'::jsonb),
    ('background', 'retired', '{"hi": {"label": "सेवानिवृत्त"}, "te": {"label": "పదవీ విరమణ పొందినవారు"}}'::jsonb),
    ('background', 'artist', '{"hi": {"label": "कलाकार"}, "te": {"label": "కళాకారులు"}}'::jsonb),
    ('background', 'entrepreneur', '{"hi": {"label": "उद्यमी"}, "te": {"label": "వ్యాపారవేత్త"}}'::jsonb),
    ('country', 'in', '{"hi": {"label": "भारत"}, "te": {"label": "భారతదేశం"}}'::jsonb),
    ('country', 'us', '{"hi": {"label": "संयुक्त राज्य अमेरिका"}, "te": {"label": "అమెరికా సంయుక్త రాష్ట్రాలు"}}'::jsonb),
    ('country', 'gb', '{"hi": {"label": "यूनाइटेड किंगडम"}, "te": {"label": "యునైటెడ్ కింగ్‌డమ్"}}'::jsonb),
    ('country', 'de', '{"hi": {"label": "जर्मनी"}, "te": {"label": "జర్మనీ"}}'::jsonb),
    ('country', 'fr', '{"hi": {"label": "फ़्रांस"}, "te": {"label": "ఫ్రాన్స్"}}'::jsonb),
    ('country', 'au', '{"hi": {"label": "ऑस्ट्रेलिया"}, "te": {"label": "ఆస్ట్రేలియా"}}'::jsonb),
    ('country', 'ca', '{"hi": {"label": "कनाडा"}, "te": {"label": "కెనడా"}}'::jsonb),
    ('country', 'jp', '{"hi": {"label": "जापान"}, "te": {"label": "జపాన్"}}'::jsonb),
    ('country', 'sg', '{"hi": {"label": "सिंगापुर"}, "te": {"label": "సింగపూర్"}}'::jsonb),
    ('country', 'ae', '{"hi": {"label": "संयुक्त अरब अमीरात"}, "te": {"label": "యూఏఈ"}}'::jsonb),
    ('country', 'it', '{"hi": {"label": "इटली"}, "te": {"label": "ఇటలీ"}}'::jsonb),
    ('country', 'es', '{"hi": {"label": "स्पेन"}, "te": {"label": "స్పెయిన్"}}'::jsonb),
    ('country', 'br', '{"hi": {"label": "ब्राज़ील"}, "te": {"label": "బ్రెజిల్"}}'::jsonb),
    ('country', 'cn', '{"hi": {"label": "चीन"}, "te": {"label": "చైనా"}}'::jsonb),
    ('country', 'kr', '{"hi": {"label": "दक्षिण कोरिया"}, "te": {"label": "దక్షిణ కొరియా"}}'::jsonb),
    ('country', 'nl', '{"hi": {"label": "नीदरलैंड्स"}, "te": {"label": "నెదర్లాండ్స్"}}'::jsonb),
    ('country', 'se', '{"hi": {"label": "स्वीडन"}, "te": {"label": "స్వీడన్"}}'::jsonb),
    ('experience', 'under_1_year', '{"hi": {"label": "1 साल से कम"}, "te": {"label": "1 సంవత్సరం కంటే తక్కువ"}}'::jsonb),
    ('experience', 'one_to_three_years', '{"hi": {"label": "1 – 3 साल"}, "te": {"label": "1 – 3 సంవత్సరాలు"}}'::jsonb),
    ('experience', 'three_to_five_years', '{"hi": {"label": "3 – 5 साल"}, "te": {"label": "3 – 5 సంవత్సరాలు"}}'::jsonb),
    ('experience', 'five_plus_years', '{"hi": {"label": "5+ साल"}, "te": {"label": "5+ సంవత్సరాలు"}}'::jsonb),
    ('gender', 'male', '{"hi": {"label": "पुरुष"}, "te": {"label": "పురుషుడు"}}'::jsonb),
    ('gender', 'female', '{"hi": {"label": "महिला"}, "te": {"label": "స్త్రీ"}}'::jsonb),
    ('gender', 'other', '{"hi": {"label": "अन्य"}, "te": {"label": "ఇతర"}}'::jsonb),
    ('gender', 'prefer_not_to_say', '{"hi": {"label": "बताना नहीं चाहते"}, "te": {"label": "చెప్పడానికి ఇష్టం లేదు"}}'::jsonb),
    ('interest', 'beaches', '{"hi": {"label": "समुद्र तट"}, "te": {"label": "బీచ్‌లు"}}'::jsonb),
    ('interest', 'culture', '{"hi": {"label": "इतिहास और संस्कृति"}, "te": {"label": "చరిత్ర & సంస్కృతి"}}'::jsonb),
    ('interest', 'heritage', '{"hi": {"label": "विरासत"}, "te": {"label": "వారసత్వ ప్రదేశాలు"}}'::jsonb),
    ('interest', 'food', '{"hi": {"label": "खान-पान"}, "te": {"label": "ఆహారం & వంటకాలు"}}'::jsonb),
    ('interest', 'street_food', '{"hi": {"label": "स्ट्रीट फ़ूड"}, "te": {"label": "వీధి ఆహారం"}}'::jsonb),
    ('interest', 'adventure', '{"hi": {"label": "रोमांच"}, "te": {"label": "సాహసం"}}'::jsonb),
    ('interest', 'nature', '{"hi": {"label": "प्रकृति और ट्रेकिंग"}, "te": {"label": "ప్రకృతి & ట్రెక్కింగ్"}}'::jsonb),
    ('interest', 'photography', '{"hi": {"label": "फ़ोटोग्राफ़ी"}, "te": {"label": "ఫోటోగ్రఫీ"}}'::jsonb),
    ('interest', 'nightlife', '{"hi": {"label": "नाइटलाइफ़"}, "te": {"label": "నైట్‌లైఫ్"}}'::jsonb),
    ('interest', 'shopping', '{"hi": {"label": "ख़रीदारी"}, "te": {"label": "షాపింగ్"}}'::jsonb),
    ('interest', 'art_museums', '{"hi": {"label": "कला और संग्रहालय"}, "te": {"label": "కళలు & మ్యూజియంలు"}}'::jsonb),
    ('interest', 'yoga_wellness', '{"hi": {"label": "योग और वेलनेस"}, "te": {"label": "యోగా & వెల్‌నెస్"}}'::jsonb),
    ('language', 'en', '{"hi": {"label": "अंग्रेज़ी"}, "te": {"label": "ఇంగ్లీష్"}}'::jsonb),
    ('language', 'hi', '{"hi": {"label": "हिंदी"}, "te": {"label": "హిందీ"}}'::jsonb),
    ('language', 'te', '{"hi": {"label": "तेलुगु"}, "te": {"label": "తెలుగు"}}'::jsonb),
    ('language', 'ta', '{"hi": {"label": "तमिल"}, "te": {"label": "తమిళం"}}'::jsonb),
    ('language', 'kn', '{"hi": {"label": "कन्नड़"}, "te": {"label": "కన్నడ"}}'::jsonb),
    ('language', 'ml', '{"hi": {"label": "मलयालम"}, "te": {"label": "మలయాళం"}}'::jsonb),
    ('language', 'mr', '{"hi": {"label": "मराठी"}, "te": {"label": "మరాఠీ"}}'::jsonb),
    ('language', 'bn', '{"hi": {"label": "बांग्ला"}, "te": {"label": "బెంగాలీ"}}'::jsonb),
    ('language', 'gu', '{"hi": {"label": "गुजराती"}, "te": {"label": "గుజరాతీ"}}'::jsonb),
    ('language', 'pa', '{"hi": {"label": "पंजाबी"}, "te": {"label": "పంజాబీ"}}'::jsonb),
    ('language', 'es', '{"hi": {"label": "स्पैनिश"}, "te": {"label": "స్పానిష్"}}'::jsonb),
    ('language', 'fr', '{"hi": {"label": "फ़्रेंच"}, "te": {"label": "ఫ్రెంచ్"}}'::jsonb),
    ('language', 'de', '{"hi": {"label": "जर्मन"}, "te": {"label": "జర్మన్"}}'::jsonb),
    ('language', 'ja', '{"hi": {"label": "जापानी"}, "te": {"label": "జపనీస్"}}'::jsonb),
    ('language', 'zh', '{"hi": {"label": "मंदारिन"}, "te": {"label": "మాండరిన్"}}'::jsonb),
    ('language', 'ar', '{"hi": {"label": "अरबी"}, "te": {"label": "అరబిక్"}}'::jsonb),
    ('language', 'ko', '{"hi": {"label": "कोरियाई"}, "te": {"label": "కొరియన్"}}'::jsonb),
    ('purpose', 'leisure', '{"hi": {"label": "घूमना-फिरना / पर्यटन"}, "te": {"label": "విహారం / పర్యాటకం"}}'::jsonb),
    ('purpose', 'business', '{"hi": {"label": "व्यापार / कॉरपोरेट"}, "te": {"label": "వ్యాపారం / కార్పొరేట్"}}'::jsonb),
    ('purpose', 'friends_family', '{"hi": {"label": "दोस्त और परिवार"}, "te": {"label": "స్నేహితులు & కుటుంబం"}}'::jsonb),
    ('purpose', 'medical', '{"hi": {"label": "चिकित्सा पर्यटन"}, "te": {"label": "వైద్య పర్యాటకం"}}'::jsonb),
    ('purpose', 'education', '{"hi": {"label": "शिक्षा"}, "te": {"label": "విద్య"}}'::jsonb),
    ('purpose', 'other', '{"hi": {"label": "अन्य उद्देश्य"}, "te": {"label": "ఇతర ఉద్దేశాలు"}}'::jsonb),
    ('stay_duration', 'few_hours', '{"hi": {"label": "कुछ घंटे"}, "te": {"label": "కొన్ని గంటలు"}}'::jsonb),
    ('stay_duration', 'half_day', '{"hi": {"label": "आधा दिन"}, "te": {"label": "అర రోజు"}}'::jsonb),
    ('stay_duration', 'one_day', '{"hi": {"label": "1 दिन"}, "te": {"label": "1 రోజు"}}'::jsonb),
    ('stay_duration', 'two_three_days', '{"hi": {"label": "2–3 दिन"}, "te": {"label": "2–3 రోజులు"}}'::jsonb),
    ('stay_duration', 'flexible', '{"hi": {"label": "अपनी पसंद से"}, "te": {"label": "మీకు నచ్చినట్లు"}}'::jsonb),
    ('trip_duration', 'one_to_three_hours', '{"hi": {"label": "1 – 3 घंटे"}, "te": {"label": "1 – 3 గంటలు"}}'::jsonb),
    ('trip_duration', 'three_to_five_hours', '{"hi": {"label": "3 – 5 घंटे"}, "te": {"label": "3 – 5 గంటలు"}}'::jsonb),
    ('trip_duration', 'half_day', '{"hi": {"label": "आधा दिन"}, "te": {"label": "అర రోజు"}}'::jsonb),
    ('trip_duration', 'full_day', '{"hi": {"label": "पूरा दिन"}, "te": {"label": "రోజంతా"}}'::jsonb)
) AS v(kind, code, t) WHERE r.kind = v.kind AND r.code = v.code;

-- Place categories.
UPDATE catalog.categories k SET i18n = v.t FROM (VALUES
    ('beach', '{"hi": {"name": "समुद्र तट"}, "te": {"name": "బీచ్‌లు"}}'::jsonb),
    ('hills', '{"hi": {"name": "पहाड़ियाँ"}, "te": {"name": "కొండలు"}}'::jsonb),
    ('viewpoint', '{"hi": {"name": "व्यू पॉइंट"}, "te": {"name": "వ్యూ పాయింట్"}}'::jsonb),
    ('heritage', '{"hi": {"name": "विरासत"}, "te": {"name": "వారసత్వం"}}'::jsonb),
    ('culture', '{"hi": {"name": "संस्कृति"}, "te": {"name": "సంస్కృతి"}}'::jsonb),
    ('nature', '{"hi": {"name": "प्रकृति"}, "te": {"name": "ప్రకృతి"}}'::jsonb),
    ('adventure', '{"hi": {"name": "रोमांच"}, "te": {"name": "సాహసం"}}'::jsonb),
    ('food', '{"hi": {"name": "खाना"}, "te": {"name": "ఆహారం"}}'::jsonb)
) AS v(slug, t) WHERE k.slug = v.slug;

-- Cities.
UPDATE catalog.cities c SET i18n = v.t FROM (VALUES
    ('hyderabad', '{"hi": {"name": "हैदराबाद", "state": "तेलंगाना"}, "te": {"name": "హైదరాబాద్", "state": "తెలంగాణ"}}'::jsonb),
    ('vijayawada', '{"hi": {"name": "विजयवाड़ा", "state": "आंध्र प्रदेश"}, "te": {"name": "విజయవాడ", "state": "ఆంధ్రప్రదేశ్"}}'::jsonb),
    ('tirupati', '{"hi": {"name": "तिरुपति", "state": "आंध्र प्रदेश"}, "te": {"name": "తిరుపతి", "state": "ఆంధ్రప్రదేశ్"}}'::jsonb),
    ('bengaluru', '{"hi": {"name": "बेंगलुरु", "state": "कर्नाटक"}, "te": {"name": "బెంగళూరు", "state": "కర్ణాటక"}}'::jsonb),
    ('chennai', '{"hi": {"name": "चेन्नई", "state": "तमिलनाडु"}, "te": {"name": "చెన్నై", "state": "తమిళనాడు"}}'::jsonb),
    ('kochi', '{"hi": {"name": "कोच्चि", "state": "केरल"}, "te": {"name": "కొచ్చి", "state": "కేరళ"}}'::jsonb),
    ('goa', '{"hi": {"name": "गोवा", "state": "गोवा"}, "te": {"name": "గోవా", "state": "గోవా"}}'::jsonb),
    ('mumbai', '{"hi": {"name": "मुंबई", "state": "महाराष्ट्र"}, "te": {"name": "ముంబై", "state": "మహారాష్ట్ర"}}'::jsonb),
    ('visakhapatnam', '{"hi": {"name": "विशाखापत्तनम", "state": "आंध्र प्रदेश"}, "te": {"name": "విశాఖపట్నం", "state": "ఆంధ్రప్రదేశ్"}}'::jsonb)
) AS v(slug, t) WHERE c.slug = v.slug;

-- +goose Down
ALTER TABLE catalog.cities DROP COLUMN IF EXISTS police_control_room;
ALTER TABLE catalog.cities DROP COLUMN IF EXISTS emergency_number;
ALTER TABLE identity.users DROP COLUMN IF EXISTS locale;
DROP INDEX IF EXISTS catalog.experiences_i18n_search_idx;
DROP INDEX IF EXISTS catalog.places_i18n_trgm;
DROP INDEX IF EXISTS catalog.places_i18n_search_idx;
ALTER TABLE catalog.experiences DROP COLUMN IF EXISTS i18n_text;
ALTER TABLE catalog.places DROP COLUMN IF EXISTS i18n_text;
ALTER TABLE profile.reference_items DROP COLUMN IF EXISTS i18n;
ALTER TABLE catalog.experiences DROP COLUMN IF EXISTS i18n;
ALTER TABLE catalog.places DROP COLUMN IF EXISTS i18n;
ALTER TABLE catalog.categories DROP COLUMN IF EXISTS i18n;
ALTER TABLE catalog.cities DROP COLUMN IF EXISTS i18n;
