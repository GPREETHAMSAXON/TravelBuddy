-- Launch-volume data for load tests and slow-query work (Phase 9).
--
-- Roughly a year of Visakhapatnam at 10x the launch forecast:
--   20,000 users (400 verified buddies), 100,000 bookings, 100,000
--   conversations, ~500,000 chat messages, ~400,000 notifications,
--   ~20,000 assistant sessions with ~100,000 messages, ledger postings.
--
-- Every account is loadtest-NNNNN@loadtest.travelbuddy.test with the password
-- LoadTest-Only-2026! (k6 logs in with these). Buddies are 00001-00400.
--
-- NEVER run this against production. It refuses unless you pass
-- -v confirm=not-production, and refuses again if loadtest users exist.
--
--   psql "$DATABASE_URL" -v confirm=not-production -f scripts/loadtest/volume.sql
--   (about 1-3 minutes on a laptop; remove with volume_remove.sql)
\set ON_ERROR_STOP on
\if :{?confirm}
\else
  \echo 'refusing: pass -v confirm=not-production'
  \quit
\endif
SELECT :'confirm' = 'not-production' AS ok \gset
\if :ok
\else
  \echo 'refusing: confirm must be not-production'
  \quit
\endif

BEGIN;
SET LOCAL synchronous_commit = off;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM identity.users WHERE email LIKE 'loadtest-%@loadtest.travelbuddy.test') THEN
    RAISE EXCEPTION 'load-test users already exist; run volume_remove.sql first';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM catalog.cities WHERE slug = 'visakhapatnam') THEN
    RAISE EXCEPTION 'seed the catalog first (make seed)';
  END IF;
END $$;

CREATE TEMP TABLE lt_city AS SELECT id FROM catalog.cities WHERE slug = 'visakhapatnam';

-- 6-char booking references in a range the app never issues ("Z" + 5 base-36 digits).
CREATE FUNCTION pg_temp.lt_ref(n bigint) RETURNS text LANGUAGE sql IMMUTABLE AS $f$
  SELECT 'TB-Z' || string_agg(substr('0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ', (n / (36 ^ p)::bigint % 36)::int + 1, 1), '' ORDER BY p DESC)
  FROM generate_series(0, 4) p
$f$;

-- Users -------------------------------------------------------------------
CREATE TEMP TABLE lt_users AS
SELECT n, uuidv7() AS id, n <= 400 AS is_buddy
FROM generate_series(1, 20000) n;
CREATE INDEX ON lt_users (n);

INSERT INTO identity.users (id, display_name, email, email_verified_at, password_hash, roles, last_login_at, created_at)
SELECT id,
       (ARRAY['Aarav','Diya','Kiran','Meera','Ravi','Sita','Arjun','Lakshmi','Vikram','Anjali'])[1 + n % 10]
         || ' ' || (ARRAY['Rao','Reddy','Naidu','Varma','Sharma','Iyer','Das','Patel'])[1 + n % 8],
       format('loadtest-%s@loadtest.travelbuddy.test', lpad(n::text, 5, '0')),
       now() - interval '300 days',
       '$argon2id$v=19$m=19456,t=2,p=1$6bb7i8JfBA0OOfQ3W5YjlA$IKPtknWLBZIftE+vd3ImLQgKcaYxCCtK4zXZqgL7nvM',
       CASE WHEN is_buddy THEN ARRAY['traveller','buddy'] ELSE ARRAY['traveller'] END,
       now() - (n % 30) * interval '1 day',
       now() - interval '300 days' + (n % 250) * interval '1 day'
FROM lt_users;

INSERT INTO profile.travellers (user_id, nationality, interests, trip_purpose)
SELECT id, CASE WHEN n % 5 = 0 THEN 'GB' ELSE 'IN' END, ARRAY['beaches','food'], 'leisure'
FROM lt_users;

INSERT INTO profile.buddies (user_id, city_id, date_of_birth, gender, background, experience, about,
                             languages, interests, areas, hourly_rate_paise)
SELECT u.id, c.id, date '1995-01-01' + (n % 3000),
       CASE WHEN n % 2 = 0 THEN 'female' ELSE 'male' END,
       (ARRAY['student','professional','local_guide'])[1 + n % 3],
       (ARRAY['new','one_to_three_years','three_plus_years'])[1 + n % 3],
       'Local guide who loves Vizag beaches, food streets and hill views.',
       ARRAY['en','te'] || CASE WHEN n % 3 = 0 THEN ARRAY['hi'] ELSE ARRAY[]::text[] END,
       ARRAY['beaches','food','history'],
       CASE n % 3 WHEN 0 THEN ARRAY['RK Beach','Siripuram'] WHEN 1 THEN ARRAY['Rushikonda','MVP Colony']
                  ELSE ARRAY['Kailasagiri','Beach Road'] END,
       30000 + (n % 20) * 5000
