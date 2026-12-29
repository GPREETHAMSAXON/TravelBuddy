package booking

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/availability"
	"travelbuddy/api/internal/matching"
	"travelbuddy/api/internal/messaging"
	"travelbuddy/api/internal/platform/db"
)

// Statuses.
const (
	StatusRequested  = "requested"
	StatusAccepted   = "accepted" // waiting for payment (Phase 6)
	StatusConfirmed  = "confirmed"
	StatusInProgress = "in_progress"
	StatusCompleted  = "completed"
	StatusDeclined   = "declined"
	StatusExpired    = "expired"
	StatusCancelled  = "cancelled"
	StatusDisputed   = "disputed"
)

// Rules.
const (
	RequestTTL         = 12 * time.Hour // the buddy has this long to answer
	MinLeadTime        = time.Hour      // earliest start after requesting
	MaxAhead           = 180 * 24 * time.Hour
	StartEarly         = 30 * time.Minute // a trip can be started this early
	AutoCompleteWait   = 12 * time.Hour   // after the planned end
	DisputeWindow      = 72 * time.Hour   // after completion
	MaxOpenRequests    = 5
	MaxPartySize       = 6
	IncludedTravellers = 2
	SurchargePercent   = 20 // each traveller beyond the included two
)

// Reason codes.
var (
	travellerCancelReasons = []string{"change_of_plans", "found_another_buddy", "booked_by_mistake", "safety_concern", "other"}
	buddyCancelReasons     = []string{"unavailable", "emergency", "safety_concern", "other"}
	declineReasons         = []string{"busy", "too_far", "party_too_large", "other"}
)

// Config tunes the engine.
type Config struct {
	// PaymentsEnabled keeps accepted bookings waiting for payment; without
	// it accepting confirms straight away (useful before payment keys exist).
	PaymentsEnabled bool
}

// Payment rules.
const (
	PaymentWindow = 6 * time.Hour // to pay after the buddy accepts
	PayBeforeTrip = time.Hour     // payment closes this long before the start
	NoShowAfter   = time.Hour     // after the planned end, an unstarted trip is a no-show
	ReleaseAfter  = DisputeWindow // buddy's share is released this long after completion
)

// Payments reacts to booking changes inside the same transaction (the
// payment module implements it).
type Payments interface {
	// OnCancelled refunds a paid booking per the cancellation policy.
	OnCancelled(ctx context.Context, tx *sql.Tx, bookingID, cancelledBy, reason string, hoursBeforeStart float64) error
	// OnCompleted schedules the release of the buddy's share.
	OnCompleted(ctx context.Context, tx *sql.Tx, bookingID string, releaseAt time.Time) error
}

// Engine runs the booking lifecycle.
type Engine struct {
	pool     *sql.DB
	buddies  Buddies
	avail    *availability.Service
	cfg      Config
	payments Payments
	clock    atomic.Pointer[func() time.Time] // swapped by tests while workers run
}

// UsePayments connects the payment module.
func (e *Engine) UsePayments(p Payments) { e.payments = p }

// PaymentsEnabled reports whether bookings wait for payment.
func (e *Engine) PaymentsEnabled() bool { return e.cfg.PaymentsEnabled }

// Now is the engine's clock (shared with the payment module).
func (e *Engine) Now() time.Time { return e.now() }

func (e *Engine) now() time.Time { return (*e.clock.Load())() }

// NewEngine wires the engine.
func NewEngine(pool *sql.DB, buddies Buddies, avail *availability.Service, cfg Config) *Engine {
	e := &Engine{pool: pool, buddies: buddies, avail: avail, cfg: cfg}
	e.SetClock(time.Now)
	return e
}

// SetClock replaces the clock (tests).
func (e *Engine) SetClock(now func() time.Time) { e.clock.Store(&now) }

// --- quote ----------------------------------------------------------------------

// Quote is the price of a trip, fixed on the booking when requested.
type Quote struct {
	HourlyRate     Money   `json:"hourlyRate"`
	Hours          float64 `json:"hours"`
	Base           Money   `json:"base"`
	PartySurcharge Money   `json:"partySurcharge"`
	Total          Money   `json:"total"`
	Note           string  `json:"note"`
}

