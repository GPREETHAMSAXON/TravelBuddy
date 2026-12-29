-- Seed data for the launch city, taken from the Flutter app's hard-coded
-- screens (traveller home, bookings, AI assistant). Safe to run repeatedly.
--
-- Coordinates are approximate (to about 100 m) and must be checked against a
-- map before production. Ratings and review counts shown in the app are mock
-- values and are deliberately NOT seeded: real ratings come from reviews.
--
--   psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f seeds/visakhapatnam.sql

BEGIN;

INSERT INTO catalog.categories (slug, name, icon, sort_order) VALUES
    ('beach',     'Beaches',   'beach_access', 10),
    ('hills',     'Hills',     'terrain',      20),
    ('viewpoint', 'View Point','landscape',    30),
    ('heritage',  'Heritage',  'account_balance', 40),
    ('culture',   'Culture',   'theater_comedy', 50),
    ('nature',    'Nature',    'eco',          60),
    ('adventure', 'Adventure', 'kayaking',     70),
    ('food',      'Food',      'restaurant',   80)
ON CONFLICT (slug) DO UPDATE
    SET name = EXCLUDED.name, icon = EXCLUDED.icon, sort_order = EXCLUDED.sort_order;

INSERT INTO catalog.cities (slug, name, state, center, is_active) VALUES
    ('visakhapatnam', 'Visakhapatnam', 'Andhra Pradesh',
     ST_SetSRID(ST_MakePoint(83.2185, 17.6868), 4326)::geography, true)
ON CONFLICT (slug) DO UPDATE
    SET name = EXCLUDED.name, state = EXCLUDED.state, center = EXCLUDED.center, is_active = EXCLUDED.is_active;

WITH city AS (SELECT id FROM catalog.cities WHERE slug = 'visakhapatnam')
INSERT INTO catalog.places
    (city_id, slug, name, category_slug, tagline, short_description, description,
     location, image_key, price_from_paise, price_note, featured_tag, is_featured, trending_score)
SELECT city.id, v.slug, v.name, v.category, v.tagline, v.short_desc, v.description,
       ST_SetSRID(ST_MakePoint(v.lng, v.lat), 4326)::geography,
       v.image_key, v.price_from_paise, v.price_note, v.featured_tag, v.is_featured, v.trending
FROM city, (VALUES
    ('rushikonda-beach', 'Rushikonda Beach', 'beach', 'Where the ocean meets adventure',
     'Golden sand beach and water sports.',
     'Blue Flag certified beach known for surfing, kayaking and scenic coastal views.',
     83.3851, 17.7826, 'assets/images/booking_rushikonda.png', 49900::bigint, 'Activity packages',
     'ADVENTURE & WATER SPORTS', true, 100),
    ('araku-valley', 'Araku Valley', 'hills', 'Serenity in the Eastern Ghats',
     'Picturesque valley and coffee gardens.',
     'Hill station with waterfalls, coffee plantations and the Borra Caves, about 115 km from the city.',
     82.8775, 18.3273, 'assets/images/booking_araku_hq.png', 129900::bigint, 'Day trips',
     'NATURE & HILL RESORT', true, 90),
    ('kailasagiri', 'Kailasagiri', 'viewpoint', 'Above the clouds, overlooking the sea',
     'Hilltop viewpoint over the bay.',
     'Hilltop park with a ropeway and panoramic views of the coastline.',
     83.3424, 17.7493, 'assets/images/booking_kailasagiri.png', 15000::bigint, 'Ropeway and entry',
     'SCENIC PANORAMA', true, 80),
    ('yarada-beach', 'Yarada Beach', 'beach', 'Untouched beauty of the Vizag coast',
     'Secluded beach flanked by hills.',
     'Golden sands surrounded by green hills and calm turquoise water.',
     83.2700, 17.6556, 'assets/images/booking_yarada.png', 69900::bigint, 'Beachside tours',
     'GOLDEN COAST RETREAT', true, 70),
    ('dolphins-nose', 'Dolphin''s Nose', 'heritage', 'Historic beacon by the ocean',
     'Lighthouse and coastal viewpoint.',
     'Rocky headland with a lighthouse and views over the harbour and coast.',
     83.2903, 17.6766, 'assets/images/booking_dolphins_nose.png', 25000::bigint, 'Lighthouse tour',
     'HERITAGE & CLIFFS', true, 60),
    ('rk-beach', 'RK Beach', 'beach', 'The city''s favourite promenade',
     'Beach promenade and city views.',
     'Ramakrishna Beach: seafront promenade, evening street food and the submarine museum nearby.',
     83.3237, 17.7142, 'assets/images/booking_rk_beach.png', NULL::bigint, '',
     '', false, 50),
    ('ins-kursura-submarine-museum', 'INS Kursura Submarine Museum', 'heritage', 'A real submarine on the beach',
     'Historic naval submarine.',
     'Decommissioned Indian Navy submarine turned museum on RK Beach Road.',
     83.3297, 17.7180, 'assets/images/booking_submarine.png', NULL::bigint, '',
     '', false, 40),
    ('simhachalam-temple', 'Simhachalam Temple', 'culture', 'Eleventh-century temple heritage',
     'Ancient temple architecture.',
     'Sri Varaha Lakshmi Narasimha temple on Simhachalam hill.',
     83.2503, 17.7665, 'assets/images/booking_simhachalam.png', NULL::bigint, '',
     '', false, 30)
) AS v(slug, name, category, tagline, short_desc, description, lng, lat, image_key,
       price_from_paise, price_note, featured_tag, is_featured, trending)
