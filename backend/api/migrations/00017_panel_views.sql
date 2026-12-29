-- +goose Up
-- Read-only views that show this backend's people, bookings and SOS
-- incidents in the shapes the admin panel (content-admin/) was built for.
-- Column names follow the panel's original Supabase views (admin_travellers,
-- admin_buddy_requests, admin_trip_bookings, admin_sos_alerts). Changes are
-- never made through these views: the panel's actions call the services.
CREATE SCHEMA panel;

CREATE VIEW panel.travellers AS
SELECT u.id::text                                   AS uid,
       u.display_name                               AS full_name,
       u.email::text                                AS email,
       u.phone_e164                                 AS phone_number,
       NULL::text                                   AS avatar_url,
       array_remove(ARRAY[
           CASE WHEN u.email IS NOT NULL THEN 'password' END,
           CASE WHEN u.phone_e164 IS NOT NULL THEN 'phone' END]
         || coalesce((SELECT array_agg(DISTINCT e.provider) FROM identity.external_identities e WHERE e.user_id = u.id), '{}'),
         NULL)                                      AS providers,
       CASE u.status WHEN 'suspended' THEN 'suspended' ELSE 'active' END AS account_status,
       u.created_at,
       u.last_login_at                              AS last_sign_in_at,
       u.email_verified_at IS NOT NULL              AS email_verified,
       t.nationality,
       t.gender,
       t.date_of_birth,
       NULL::text                                   AS supabase_user_id,
       t.interests,
       t.pref_languages                             AS languages,
       t.trip_purpose,
       t.stay_duration
FROM identity.users u
LEFT JOIN profile.travellers t ON t.user_id = u.id
WHERE 'traveller' = ANY (u.roles) AND u.status <> 'deleted';

CREATE VIEW panel.buddies AS
SELECT u.id                                         AS id,
       NULL::text                                   AS firebase_uid,
       u.display_name                               AS full_name,
       coalesce(u.email::text, '')                  AS email,
       u.phone_e164                                 AS phone_number,
       NULL::text                                   AS avatar_url,
       c.name                                       AS city,
       c.state                                      AS state,
       CASE c.country_code WHEN 'IN' THEN 'India' ELSE coalesce(c.country_code, 'India') END AS country,
       coalesce(b.areas, '{}')                      AS areas_covered,
       coalesce(b.languages, '{}')                  AS languages,
       coalesce(b.interests, '{}')                  AS interests,
       b.experience                                 AS guide_experience,
       b.about,
       CASE
           WHEN vb.revoked_at IS NULL AND vb.user_id IS NOT NULL THEN 'verified'
           WHEN lc.status = 'rejected' THEN 'rejected'
           ELSE 'pending'
       END                                          AS verification_status,
       NULL::text                                   AS verification_note,
       vb.granted_at                                AS verified_at,
       CASE u.status WHEN 'suspended' THEN 'suspended' ELSE 'active' END AS account_status,
       u.created_at,
       u.updated_at
FROM identity.users u
LEFT JOIN profile.buddies b      ON b.user_id = u.id
LEFT JOIN catalog.cities c       ON c.id = b.city_id
LEFT JOIN verification.badges vb ON vb.user_id = u.id AND vb.badge = 'verified_buddy'
LEFT JOIN LATERAL (
    SELECT vc.status FROM verification.cases vc
    WHERE vc.user_id = u.id ORDER BY vc.created_at DESC LIMIT 1
) lc ON true
WHERE 'buddy' = ANY (u.roles) AND u.status <> 'deleted';

-- Buddy bookings, as the panel's "requests".
CREATE VIEW panel.requests AS
SELECT bk.id,
       bk.reference                                 AS request_code,
       bk.traveller_id::text                        AS traveller_id,
       tu.display_name                              AS traveller_name,
       tu.email::text                               AS traveller_email,
       tu.phone_e164                                AS traveller_phone,
       bk.buddy_id,
       bu.display_name                              AS buddy_name,
       coalesce(bu.email::text, '')                 AS buddy_email,
       bu.phone_e164                                AS buddy_phone,
       bk.place_id                                  AS destination_id,
       coalesce(p.name, e.title, 'Custom trip')     AS destination_name,
       c.name                                       AS destination_city,
       coalesce(c.state, '')                        AS destination_state,
       ST_Y(coalesce(p.location, c.center)::geometry) AS latitude,
       ST_X(coalesce(p.location, c.center)::geometry) AS longitude,
       (bk.start_at AT TIME ZONE 'Asia/Kolkata')::date AS start_date,
       (bk.end_at AT TIME ZONE 'Asia/Kolkata')::date   AS end_date,
       bk.party_size::int                           AS group_size,
       nullif(bk.traveller_note, '')                AS message,
       CASE
           WHEN bk.status = 'requested' THEN 'pending'
           WHEN bk.status IN ('accepted', 'confirmed', 'in_progress', 'disputed') THEN 'accepted'
           WHEN bk.status IN ('declined', 'expired') THEN 'rejected'
           ELSE bk.status
       END                                          AS status,
       bk.status                                    AS booking_status,
       coalesce(bk.accepted_at, CASE WHEN bk.status IN ('declined') THEN bk.updated_at END) AS responded_at,
       bk.closed_at,
       bk.total_paise / 100                         AS amount,
       bk.created_at,
       bk.updated_at