// Money is an amount in paise.
type Money struct {
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
}

func inr(v int64) Money { return Money{v, "INR"} }

// price computes base and surcharge: rate x hours, plus 20% of that for
// each traveller beyond two.
func price(ratePaise int64, minutes, party int) (base, surcharge int64) {
	base = ratePaise * int64(minutes) / 60
	if extra := party - IncludedTravellers; extra > 0 {
		surcharge = base * int64(extra*SurchargePercent) / 100
	}
	return base, surcharge
}

func makeQuote(ratePaise int64, minutes, party int) Quote {
	base, sur := price(ratePaise, minutes, party)
	note := fmt.Sprintf("%d travellers included", IncludedTravellers)
	if party > IncludedTravellers {
		note = fmt.Sprintf("%d travellers included; +%d%% for each of the other %d", IncludedTravellers, SurchargePercent, party-IncludedTravellers)
	}
	return Quote{HourlyRate: inr(ratePaise), Hours: float64(minutes) / 60, Base: inr(base),
		PartySurcharge: inr(sur), Total: inr(base + sur), Note: note}
}

func invalidf(field, format string, a ...any) *Error {
	return invalid(field, fmt.Sprintf(format, a...))
}

// Quote prices a trip with a buddy without booking it.
func (e *Engine) Quote(ctx context.Context, buddyID, tripDuration string, party int) (Quote, error) {
	minutes, ok := matching.TripMinutes[tripDuration]
	if !ok {
		return Quote{}, invalid("tripDuration", "must be one_to_three_hours, three_to_five_hours, half_day or full_day")
	}
	if party < 1 || party > MaxPartySize {
		return Quote{}, invalidf("partySize", "must be 1 to %d", MaxPartySize)
	}
	b, err := e.buddy(ctx, buddyID)
	if err != nil {
		return Quote{}, err
	}
	return makeQuote(b.HourlyRate.AmountMinor, minutes, party), nil
}

func (e *Engine) buddy(ctx context.Context, buddyID string) (*matching.Buddy, error) {
	b, err := e.buddies.Profile(ctx, buddyID)
	var me *matching.Error
	if errors.As(err, &me) && me.Status == 404 {
		return nil, invalid("buddyId", "is not a verified buddy who can be booked")
	}
	return b, err
}

// --- request --------------------------------------------------------------------

// RequestInput is a booking request.
type RequestInput struct {
	BuddyID      string `json:"buddyId"`
	Date         string `json:"date"`
	Start        string `json:"start"`
	TripDuration string `json:"tripDuration"`
	PartySize    int    `json:"partySize"`
	PlaceID      string `json:"placeId"`
	ExperienceID string `json:"experienceId"`
	Note         string `json:"note"`
	CartItemID   string `json:"cartItemId"` // optional: remove this cart item once booked
}

const refAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // no 0/O, 1/I

func newReference() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, 6)
	for i, v := range b {
		out[i] = refAlphabet[int(v)%len(refAlphabet)]
	}
	return "TB-" + string(out)
}

func isConstraint(err error, name string) bool {
	return err != nil && strings.Contains(err.Error(), name)
}