FROM lt_users u, lt_city c WHERE is_buddy;

INSERT INTO verification.badges (user_id, badge, granted_at, expires_at)
SELECT id, 'verified_buddy', now() - interval '200 days', now() + interval '165 days' FROM lt_users WHERE is_buddy;

INSERT INTO availability.weekly_slots (buddy_id, weekday, start_minute, end_minute)
SELECT u.id, d, 540, 1200 FROM lt_users u, generate_series(1, 7) d WHERE is_buddy;

-- Bookings: 250 per buddy, one per day, never overlapping -----------------
CREATE TEMP TABLE lt_bookings AS
SELECT b.n AS bn, k, uuidv7() AS id,
       (SELECT id FROM lt_users WHERE n = 401 + ((b.n * 250 + k) * 7919) % 19600) AS traveller_id,
       b.id AS buddy_id,
       date_trunc('day', now()) - interval '200 days' + k * interval '1 day' + interval '4 hours 30 minutes' AS start_at
FROM lt_users b, generate_series(0, 249) k
WHERE b.is_buddy;

INSERT INTO booking.bookings (id, reference, traveller_id, buddy_id, city_id, start_at, end_at, trip_duration,
                              party_size, hourly_rate_paise, base_paise, party_surcharge_paise, total_paise,
                              status, expires_at, idempotency_key, accepted_at, confirmed_at, completed_at,
                              created_at, updated_at, cancelled_by, cancel_reason)
SELECT lb.id, pg_temp.lt_ref(lb.bn * 250 + lb.k), lb.traveller_id, lb.buddy_id, c.id,
       lb.start_at, lb.start_at + interval '3 hours', 'one_to_three_hours',
       1 + (lb.k % 3), 40000, 120000, (lb.k % 3) * 20000, 120000 + (lb.k % 3) * 20000,
       st.status, lb.start_at - interval '1 day', 'loadtest-' || lb.id,
       CASE WHEN st.status IN ('confirmed','completed') THEN lb.start_at - interval '5 days' END,
       CASE WHEN st.status IN ('confirmed','completed') THEN lb.start_at - interval '5 days' END,
       CASE WHEN st.status = 'completed' THEN lb.start_at + interval '3 hours' END,
       lb.start_at - interval '6 days', lb.start_at,
       CASE WHEN st.status = 'cancelled' THEN 'traveller' END,
       CASE WHEN st.status = 'cancelled' THEN 'change_of_plans' END
FROM lt_bookings lb, lt_city c,
LATERAL (SELECT CASE
          WHEN lb.start_at < now() - interval '1 day' THEN CASE WHEN lb.k % 10 = 0 THEN 'cancelled' ELSE 'completed' END
          WHEN lb.k % 4 = 0 THEN 'requested'
          ELSE 'confirmed' END AS status) st;

INSERT INTO booking.events (booking_id, occurred_at, actor, to_status)
SELECT id, created_at, 'traveller', 'requested' FROM booking.bookings WHERE reference LIKE 'TB-Z%';
INSERT INTO booking.events (booking_id, occurred_at, actor, from_status, to_status)
SELECT id, updated_at, 'system', 'requested', status FROM booking.bookings
WHERE reference LIKE 'TB-Z%' AND status <> 'requested';

-- Chat --------------------------------------------------------------------
INSERT INTO messaging.conversations (id, booking_id, traveller_id, buddy_id, created_at, last_message_at)
SELECT uuidv7(), id, traveller_id, buddy_id, created_at, created_at + interval '2 days'
FROM booking.bookings WHERE reference LIKE 'TB-Z%';

INSERT INTO messaging.messages (conversation_id, sender_id, body, created_at)
SELECT cv.id, CASE WHEN m % 2 = 0 THEN cv.traveller_id ELSE cv.buddy_id END,
       (ARRAY['Hi! Looking forward to the trip.','Where should we meet?','Near the RK Beach entrance at 10?',
              'Perfect, see you there.','Running 5 minutes late.'])[m],
       cv.created_at + m * interval '9 hours'
FROM messaging.conversations cv
JOIN booking.bookings b ON b.id = cv.booking_id AND b.reference LIKE 'TB-Z%',
generate_series(1, 5) m;

