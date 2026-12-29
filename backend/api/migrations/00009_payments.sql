-- Phase 6: payments, buddy earnings and reviews.

-- +goose Up

-- An accepted booking must be paid by this time, or it expires.
ALTER TABLE booking.bookings ADD COLUMN payment_due_at timestamptz;
CREATE INDEX bookings_payment_due_idx ON booking.bookings (payment_due_at) WHERE status = 'accepted';
CREATE INDEX bookings_no_show_idx ON booking.bookings (end_at) WHERE status = 'confirmed';

-- A buddy's Razorpay Route linked account (where their earnings settle).
-- Only the last 4 digits of the bank account are kept.
CREATE TABLE payment.payout_accounts (
    user_id             uuid        PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    provider_account_id text        NOT NULL UNIQUE,
    beneficiary_name    text        NOT NULL,
    account_last4       text        NOT NULL CHECK (account_last4 ~ '^[0-9A-Za-z]{2,4}$'),
    ifsc                text        NOT NULL CHECK (ifsc ~ '^[A-Z]{4}0[A-Z0-9]{6}$'),
    status              text        NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

-- One Razorpay order per payment attempt.
CREATE TABLE payment.orders (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    booking_id        uuid        NOT NULL REFERENCES booking.bookings (id),
    provider_order_id text        NOT NULL UNIQUE,
    amount_paise      bigint      NOT NULL CHECK (amount_paise > 0),
    currency          char(3)     NOT NULL DEFAULT 'INR',
    status            text        NOT NULL DEFAULT 'created' CHECK (status IN ('created', 'paid', 'abandoned')),
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX orders_one_open_idx ON payment.orders (booking_id) WHERE status = 'created';
CREATE UNIQUE INDEX orders_one_paid_idx ON payment.orders (booking_id) WHERE status = 'paid';

CREATE TABLE payment.payments (
    id                  uuid        PRIMARY KEY DEFAULT uuidv7(),
    booking_id          uuid        NOT NULL REFERENCES booking.bookings (id),
    order_id            uuid        NOT NULL REFERENCES payment.orders (id),
    provider_payment_id text        NOT NULL UNIQUE,
    amount_paise        bigint      NOT NULL CHECK (amount_paise > 0),
    commission_paise    bigint      NOT NULL CHECK (commission_paise >= 0),
    method              text        NOT NULL DEFAULT '',
    fee_paise           bigint,     -- gateway fee incl. tax, learnt from Razorpay
    refunded_paise      bigint      NOT NULL DEFAULT 0 CHECK (refunded_paise >= 0),
    captured_at         timestamptz NOT NULL,
    -- A second payment for the same trip (two checkout attempts both went
    -- through): kept apart and refunded in full.
    stray               boolean     NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (refunded_paise <= amount_paise)
);
CREATE UNIQUE INDEX payments_one_per_booking_idx ON payment.payments (booking_id) WHERE NOT stray;

-- The buddy's share, sent to their linked account and held until release.
--   awaiting_account: no linked account yet; created when they add one
--   to_create -> held -> released (-> settled to their bank)
CREATE TABLE payment.transfers (
    id                   uuid        PRIMARY KEY DEFAULT uuidv7(),
    payment_id           uuid        NOT NULL UNIQUE REFERENCES payment.payments (id),
    booking_id           uuid        NOT NULL UNIQUE REFERENCES booking.bookings (id),
    buddy_id             uuid        NOT NULL REFERENCES identity.users (id),
    provider_transfer_id text        UNIQUE,
    amount_paise         bigint      NOT NULL CHECK (amount_paise >= 0),
    reversed_paise       bigint      NOT NULL DEFAULT 0 CHECK (reversed_paise >= 0),
    reverse_pending      bigint      NOT NULL DEFAULT 0 CHECK (reverse_pending >= 0),
    status               text        NOT NULL CHECK (status IN ('awaiting_account', 'to_create', 'held', 'released', 'settled', 'reversed')),
    release_at           timestamptz,      -- set when the trip completes
    released_at          timestamptz,
    settled_at           timestamptz,
    last_error           text,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CHECK (reversed_paise + reverse_pending <= amount_paise)
);
CREATE INDEX transfers_buddy_idx ON payment.transfers (buddy_id, created_at DESC);
CREATE INDEX transfers_work_idx ON payment.transfers (status) WHERE status IN ('to_create', 'held', 'released') OR reverse_pending > 0;
CREATE TRIGGER transfers_updated_at BEFORE UPDATE ON payment.transfers
    FOR EACH ROW EXECUTE FUNCTION platform.set_updated_at();

CREATE TABLE payment.refunds (
    id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    payment_id         uuid        NOT NULL REFERENCES payment.payments (id),
    booking_id         uuid        NOT NULL REFERENCES booking.bookings (id),
    provider_refund_id text        UNIQUE,
    amount_paise       bigint      NOT NULL CHECK (amount_paise > 0),
    reason             text        NOT NULL,
    status             text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'initiated', 'processed', 'failed')),
    last_error         text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    processed_at       timestamptz
);
CREATE INDEX refunds_work_idx ON payment.refunds (status) WHERE status IN ('pending', 'initiated');

-- Webhook deliveries, recorded in the same transaction as their effect,
-- so a redelivered event is ignored.
CREATE TABLE payment.webhook_events (
    event_id    text        PRIMARY KEY,
    event       text        NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now()
);