// Request creates a booking request. Repeating a request with the same
// idempotency key returns the first booking.
func (e *Engine) Request(ctx context.Context, travellerID, idemKey string, in RequestInput) (string, bool, error) {
	if n := len(idemKey); n < 8 || n > 100 {
		return "", false, &Error{Status: 400, Code: "idempotency-key-required", Field: "Idempotency-Key",
			Detail: "send an Idempotency-Key header (8 to 100 characters, e.g. a UUID) so a retried request cannot book twice"}
	}
	var existing string
	err := e.pool.QueryRowContext(ctx, `SELECT id::text FROM booking.bookings WHERE traveller_id = $1::uuid AND idempotency_key = $2`,
		travellerID, idemKey).Scan(&existing)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}

	minutes, ok := matching.TripMinutes[in.TripDuration]
	switch {
	case in.BuddyID == "":
		return "", false, invalid("buddyId", "is required")
	case !ok:
		return "", false, invalid("tripDuration", "must be one_to_three_hours, three_to_five_hours, half_day or full_day")
	case in.PartySize == 0:
		in.PartySize = 1
	}
	if in.PartySize < 1 || in.PartySize > MaxPartySize {
		return "", false, invalidf("partySize", "must be 1 to %d", MaxPartySize)
	}
	if in.PlaceID != "" && in.ExperienceID != "" {
		return "", false, invalid("placeId", "and experienceId cannot both be set")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 1000 {
		return "", false, invalid("note", "must be at most 1000 characters")
	}
	if in.BuddyID == travellerID {
		return "", false, invalid("buddyId", "cannot be yourself")
	}
	b, err := e.buddy(ctx, in.BuddyID)
	if err != nil {
		return "", false, err
	}

	// City time zone, date and start.
	var cityID, tz string
	if err := e.pool.QueryRowContext(ctx, `SELECT id::text, timezone FROM catalog.cities WHERE slug = $1`, b.City).Scan(&cityID, &tz); err != nil {
		return "", false, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("IST", 19800)
	}
	day, err := time.Parse("2006-01-02", in.Date)
	if err != nil {
		return "", false, invalid("date", "must be YYYY-MM-DD")
	}
	clock, err := time.Parse("15:04", in.Start)
	if err != nil {
		return "", false, invalid("start", "must be HH:MM (24-hour, city time)")
	}
	startMin := clock.Hour()*60 + clock.Minute()
	start := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
	end := start.Add(time.Duration(minutes) * time.Minute)
	now := e.now()
	if start.Before(now.Add(MinLeadTime)) {
		return "", false, invalid("start", "must be at least an hour from now")
	}
	if start.After(now.Add(MaxAhead)) {
		return "", false, invalid("date", "must be within six months")
	}
	if startMin+minutes > 24*60 {
		return "", false, invalid("start", "the trip must end by midnight")
	}

	// The place or experience must be in the buddy's city.
	for _, ref := range []struct{ field, id, table string }{
		{"placeId", in.PlaceID, "catalog.places"}, {"experienceId", in.ExperienceID, "catalog.experiences"},
	} {
		if ref.id == "" {
			continue
		}
		var same bool
		err := e.pool.QueryRowContext(ctx, `SELECT city_id = $2::uuid FROM `+ref.table+` WHERE id = platform.as_uuid($1) AND is_published`, ref.id, cityID).Scan(&same)
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, &Error{Status: 404, Code: "not-found", Field: ref.field, Detail: strings.TrimSuffix(ref.field, "Id") + " not found"}
		}
		if err != nil {
			return "", false, err
		}
		if !same {
			return "", false, invalid(ref.field, "is in another city than the buddy")
		}
	}

	// The buddy must be free for the whole trip (accepted trips count).
	windows, err := e.avail.Windows(ctx, []string{in.BuddyID}, day)
	if err != nil {
		return "", false, err
	}
	fits := false
	for _, w := range windows[in.BuddyID] {
		fits = fits || w.Fits(startMin, minutes)
	}
	if !fits {
		return "", false, &Error{Status: 409, Code: "buddy-unavailable", Detail: "the buddy is not free for this whole trip; check GET /v1/buddies with the date for free times"}
	}

	quote := makeQuote(b.HourlyRate.AmountMinor, minutes, in.PartySize)
	expires := now.Add(RequestTTL)
	if expires.After(start) {
		expires = start
	}

	var id string
	err = db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		// Lock the traveller's row so two parallel requests cannot both pass
		// the checks below.
		var name string
		if err := tx.QueryRowContext(ctx, `SELECT display_name FROM identity.users WHERE id = $1::uuid FOR UPDATE`, travellerID).Scan(&name); err != nil {
			return err
		}
		var open, overlap int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FILTER (WHERE status = 'requested'),
			       count(*) FILTER (WHERE status IN ('requested', 'accepted', 'confirmed', 'in_progress')
			                        AND tstzrange(start_at, end_at) && tstzrange($2, $3))
			FROM booking.bookings WHERE traveller_id = $1::uuid`, travellerID, start, end).Scan(&open, &overlap); err != nil {
			return err
		}
		if overlap > 0 {
			return &Error{Status: 409, Code: "traveller-busy", Detail: "you already have a trip or request at this time"}
		}
		if open >= MaxOpenRequests {
			return &Error{Status: 409, Code: "too-many-requests", Detail: fmt.Sprintf("you can have at most %d unanswered requests", MaxOpenRequests)}
		}
		for attempt := 0; ; attempt++ {
			err := tx.QueryRowContext(ctx, `
				INSERT INTO booking.bookings (reference, traveller_id, buddy_id, city_id, place_id, experience_id,
				    start_at, end_at, trip_duration, party_size, traveller_note,
				    hourly_rate_paise, base_paise, party_surcharge_paise, total_paise, expires_at, idempotency_key)
				VALUES ($1, $2::uuid, $3::uuid, $4::uuid, NULLIF($5, '')::uuid, NULLIF($6, '')::uuid,
				    $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
				RETURNING id::text`,
				newReference(), travellerID, in.BuddyID, cityID, in.PlaceID, in.ExperienceID,
				start, end, in.TripDuration, in.PartySize, in.Note,
				quote.HourlyRate.AmountMinor, quote.Base.AmountMinor, quote.PartySurcharge.AmountMinor, quote.Total.AmountMinor,
				expires, idemKey).Scan(&id)
			if isConstraint(err, "bookings_reference_key") && attempt < 5 {
				continue
			}
			if isConstraint(err, "bookings_traveller_id_idempotency_key_key") {
				return errRetry
			}
			if err != nil {
				return err
			}
			break
		}
		if err := e.record(ctx, tx, id, "traveller", travellerID, "", StatusRequested, nil); err != nil {
			return err
		}
		if _, err := messaging.Open(ctx, tx, id, travellerID, in.BuddyID); err != nil {
			return err
		}
		if err := messaging.System(ctx, tx, id, fmt.Sprintf("%s sent a trip request. Contact details stay hidden until the trip is confirmed.", name)); err != nil {
			return err
		}
		if in.CartItemID != "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM booking.cart_items WHERE id = platform.as_uuid($1) AND user_id = $2::uuid`, in.CartItemID, travellerID); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, errRetry) { // a parallel retry with the same key won
		return e.Request(ctx, travellerID, idemKey, in)
	}
	return id, true, err
}