ON CONFLICT (city_id, slug) DO UPDATE SET
    name = EXCLUDED.name, category_slug = EXCLUDED.category_slug, tagline = EXCLUDED.tagline,
    short_description = EXCLUDED.short_description, description = EXCLUDED.description,
    location = EXCLUDED.location, image_key = EXCLUDED.image_key,
    price_from_paise = EXCLUDED.price_from_paise, price_note = EXCLUDED.price_note,
    featured_tag = EXCLUDED.featured_tag, is_featured = EXCLUDED.is_featured,
    trending_score = EXCLUDED.trending_score;

WITH city AS (SELECT id FROM catalog.cities WHERE slug = 'visakhapatnam')
INSERT INTO catalog.experiences
    (city_id, slug, title, summary, duration_days, tags, price_from_paise, image_key, is_featured, sort_order)
SELECT city.id, v.slug, v.title, v.summary, v.days, v.tags, v.price, v.image_key, true, v.sort_order
FROM city, (VALUES
    ('visakhapatnam-getaway', 'Visakhapatnam Getaway', 'Beaches, food and culture across the city.',
     3, ARRAY['beach', 'food', 'culture'], 699900::bigint, 'assets/images/booking_rk_beach.png', 10),
    ('araku-valley-escape', 'Araku Valley Escape', 'Waterfalls, coffee hills and caves.',
     2, ARRAY['nature', 'waterfalls', 'hills'], 499900::bigint, 'assets/images/booking_araku_hq.png', 20)
) AS v(slug, title, summary, days, tags, price, image_key, sort_order)
ON CONFLICT (city_id, slug) DO UPDATE SET
    title = EXCLUDED.title, summary = EXCLUDED.summary, duration_days = EXCLUDED.duration_days,
    tags = EXCLUDED.tags, price_from_paise = EXCLUDED.price_from_paise,
    image_key = EXCLUDED.image_key, sort_order = EXCLUDED.sort_order;