-- Double-entry ledger. Each journal entry's postings balance (checked at
-- commit). Accounts:
--   gateway             asset: money held at Razorpay (ours and buddies')
--   buddy_held          liability per buddy: earned, held until release
--   buddy_released      liability per buddy: released, awaiting settlement
--   commission          income: the platform's share
--   gateway_fees        expense: Razorpay's fee and its GST
--   refund_due          liability: money received that must go back (a stray payment)
CREATE TABLE payment.journal (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    booking_id uuid        REFERENCES booking.bookings (id),
    kind       text        NOT NULL,     -- payment_captured, refund, release, settled, gateway_fee
    ref        text        NOT NULL,     -- provider ID or our row ID
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, ref)                   -- each money event is booked once
);
CREATE TABLE payment.postings (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    journal_id   uuid        NOT NULL REFERENCES payment.journal (id),
    account      text        NOT NULL CHECK (account IN ('gateway', 'buddy_held', 'buddy_released', 'commission', 'gateway_fees', 'refund_due')),
    user_id      uuid        REFERENCES identity.users (id),
    debit_paise  bigint      NOT NULL DEFAULT 0 CHECK (debit_paise >= 0),
    credit_paise bigint      NOT NULL DEFAULT 0 CHECK (credit_paise >= 0),
    CHECK ((debit_paise = 0) <> (credit_paise = 0)),
    CHECK ((account IN ('buddy_held', 'buddy_released')) = (user_id IS NOT NULL))
);
CREATE INDEX postings_journal_idx ON payment.postings (journal_id);
CREATE INDEX postings_user_idx ON payment.postings (user_id, account) WHERE user_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION payment.check_balanced() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    d bigint;
    c bigint;
BEGIN
    SELECT coalesce(sum(debit_paise), 0), coalesce(sum(credit_paise), 0) INTO d, c
    FROM payment.postings WHERE journal_id = NEW.journal_id;
    IF d <> c THEN
        RAISE EXCEPTION 'ledger journal % is unbalanced: debits % <> credits %', NEW.journal_id, d, c;
    END IF;
    RETURN NULL;
END;
$$;
CREATE FUNCTION payment.forbid_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the ledger is append-only; post a correcting entry instead';
END;
$$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER postings_balanced
    AFTER INSERT ON payment.postings DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION payment.check_balanced();
CREATE TRIGGER postings_append_only BEFORE UPDATE OR DELETE ON payment.postings
    FOR EACH ROW EXECUTE FUNCTION payment.forbid_change();
CREATE TRIGGER journal_append_only BEFORE UPDATE OR DELETE ON payment.journal
    FOR EACH ROW EXECUTE FUNCTION payment.forbid_change();

-- Daily reconciliation against Razorpay.
CREATE TABLE payment.reconciliation_runs (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    day         date        NOT NULL,
    status      text        NOT NULL CHECK (status IN ('ok', 'mismatches', 'failed')),
    checked     integer     NOT NULL DEFAULT 0,
    mismatches  jsonb       NOT NULL DEFAULT '[]'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX reconciliation_day_idx ON payment.reconciliation_runs (day DESC, created_at DESC);

-- Reviews: one per side per completed trip.
CREATE TABLE review.reviews (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    booking_id  uuid        NOT NULL REFERENCES booking.bookings (id) ON DELETE CASCADE,
    author_id   uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    subject_id  uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    author_role text        NOT NULL CHECK (author_role IN ('traveller', 'buddy')),
    rating      smallint    NOT NULL CHECK (rating BETWEEN 1 AND 5),
    body        text        NOT NULL DEFAULT '' CHECK (char_length(body) <= 1000),
    hidden      boolean     NOT NULL DEFAULT false,      -- moderation
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (booking_id, author_id)
);
CREATE INDEX reviews_subject_idx ON review.reviews (subject_id, author_role, created_at DESC);

-- Rating per user and the role they were reviewed in (as buddy or traveller).
CREATE TABLE review.ratings (
    user_id uuid        NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    role    text        NOT NULL CHECK (role IN ('traveller', 'buddy')),
    average numeric(3,2) NOT NULL,
    count   integer     NOT NULL,
    PRIMARY KEY (user_id, role)
);

-- +goose Down
DROP TABLE IF EXISTS review.ratings;
DROP TABLE IF EXISTS review.reviews;
DROP TABLE IF EXISTS payment.reconciliation_runs;
DROP TABLE IF EXISTS payment.postings;
DROP TABLE IF EXISTS payment.journal;
DROP FUNCTION IF EXISTS payment.forbid_change();
DROP FUNCTION IF EXISTS payment.check_balanced();
DROP TABLE IF EXISTS payment.webhook_events;
DROP TABLE IF EXISTS payment.refunds;
DROP TABLE IF EXISTS payment.transfers;
DROP TABLE IF EXISTS payment.payments;
DROP TABLE IF EXISTS payment.orders;
DROP TABLE IF EXISTS payment.payout_accounts;
DROP INDEX IF EXISTS booking.bookings_no_show_idx;
DROP INDEX IF EXISTS booking.bookings_payment_due_idx;
ALTER TABLE booking.bookings DROP COLUMN IF EXISTS payment_due_at;