var errRetry = errors.New("retry")

// record appends an event and queues notifications, inside the transaction.
func (e *Engine) record(ctx context.Context, tx *sql.Tx, id, actor, actorID, from, to string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	d, _ := json.Marshal(detail)
	var fromArg any
	if from != "" {
		fromArg = from
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO booking.events (booking_id, actor, actor_user_id, from_status, to_status, detail)
		VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4, $5, $6::jsonb)`, id, actor, actorID, fromArg, to, string(d)); err != nil {
		return err
	}
	var payload string
	err := tx.QueryRowContext(ctx, `
		SELECT json_build_object(
		    'bookingId', b.id, 'reference', b.reference, 'from', $2::text, 'status', b.status, 'actor', $3::text,
		    'travellerId', b.traveller_id, 'buddyId', b.buddy_id,
		    'travellerName', t.display_name, 'buddyName', u.display_name,
		    'startLocal', to_char(b.start_at AT TIME ZONE c.timezone, 'FMDD Mon "at" HH24:MI'),
		    'detail', $4::jsonb)::text
		FROM booking.bookings b
		JOIN identity.users t ON t.id = b.traveller_id
		JOIN identity.users u ON u.id = b.buddy_id
		JOIN catalog.cities c ON c.id = b.city_id
		WHERE b.id = $1::uuid`, id, from, actor, string(d)).Scan(&payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO platform.outbox (topic, aggregate_type, aggregate_id, payload)
		VALUES ($1, 'booking', $2::uuid, $3::jsonb)`, "booking."+to, id, payload)
	return err
}