-- Experience itineraries (ordered stops).
WITH links(exp_slug, place_slug, position) AS (VALUES
    ('visakhapatnam-getaway', 'kailasagiri', 0),
    ('visakhapatnam-getaway', 'rushikonda-beach', 1),
    ('visakhapatnam-getaway', 'ins-kursura-submarine-museum', 2),
    ('visakhapatnam-getaway', 'rk-beach', 3),
    ('visakhapatnam-getaway', 'simhachalam-temple', 4),
    ('araku-valley-escape', 'araku-valley', 0)
)
INSERT INTO catalog.experience_places (experience_id, place_id, position)
SELECT e.id, p.id, l.position
FROM links l
JOIN catalog.experiences e ON e.slug = l.exp_slug
JOIN catalog.places p      ON p.slug = l.place_slug AND p.city_id = e.city_id
ON CONFLICT (experience_id, place_id) DO UPDATE SET position = EXCLUDED.position;

-- Typical Visakhapatnam fares for the assistant's estimates (2026). Update
-- when app-cab or meter rates change; answers always label them estimates.
WITH city AS (SELECT id FROM catalog.cities WHERE slug = 'visakhapatnam')
INSERT INTO assistant.fare_rates (city_id, vehicle, label, base_paise, base_km, per_km_paise, min_paise, night_percent, seats)
SELECT city.id, v.vehicle, v.label, v.base, v.base_km, v.per_km, v.min, v.night, v.seats
FROM city, (VALUES
    ('bike_taxi', 'Bike taxi', 2000, 2.0, 700,  2500, 0,  1),
    ('auto',      'Auto',      3000, 1.5, 1500, 3000, 50, 3),
    ('mini_cab',  'Mini cab',  6000, 2.0, 1400, 9900, 25, 4),
    ('sedan',     'Sedan',     8000, 2.0, 1700, 12900, 25, 4),
    ('suv',       'SUV',       11000, 2.0, 2200, 17900, 25, 6)
) AS v(vehicle, label, base, base_km, per_km, min, night, seats)
ON CONFLICT (city_id, vehicle) DO UPDATE SET
    label = EXCLUDED.label, base_paise = EXCLUDED.base_paise, base_km = EXCLUDED.base_km,
    per_km_paise = EXCLUDED.per_km_paise, min_paise = EXCLUDED.min_paise,
    night_percent = EXCLUDED.night_percent, seats = EXCLUDED.seats, updated_at = now();

INSERT INTO platform.feature_flags (key, enabled, description) VALUES
    ('app.real_auth',     false, 'Phase 1: app uses the real auth API instead of shortcut logins'),
    ('app.real_profiles', false, 'Phase 2: onboarding screens save to the API'),
    ('app.real_catalog',  false, 'Phase 4: home screen reads places and experiences from the API'),
    ('app.real_assistant', false, 'Phase 8: the AI assistant answers from the API instead of canned text')
ON CONFLICT (key) DO NOTHING;