FROM booking.bookings bk
JOIN identity.users tu             ON tu.id = bk.traveller_id
JOIN identity.users bu             ON bu.id = bk.buddy_id
JOIN catalog.cities c              ON c.id = bk.city_id
LEFT JOIN catalog.places p         ON p.id = bk.place_id
LEFT JOIN catalog.experiences e    ON e.id = bk.experience_id;

-- The same bookings with their payments, as the panel's "Bookings & Trips".
CREATE VIEW panel.trip_bookings AS
SELECT bk.id,
       bk.reference                                 AS booking_code,
       bk.traveller_id::text                        AS user_uid,
       tu.display_name                              AS contact_name,
       coalesce(tu.email::text, '')                 AS contact_email,
       coalesce(tu.phone_e164, '')                  AS contact_phone,
       coalesce(p.name, e.title, 'Trip with ' || bu.display_name) AS title,
       'With ' || bu.display_name || ' · ' || c.name AS subtitle,
       NULL::text                                   AS image,
       to_char(bk.start_at AT TIME ZONE 'Asia/Kolkata', 'DD Mon YYYY') AS date_label,
       (bk.start_at AT TIME ZONE 'Asia/Kolkata')::date AS start_date,
       (bk.end_at AT TIME ZONE 'Asia/Kolkata')::date   AS end_date,
       to_char(bk.start_at AT TIME ZONE 'Asia/Kolkata', 'HH12:MI AM') AS timeslot,
       bk.party_size::int                           AS adults,
       0                                            AS children,
       0                                            AS infants,
       '[]'::jsonb                                  AS travellers,
       '{}'::text[]                                 AS addons,
       bk.total_paise / 100                         AS amount,
       0                                            AS discount,
       bk.total_paise / 100                         AS total,
       NULL::text                                   AS promo_code,
       coalesce(pay.method, 'razorpay')             AS payment_method,
       CASE WHEN pay.captured_at IS NOT NULL THEN 'paid' ELSE 'not_collected' END AS payment_status,
       CASE WHEN bk.start_at > now() THEN 'upcoming' ELSE 'past' END AS timing,
       bk.status                                    AS booking_status,
       bk.created_at
FROM booking.bookings bk
JOIN identity.users tu          ON tu.id = bk.traveller_id
JOIN identity.users bu          ON bu.id = bk.buddy_id
JOIN catalog.cities c           ON c.id = bk.city_id
LEFT JOIN catalog.places p      ON p.id = bk.place_id
LEFT JOIN catalog.experiences e ON e.id = bk.experience_id
LEFT JOIN LATERAL (
    SELECT py.method, py.captured_at FROM payment.payments py
    WHERE py.booking_id = bk.id ORDER BY py.created_at DESC LIMIT 1
) pay ON true;

CREATE VIEW panel.sos_alerts AS
SELECT i.id,
       'SOS-' || upper(substr(replace(i.id::text, '-', ''), 25, 8)) AS alert_code,
       i.user_id::text                              AS user_uid,
       u.display_name                               AS person_name,
       u.email::text                                AS person_email,
       u.phone_e164                                 AS person_phone,
       (SELECT ec.name FROM safety.emergency_contacts ec WHERE ec.user_id = i.user_id ORDER BY ec.position LIMIT 1) AS emergency_contact_name,
       NULL::text                                   AS emergency_contact_phone,
       ST_Y(i.last_location::geometry)              AS latitude,
       ST_X(i.last_location::geometry)              AS longitude,
       i.last_accuracy_m                            AS accuracy_m,
       i.last_ping_at                               AS located_at,
       CASE
           WHEN i.status = 'resolved' AND i.outcome = 'false_alarm' THEN 'cancelled'
           WHEN i.status = 'resolved' THEN 'resolved'
           WHEN i.acknowledged_at IS NOT NULL THEN 'acknowledged'
           ELSE 'active'
       END                                          AS status,
       coalesce(i.resolution_note, i.escalation_note, nullif(i.note, '')) AS note,
       i.acknowledged_at,
       i.resolved_at                                AS closed_at,
       coalesce(i.last_ping_at, i.opened_at)        AS last_seen_at,
       i.opened_at                                  AS created_at
FROM safety.incidents i
JOIN identity.users u ON u.id = i.user_id;

-- +goose Down
DROP SCHEMA IF EXISTS panel CASCADE;
