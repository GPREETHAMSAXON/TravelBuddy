-- Removes everything volume.sql created, plus anything the load test wrote
-- as those users. Same guard: -v confirm=not-production.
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
CREATE TEMP TABLE lt_u AS
SELECT id FROM identity.users WHERE email LIKE 'loadtest-%@loadtest.travelbuddy.test';
CREATE TEMP TABLE lt_b AS
SELECT id FROM booking.bookings WHERE traveller_id IN (SELECT id FROM lt_u) OR buddy_id IN (SELECT id FROM lt_u);

-- The ledger and booking history are append-only for the app; lift that only inside this
-- transaction, only for load-test rows (ALTER TABLE takes a lock, so nothing
-- else writes those tables while this runs).
ALTER TABLE payment.postings DISABLE TRIGGER postings_append_only;
ALTER TABLE payment.journal DISABLE TRIGGER journal_append_only;
DELETE FROM payment.postings WHERE journal_id IN (SELECT id FROM payment.journal WHERE booking_id IN (SELECT id FROM lt_b));
DELETE FROM payment.journal WHERE booking_id IN (SELECT id FROM lt_b);
ALTER TABLE payment.postings ENABLE TRIGGER postings_append_only;
ALTER TABLE payment.journal ENABLE TRIGGER journal_append_only;
DELETE FROM messaging.reads WHERE conversation_id IN (SELECT id FROM messaging.conversations WHERE booking_id IN (SELECT id FROM lt_b));
DELETE FROM messaging.messages WHERE conversation_id IN (SELECT id FROM messaging.conversations WHERE booking_id IN (SELECT id FROM lt_b));
DELETE FROM messaging.conversations WHERE booking_id IN (SELECT id FROM lt_b);
ALTER TABLE booking.events DISABLE TRIGGER booking_events_append_only;
DELETE FROM booking.events WHERE booking_id IN (SELECT id FROM lt_b);
ALTER TABLE booking.events ENABLE TRIGGER booking_events_append_only;
DELETE FROM booking.bookings WHERE id IN (SELECT id FROM lt_b);
DELETE FROM identity.users WHERE id IN (SELECT id FROM lt_u);
COMMIT;
\echo 'load-test data removed'