-- Hindi and Telugu (Phase 10). Names, taglines and short descriptions; the long
-- descriptions fall back to English until translated. Have a native speaker
-- review before launch. Safe to re-run.
UPDATE catalog.places p SET i18n = v.t FROM (VALUES
    ('rushikonda-beach', '{"hi": {"name": "ऋषिकोंडा बीच", "tagline": "जहाँ समुद्र और रोमांच मिलते हैं", "shortDescription": "सुनहरी रेत वाला बीच और वॉटर स्पोर्ट्स।"}, "te": {"name": "రుషికొండ బీచ్", "tagline": "సముద్రం సాహసాన్ని కలిసే చోటు", "shortDescription": "బంగారు ఇసుక తీరం, వాటర్ స్పోర్ట్స్."}}'::jsonb),
    ('araku-valley', '{"hi": {"name": "अराकू घाटी", "tagline": "पूर्वी घाट की शांति", "shortDescription": "मनोरम घाटी और कॉफ़ी बागान।"}, "te": {"name": "అరకు లోయ", "tagline": "తూర్పు కనుమల ప్రశాంతత", "shortDescription": "అందమైన లోయ, కాఫీ తోటలు."}}'::jsonb),
    ('kailasagiri', '{"hi": {"name": "कैलासगिरि", "tagline": "बादलों के ऊपर, समुद्र को निहारते हुए", "shortDescription": "खाड़ी के ऊपर पहाड़ी व्यू पॉइंट।"}, "te": {"name": "కైలాసగిరి", "tagline": "మేఘాల పైన, సముద్రాన్ని చూస్తూ", "shortDescription": "బంగాళాఖాతంపై కొండ వ్యూ పాయింట్."}}'::jsonb),
    ('yarada-beach', '{"hi": {"name": "यारडा बीच", "tagline": "विशाखापत्तनम तट की अनछुई सुंदरता", "shortDescription": "पहाड़ियों से घिरा एकांत बीच।"}, "te": {"name": "యారాడ బీచ్", "tagline": "విశాఖ తీరంలో చెడని అందం", "shortDescription": "కొండల మధ్య ఏకాంత బీచ్."}}'::jsonb),
    ('dolphins-nose', '{"hi": {"name": "डॉल्फ़िन्स नोज़", "tagline": "समुद्र किनारे ऐतिहासिक प्रकाश स्तंभ", "shortDescription": "लाइटहाउस और तटीय व्यू पॉइंट।"}, "te": {"name": "డాల్ఫిన్స్ నోస్", "tagline": "సముద్రం పక్కన చారిత్రక దీపస్తంభం", "shortDescription": "లైట్‌హౌస్, తీర వ్యూ పాయింట్."}}'::jsonb),
    ('rk-beach', '{"hi": {"name": "आरके बीच", "tagline": "शहर का पसंदीदा समुद्री किनारा", "shortDescription": "बीच प्रोमेनेड और शहर के नज़ारे।"}, "te": {"name": "ఆర్‌కే బీచ్", "tagline": "నగరానికి ఇష్టమైన తీర నడకదారి", "shortDescription": "బీచ్ రోడ్డు, నగర దృశ్యాలు."}}'::jsonb),
    ('ins-kursura-submarine-museum', '{"hi": {"name": "आईएनएस कुरसुरा पनडुब्बी संग्रहालय", "tagline": "बीच पर एक असली पनडुब्बी", "shortDescription": "ऐतिहासिक नौसैनिक पनडुब्बी।"}, "te": {"name": "ఐఎన్ఎస్ కుర్సుర సబ్‌మెరైన్ మ్యూజియం", "tagline": "బీచ్‌లో నిజమైన జలాంతర్గామి", "shortDescription": "చారిత్రక నౌకాదళ జలాంతర్గామి."}}'::jsonb),
    ('simhachalam-temple', '{"hi": {"name": "सिंहाचलम मंदिर", "tagline": "ग्यारहवीं सदी की मंदिर विरासत", "shortDescription": "प्राचीन मंदिर वास्तुकला।"}, "te": {"name": "సింహాచలం ఆలయం", "tagline": "పదకొండో శతాబ్దపు ఆలయ వారసత్వం", "shortDescription": "ప్రాచీన ఆలయ నిర్మాణ శైలి."}}'::jsonb)
) AS v(slug, t), catalog.cities c
WHERE p.slug = v.slug AND p.city_id = c.id AND c.slug = 'visakhapatnam';

UPDATE catalog.experiences e SET i18n = v.t FROM (VALUES
    ('visakhapatnam-getaway', '{"hi": {"title": "विशाखापत्तनम गेटअवे", "summary": "पूरे शहर में बीच, खाना और संस्कृति।"}, "te": {"title": "విశాఖపట్నం విహారం", "summary": "నగరమంతా బీచ్‌లు, ఆహారం, సంస్కృతి."}}'::jsonb),
    ('araku-valley-escape', '{"hi": {"title": "अराकू घाटी की सैर", "summary": "झरने, कॉफ़ी की पहाड़ियाँ और गुफाएँ।"}, "te": {"title": "అరకు లోయ విహారం", "summary": "జలపాతాలు, కాఫీ కొండలు, గుహలు."}}'::jsonb)
) AS v(slug, t), catalog.cities c
WHERE e.slug = v.slug AND e.city_id = c.id AND c.slug = 'visakhapatnam';

COMMIT;