INSERT INTO messaging.reads (conversation_id, user_id, last_read_id, read_at)
SELECT cv.id, cv.traveller_id, (SELECT id FROM messaging.messages WHERE conversation_id = cv.id ORDER BY id DESC LIMIT 1), cv.last_message_at
FROM messaging.conversations cv
JOIN booking.bookings b ON b.id = cv.booking_id AND b.reference LIKE 'TB-Z%' AND b.status = 'completed';

-- Notifications: four per booking for the traveller, half of them read -----
INSERT INTO platform.notifications (user_id, kind, title, body, data, created_at, read_at)
SELECT b.traveller_id, (ARRAY['booking.requested','booking.confirmed','chat.message','booking.completed'])[k],
       'Booking update', 'Your trip ' || b.reference || ' was updated.',
       jsonb_build_object('bookingId', b.id), b.created_at + k * interval '1 hour',
       CASE WHEN b.status = 'completed' OR k <= 2 THEN b.created_at + interval '1 day' END
FROM booking.bookings b, generate_series(1, 4) k WHERE b.reference LIKE 'TB-Z%';

-- Ledger: the real capture -> release -> settled journals per completed booking
CREATE TEMP TABLE lt_journal AS
SELECT b.id AS booking_id, b.buddy_id, b.total_paise AS total, b.total_paise * 15 / 100 AS fee,
       b.total_paise - b.total_paise * 15 / 100 AS net, b.completed_at AS at,
       uuidv7() AS cap, uuidv7() AS rel, uuidv7() AS set
FROM booking.bookings b WHERE b.reference LIKE 'TB-Z%' AND b.status = 'completed';
INSERT INTO payment.journal (id, booking_id, kind, ref, created_at)
SELECT cap, booking_id, 'payment_captured', 'pay_lt_' || booking_id, at - interval '5 days' FROM lt_journal
UNION ALL SELECT rel, booking_id, 'release', 'rel_lt_' || booking_id, at + interval '1 day' FROM lt_journal
UNION ALL SELECT set, booking_id, 'settled', 'trf_lt_' || booking_id, at + interval '3 days' FROM lt_journal;
INSERT INTO payment.postings (journal_id, account, user_id, debit_paise, credit_paise)
SELECT cap, 'gateway', NULL::uuid, total, 0 FROM lt_journal
UNION ALL SELECT cap, 'commission', NULL, 0, fee FROM lt_journal
UNION ALL SELECT cap, 'buddy_held', buddy_id, 0, net FROM lt_journal
UNION ALL SELECT rel, 'buddy_held', buddy_id, net, 0 FROM lt_journal
UNION ALL SELECT rel, 'buddy_released', buddy_id, 0, net FROM lt_journal
UNION ALL SELECT set, 'buddy_released', buddy_id, net, 0 FROM lt_journal
UNION ALL SELECT set, 'gateway', NULL, 0, net FROM lt_journal;

-- Ratings -------------------------------------------------------------------
INSERT INTO review.ratings (user_id, role, average, count)
SELECT id, 'buddy', 3.8 + (n % 12) / 10.0, 20 + n % 100 FROM lt_users WHERE is_buddy;

-- Assistant -----------------------------------------------------------------
CREATE TEMP TABLE lt_asessions AS
SELECT uuidv7() AS id, u.id AS user_id, now() - (u.n % 200) * interval '1 day' AS at
FROM lt_users u WHERE u.n > 400 LIMIT 20000;
INSERT INTO assistant.sessions (id, user_id, city_id, title, created_at, last_message_at)
SELECT s.id, s.user_id, c.id, 'Trip ideas', s.at, s.at + interval '10 minutes' FROM lt_asessions s, lt_city c;
INSERT INTO assistant.messages (session_id, user_id, role, content, status, created_at)
SELECT s.id, s.user_id, CASE WHEN m % 2 = 1 THEN 'user' ELSE 'assistant' END,
       CASE WHEN m % 2 = 1 THEN 'What should I see near RK Beach?' ELSE 'Try Kailasagiri at sunset.' END,
       'complete', s.at + m * interval '1 minute'
FROM lt_asessions s, generate_series(1, 5) m;

COMMIT;
ANALYZE;

SELECT 'users' AS what, count(*) FROM identity.users WHERE email LIKE 'loadtest-%'
UNION ALL SELECT 'bookings', count(*) FROM booking.bookings WHERE reference LIKE 'TB-Z%'
UNION ALL SELECT 'messages', count(*) FROM messaging.messages
UNION ALL SELECT 'notifications', count(*) FROM platform.notifications
UNION ALL SELECT 'assistant messages', count(*) FROM assistant.messages;