// --- transitions ------------------------------------------------------------------

type locked struct {
	id, status, traveller, buddy, travellerName, buddyName string
	start, end, expires                                    time.Time
	completedAt                                            sql.NullTime
}

var errBookingNotFound = &Error{Status: 404, Code: "not-found", Detail: "booking not found"}

// role returns "traveller" or "buddy" for a participant.
func (l locked) role(userID string) string {
	switch userID {
	case l.traveller:
		return "traveller"
	case l.buddy:
		return "buddy"
	}
	return ""
}

func (e *Engine) lock(ctx context.Context, tx *sql.Tx, id string) (locked, error) {
	var l locked
	err := tx.QueryRowContext(ctx, `
		SELECT b.id::text, b.status, b.traveller_id::text, b.buddy_id::text, t.display_name, u.display_name,
		       b.start_at, b.end_at, b.expires_at, b.completed_at
		FROM booking.bookings b
		JOIN identity.users t ON t.id = b.traveller_id JOIN identity.users u ON u.id = b.buddy_id
		WHERE b.id = platform.as_uuid($1) FOR UPDATE OF b`, id).
		Scan(&l.id, &l.status, &l.traveller, &l.buddy, &l.travellerName, &l.buddyName, &l.start, &l.end, &l.expires, &l.completedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return l, errBookingNotFound
	}
	return l, err
}

func conflict(code, detail string) *Error { return &Error{Status: 409, Code: code, Detail: detail} }

func wrongState(status string) *Error {
	return conflict("invalid-transition", "not possible while the booking is "+strings.ReplaceAll(status, "_", " "))
}

// move changes status and records it.
func (e *Engine) move(ctx context.Context, tx *sql.Tx, l *locked, actor, actorID, to string, set string, detail map[string]any, args ...any) error {
	q := `UPDATE booking.bookings SET status = $2` + set + ` WHERE id = $1::uuid`
	if _, err := tx.ExecContext(ctx, q, append([]any{l.id, to}, args...)...); err != nil {
		if isConstraint(err, "bookings_no_double_booking") {
			return conflict("slot-taken", "the buddy already has a trip at this time")
		}
		return err
	}
	from := l.status
	l.status = to
	return e.record(ctx, tx, l.id, actor, actorID, from, to, detail)
}

// Accept is the buddy saying yes. Overlapping requests to the same buddy
// are declined automatically, since the slot is now taken.
func (e *Engine) Accept(ctx context.Context, buddyID, id, note string) error {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 1000 {
		return invalid("note", "must be at most 1000 characters")
	}
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		// Accepts for one buddy run one at a time: each also locks the
		// overlapping requests it declines, and two accepts locking each
		// other's bookings would deadlock.
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM identity.users WHERE id = platform.as_uuid($1) FOR UPDATE`, buddyID); err != nil {
			return err
		}
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.role(buddyID) != "buddy" {
			return errBookingNotFound
		}
		if l.status != StatusRequested {
			return wrongState(l.status)
		}
		if !e.now().Before(l.expires) {
			return conflict("request-expired", "this request has expired")
		}
		if err := e.move(ctx, tx, &l, "buddy", buddyID, StatusAccepted, `, accepted_at = now(), buddy_note = CASE WHEN $3 = '' THEN buddy_note ELSE $3 END`, nil, note); err != nil {
			return err
		}
		if e.cfg.PaymentsEnabled {
			if _, err := tx.ExecContext(ctx, `UPDATE booking.bookings SET payment_due_at = $2 WHERE id = $1::uuid`, l.id, paymentDue(e.now(), l.start)); err != nil {
				return err
			}
		} else {
			if err := e.move(ctx, tx, &l, "system", "", StatusConfirmed, `, confirmed_at = now()`, map[string]any{"payment": "not_required"}); err != nil {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text FROM booking.bookings
			WHERE buddy_id = $1::uuid AND status = 'requested' AND id <> $2::uuid
			  AND tstzrange(start_at, end_at) && tstzrange($3, $4) FOR UPDATE`, l.buddy, l.id, l.start, l.end)
		if err != nil {
			return err
		}
		var clash []string
		for rows.Next() {
			var cid string
			if err := rows.Scan(&cid); err != nil {
				rows.Close()
				return err
			}
			clash = append(clash, cid)
		}
		rows.Close()
		for _, cid := range clash {
			o, err := e.lock(ctx, tx, cid)
			if err != nil {
				return err
			}
			if err := e.move(ctx, tx, &o, "system", "", StatusDeclined, `, decline_reason = 'buddy_booked', closed_at = now()`, map[string]any{"reason": "buddy_booked"}); err != nil {
				return err
			}
			if err := messaging.System(ctx, tx, cid, "This request was declined automatically: the buddy booked another trip at this time."); err != nil {
				return err
			}
		}
		msg := l.buddyName + " accepted the trip."
		if e.cfg.PaymentsEnabled {
			msg += " Pay to confirm it; contact details appear once it is confirmed."
		} else {
			msg += " It is confirmed, and contact details are now visible."
		}
		return messaging.System(ctx, tx, l.id, msg)
	})
}

// Decline is the buddy saying no.
func (e *Engine) Decline(ctx context.Context, buddyID, id, reason, note string) error {
	if !slices.Contains(declineReasons, reason) {
		return invalid("reason", "must be one of "+strings.Join(declineReasons, ", "))
	}
	if utf8.RuneCountInString(note) > 500 {
		return invalid("note", "must be at most 500 characters")
	}
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.role(buddyID) != "buddy" {
			return errBookingNotFound
		}
		if l.status != StatusRequested {
			return wrongState(l.status)
		}
		if err := e.move(ctx, tx, &l, "buddy", buddyID, StatusDeclined, `, decline_reason = $3, cancel_note = $4, closed_at = now()`,
			map[string]any{"reason": reason}, reason, strings.TrimSpace(note)); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, l.buddyName+" declined the request.")
	})
}

// Cancel ends a booking before the trip starts, by either side.
func (e *Engine) Cancel(ctx context.Context, userID, id, reason, note string) error {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 500 {
		return invalid("note", "must be at most 500 characters")
	}
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		role := l.role(userID)
		if role == "" {
			return errBookingNotFound
		}
		allowed := travellerCancelReasons
		if role == "buddy" {
			allowed = buddyCancelReasons
		}
		if !slices.Contains(allowed, reason) {
			return invalid("reason", "must be one of "+strings.Join(allowed, ", "))
		}
		switch l.status {
		case StatusRequested, StatusAccepted, StatusConfirmed:
		default:
			return wrongState(l.status)
		}
		if !e.now().Before(l.start) && l.status == StatusConfirmed {
			return conflict("trip-started", "the trip time has begun; report a problem instead (POST /dispute) once it is under way")
		}
		hoursBefore := l.start.Sub(e.now()).Hours()
		wasPaid := l.status == StatusConfirmed
		if err := e.move(ctx, tx, &l, role, userID, StatusCancelled,
			`, cancel_reason = $3, cancel_note = $4, cancelled_by = $5, closed_at = now()`,
			map[string]any{"reason": reason, "hoursBeforeStart": int(hoursBefore)}, reason, note, role); err != nil {
			return err
		}
		if wasPaid && e.payments != nil {
			if err := e.payments.OnCancelled(ctx, tx, l.id, role, reason, hoursBefore); err != nil {
				return err
			}
		}
		who := l.travellerName
		if role == "buddy" {
			who = l.buddyName
		}
		return messaging.System(ctx, tx, l.id, who+" cancelled the trip.")
	})
}

// Start marks the trip under way (buddy, from 30 minutes before the start).
func (e *Engine) Start(ctx context.Context, buddyID, id string) error {
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.role(buddyID) != "buddy" {
			return errBookingNotFound
		}
		if l.status != StatusConfirmed {
			return wrongState(l.status)
		}
		now := e.now()
		if now.Before(l.start.Add(-StartEarly)) {
			return conflict("too-early", "a trip can be started from 30 minutes before its start time")
		}
		if now.After(l.end) {
			return conflict("too-late", "the trip's time has passed")
		}
		if err := e.move(ctx, tx, &l, "buddy", buddyID, StatusInProgress, `, started_at = $3`, nil, now); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "The trip has started. Have a great time!")
	})
}

// Complete ends the trip (buddy).
func (e *Engine) Complete(ctx context.Context, buddyID, id string) error {
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.role(buddyID) != "buddy" {
			return errBookingNotFound
		}
		if l.status != StatusInProgress {
			return wrongState(l.status)
		}
		if err := e.move(ctx, tx, &l, "buddy", buddyID, StatusCompleted, `, completed_at = $3`, nil, e.now()); err != nil {
			return err
		}
		if err := e.completed(ctx, tx, l.id); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "The trip is complete. Thanks for travelling with TravelBuddy!")
	})
}

// Dispute flags a problem during or after a trip for the support team.
func (e *Engine) Dispute(ctx context.Context, userID, id, reason string) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 10 || n > 1000 {
		return invalid("reason", "must describe the problem in 10 to 1000 characters")
	}
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		role := l.role(userID)
		if role == "" {
			return errBookingNotFound
		}
		switch {
		case l.status == StatusInProgress:
		case l.status == StatusCompleted && l.completedAt.Valid && e.now().Before(l.completedAt.Time.Add(DisputeWindow)):
		case l.status == StatusCompleted:
			return conflict("dispute-window-closed", "problems can be reported up to 72 hours after the trip")
		default:
			return wrongState(l.status)
		}
		if err := e.move(ctx, tx, &l, role, userID, StatusDisputed, ``, map[string]any{"reason": reason}); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, metadata)
			VALUES ($1::uuid, 'user', 'booking.disputed', 'booking', $2, jsonb_build_object('reason', $3::text))`, userID, l.id, reason)
		if err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "A problem was reported. Our support team will contact you both.")
	})
}

// SetBuddyNote updates the buddy's note on an active booking.
func (e *Engine) SetBuddyNote(ctx context.Context, buddyID, id, note string) error {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 1000 {
		return invalid("buddyNote", "must be at most 1000 characters")
	}
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.role(buddyID) != "buddy" {
			return errBookingNotFound
		}
		switch l.status {
		case StatusRequested, StatusAccepted, StatusConfirmed, StatusInProgress:
		default:
			return wrongState(l.status)
		}
		_, err = tx.ExecContext(ctx, `UPDATE booking.bookings SET buddy_note = $2 WHERE id = $1::uuid`, l.id, note)
		return err
	})
}

// --- jobs ---------------------------------------------------------------------------

// ExpireRequests expires requests nobody answered in time, and accepted
// trips nobody paid for in time. Safe to run on several instances at once.
func (e *Engine) ExpireRequests(ctx context.Context) (int, error) {
	n1, err := e.sweep(ctx, `status = 'requested' AND expires_at <= $1`, func(tx *sql.Tx, l *locked) error {
		if err := e.move(ctx, tx, l, "system", "", StatusExpired, `, closed_at = now()`, nil); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "This request expired because it was not answered in time.")
	})
	if err != nil {
		return n1, err
	}
	n2, err := e.sweep(ctx, `status = 'accepted' AND payment_due_at <= $1`, func(tx *sql.Tx, l *locked) error {
		if err := e.move(ctx, tx, l, "system", "", StatusExpired, `, closed_at = now()`, map[string]any{"reason": "payment_not_received"}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE payment.orders SET status = 'abandoned' WHERE booking_id = $1::uuid AND status = 'created'`, l.id); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "This trip expired because it was not paid in time. The buddy's time is free again.")
	})
	return n1 + n2, err
}

// NoShows cancels confirmed trips that were never started, an hour after
// their planned end, with a full refund. Support follows up.
func (e *Engine) NoShows(ctx context.Context) (int, error) {
	return e.sweep(ctx, `status = 'confirmed' AND end_at <= $1::timestamptz - interval '1 hour'`, func(tx *sql.Tx, l *locked) error {
		if err := e.move(ctx, tx, l, "system", "", StatusCancelled,
			`, cancel_reason = 'not_started', cancelled_by = 'system', closed_at = now()`, map[string]any{"reason": "not_started"}); err != nil {
			return err
		}
		if e.payments != nil {
			if err := e.payments.OnCancelled(ctx, tx, l.id, "system", "not_started", 0); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_role, action, target_type, target_id)
			VALUES ('system', 'booking.not_started', 'booking', $1)`, l.id)
		if err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "The trip was never started, so it was cancelled with a full refund. Support will be in touch.")
	})
}

// paymentDue is when an accepted trip must be paid by: six hours, but no
// later than an hour before the start (and never less than 15 minutes).
func paymentDue(now, start time.Time) time.Time {
	due := now.Add(PaymentWindow)
	if latest := start.Add(-PayBeforeTrip); latest.Before(due) {
		due = latest
	}
	if floor := now.Add(15 * time.Minute); due.Before(floor) {
		due = floor
	}
	return due
}

func (e *Engine) completed(ctx context.Context, tx *sql.Tx, id string) error {
	if e.payments == nil {
		return nil
	}
	return e.payments.OnCompleted(ctx, tx, id, e.now().Add(ReleaseAfter))
}

// ConfirmPaid confirms an accepted booking once its payment is captured.
// It reports false when the booking can no longer be confirmed (it expired
// or was cancelled), so the payment module refunds the money.
func (e *Engine) ConfirmPaid(ctx context.Context, tx *sql.Tx, id, paymentRef string) (bool, error) {
	l, err := e.lock(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if l.status != StatusAccepted {
		return false, nil
	}
	if err := e.move(ctx, tx, &l, "system", "", StatusConfirmed, `, confirmed_at = now()`,
		map[string]any{"payment": "paid", "paymentId": paymentRef}); err != nil {
		return false, err
	}
	return true, messaging.System(ctx, tx, l.id, "Payment received. The trip is confirmed, and contact details are now visible.")
}

// ResolveDispute closes a dispute (admin). The payment module settles the
// money in the same transaction.
func (e *Engine) ResolveDispute(ctx context.Context, tx *sql.Tx, adminID, id, note string) error {
	l, err := e.lock(ctx, tx, id)
	if err != nil {
		return err
	}
	if l.status != StatusDisputed {
		return wrongState(l.status)
	}
	if err := e.move(ctx, tx, &l, "admin", adminID, StatusCompleted, `, completed_at = coalesce(completed_at, now())`,
		map[string]any{"resolution": note}); err != nil {
		return err
	}
	return messaging.System(ctx, tx, l.id, "Support resolved the reported problem: "+note)
}

// AutoComplete completes trips the buddy forgot to end, 12 hours after
// their planned end.
func (e *Engine) AutoComplete(ctx context.Context) (int, error) {
	return e.sweep(ctx, `status = 'in_progress' AND end_at <= $1::timestamptz - interval '12 hours'`, func(tx *sql.Tx, l *locked) error {
		if err := e.move(ctx, tx, l, "system", "", StatusCompleted, `, completed_at = $3`, map[string]any{"auto": true}, e.now()); err != nil {
			return err
		}
		if err := e.completed(ctx, tx, l.id); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "The trip was marked complete automatically.")
	})
}

func (e *Engine) sweep(ctx context.Context, where string, fn func(*sql.Tx, *locked) error) (int, error) {
	done := 0
	for {
		var n int
		err := db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
			rows, err := tx.QueryContext(ctx, `
				SELECT id::text FROM booking.bookings WHERE `+where+`
				ORDER BY start_at LIMIT 50 FOR UPDATE SKIP LOCKED`, e.now())
			if err != nil {
				return err
			}
			var ids []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, id)
			}
			rows.Close()
			for _, id := range ids {
				l, err := e.lock(ctx, tx, id)
				if err != nil {
					return err
				}
				if err := fn(tx, &l); err != nil {
					return err
				}
			}
			n = len(ids)
			return nil
		})
		done += n
		if err != nil || n < 50 {
			return done, err
		}
	}
}
