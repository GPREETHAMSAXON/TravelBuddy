package booking

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"time"

	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/media"
)

// Person is the other side of a booking as shown on it.
type Person struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	AvatarURL   *string  `json:"avatarUrl"`
	Rating      *float64 `json:"rating"` // as a traveller or as a buddy
	ReviewCount int      `json:"reviewCount"`
}

// PaymentInfo summarises what was paid and refunded.
type PaymentInfo struct {
	Paid     Money `json:"paid"`
	Refunded Money `json:"refunded"`
}

// Cancellation explains a cancelled booking.
type Cancellation struct {
	By     string `json:"by"`
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

// Event is one entry of the booking's history.
type Event struct {
	At     time.Time       `json:"at"`
	Actor  string          `json:"actor"`
	From   *string         `json:"from"`
	To     string          `json:"to"`
	Detail json.RawMessage `json:"detail"`
}

// Booking is a booking as either participant sees it.
type Booking struct {
	ID             string              `json:"id"`
	Reference      string              `json:"reference"`
	Status         string              `json:"status"`
	Start          string              `json:"start"` // RFC 3339 in the city's time zone
	End            string              `json:"end"`
	Timezone       string              `json:"timezone"`
	TripDuration   string              `json:"tripDuration"`
	PartySize      int                 `json:"partySize"`
	Place          *catalog.Place      `json:"place"`
	Experience     *catalog.Experience `json:"experience"`
	Traveller      Person              `json:"traveller"`
	Buddy          Person              `json:"buddy"`
	TravellerNote  string              `json:"travellerNote"`
	BuddyNote      string              `json:"buddyNote"`
	Quote          Quote               `json:"quote"`
	ExpiresAt      *time.Time          `json:"expiresAt"`    // while requested
	PaymentDueAt   *time.Time          `json:"paymentDueAt"` // while accepted
	Payment        *PaymentInfo        `json:"payment"`
	DeclineReason  *string             `json:"declineReason"`
	Cancellation   *Cancellation       `json:"cancellation"`
	ConversationID *string             `json:"conversationId"`
	// The other person's verified phone number, only while the trip is
	// confirmed or under way.
	ContactPhone   *string   `json:"contactPhone"`
	MyRole         string    `json:"myRole"`
	AllowedActions []string  `json:"allowedActions"`
	CreatedAt      time.Time `json:"createdAt"`
	Timeline       []Event   `json:"timeline,omitempty"`
}

// Views reads bookings.
type Views struct {
	pool    *sql.DB
	catalog *catalog.Service
	media   *media.Media
	engine  *Engine
}

// NewViews wires the read side.
func NewViews(pool *sql.DB, c *catalog.Service, m *media.Media, e *Engine) *Views {
	return &Views{pool: pool, catalog: c, media: m, engine: e}
}

const viewColumns = `
	b.id::text, b.reference, b.status, b.start_at, b.end_at, c.timezone, b.trip_duration, b.party_size,
	coalesce(b.place_id::text, ''), coalesce(b.experience_id::text, ''),
	t.id::text, t.display_name, coalesce(ta.small_key, ''), u.id::text, u.display_name, coalesce(ua.small_key, ''),
	b.traveller_note, b.buddy_note, b.hourly_rate_paise, b.base_paise, b.party_surcharge_paise, b.total_paise,
	b.expires_at, b.decline_reason, b.cancel_reason, b.cancel_note, b.cancelled_by, b.completed_at, b.created_at,
	conv.id::text, b.payment_due_at, pay.amount_paise, pay.refunded_paise,
	tr.average::float8, coalesce(tr.count, 0), ur.average::float8, coalesce(ur.count, 0),
	CASE WHEN b.status IN ('confirmed', 'in_progress') THEN
	     CASE WHEN $1 = t.id::text THEN (CASE WHEN u.phone_verified_at IS NOT NULL THEN u.phone_e164 END)
	          ELSE (CASE WHEN t.phone_verified_at IS NOT NULL THEN t.phone_e164 END) END END`

const viewFrom = `
	FROM booking.bookings b
	JOIN catalog.cities c ON c.id = b.city_id
	JOIN identity.users t ON t.id = b.traveller_id
	JOIN identity.users u ON u.id = b.buddy_id
	LEFT JOIN profile.avatars ta ON ta.user_id = t.id
	LEFT JOIN profile.avatars ua ON ua.user_id = u.id
	LEFT JOIN messaging.conversations conv ON conv.booking_id = b.id
	LEFT JOIN payment.payments pay ON pay.booking_id = b.id AND NOT pay.stray
	LEFT JOIN review.ratings tr ON tr.user_id = t.id AND tr.role = 'traveller'
	LEFT JOIN review.ratings ur ON ur.user_id = u.id AND ur.role = 'buddy'`

func (v *Views) scan(ctx context.Context, rows *sql.Rows, viewer string) ([]Booking, error) {
	defer rows.Close()
	type ref struct{ place, exp string }
	var out []Booking
	var refs []ref
	now := v.engine.now()
	for rows.Next() {
		var b Booking
		var start, end, expires, created time.Time
		var completed sql.NullTime
		var tz, place, exp, tAv, uAv string
		var rate, base, sur, total int64
		var decline, cancelReason, cancelledBy, conv, phone sql.NullString
		var cancelNote string
		var payDue sql.NullTime
		var paid, refunded sql.NullInt64
		var tRating, uRating sql.NullFloat64
		if err := rows.Scan(&b.ID, &b.Reference, &b.Status, &start, &end, &tz, &b.TripDuration, &b.PartySize, &place, &exp,
			&b.Traveller.ID, &b.Traveller.DisplayName, &tAv, &b.Buddy.ID, &b.Buddy.DisplayName, &uAv,
			&b.TravellerNote, &b.BuddyNote, &rate, &base, &sur, &total,
			&expires, &decline, &cancelReason, &cancelNote, &cancelledBy, &completed, &created, &conv,
			&payDue, &paid, &refunded, &tRating, &b.Traveller.ReviewCount, &uRating, &b.Buddy.ReviewCount, &phone); err != nil {
			return nil, err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.FixedZone("IST", 19800)
		}
		b.Start, b.End, b.Timezone = start.In(loc).Format(time.RFC3339), end.In(loc).Format(time.RFC3339), tz
		b.CreatedAt = created
		for _, p := range []*Person{&b.Traveller, &b.Buddy} {
			key := uAv
			if p == &b.Traveller {
				key = tAv
			}
			if key != "" {
				u := v.media.URL(ctx, key)
				p.AvatarURL = &u
			}
		}
		minutes := int(end.Sub(start).Minutes())
		b.Quote = makeQuote(rate, minutes, b.PartySize)
		b.Quote.Base, b.Quote.PartySurcharge, b.Quote.Total = inr(base), inr(sur), inr(total) // as stored
		if b.Status == StatusRequested {
			b.ExpiresAt = &expires
		}
		if b.Status == StatusAccepted && payDue.Valid {
			b.PaymentDueAt = &payDue.Time
		}
		if paid.Valid {
			b.Payment = &PaymentInfo{Paid: inr(paid.Int64), Refunded: inr(refunded.Int64)}
		}
		if tRating.Valid {
			b.Traveller.Rating = &tRating.Float64
		}
		if uRating.Valid {
			b.Buddy.Rating = &uRating.Float64
		}
		if decline.Valid {
			b.DeclineReason = &decline.String
		}
		if cancelReason.Valid {
			b.Cancellation = &Cancellation{By: cancelledBy.String, Reason: cancelReason.String, Note: cancelNote}
		}
		if conv.Valid {
			b.ConversationID = &conv.String
		}
		if phone.Valid {
			b.ContactPhone = &phone.String
		}
		switch viewer {
		case b.Traveller.ID:
			b.MyRole = "traveller"
		case b.Buddy.ID:
			b.MyRole = "buddy"
		default:
			b.MyRole = "admin"
		}
		b.AllowedActions = allowedActions(b.MyRole, b.Status, start, end, expires, completed, now)
		if b.MyRole == "traveller" && b.Status == StatusAccepted && b.PaymentDueAt != nil && now.Before(*b.PaymentDueAt) {
			b.AllowedActions = append([]string{"pay"}, b.AllowedActions...)
		}
		if (b.MyRole == "traveller" || b.MyRole == "buddy") && b.Status == StatusCompleted && completed.Valid &&
			now.Before(completed.Time.Add(14*24*time.Hour)) {
			b.AllowedActions = append(b.AllowedActions, "review")
		}
		out = append(out, b)
		refs = append(refs, ref{place, exp})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var pids, eids []string
	for _, r := range refs {
		if r.place != "" {
			pids = append(pids, r.place)
		}
		if r.exp != "" {
			eids = append(eids, r.exp)
		}
	}
	places, err := v.catalog.PlacesByID(ctx, pids)
	if err != nil {
		return nil, err
	}
	exps, err := v.catalog.ExperiencesByID(ctx, eids)
	if err != nil {
		return nil, err
	}
	for i, r := range refs {
		if p, ok := places[r.place]; ok {
			out[i].Place = &p
		}
		if e, ok := exps[r.exp]; ok {
			out[i].Experience = &e
		}
	}
	return out, nil
}

// allowedActions tells the app which buttons to show.
func allowedActions(role, status string, start, end, expires time.Time, completed sql.NullTime, now time.Time) []string {
	out := []string{}
	add := func(a ...string) { out = append(out, a...) }
	switch role {
	case "traveller":
		switch status {
		case StatusRequested, StatusAccepted:
			add("cancel")
		case StatusConfirmed:
			if now.Before(start) {
				add("cancel")
			}
		case StatusInProgress:
			add("dispute")
		case StatusCompleted:
			if completed.Valid && now.Before(completed.Time.Add(DisputeWindow)) {
				add("dispute")
			}
		}
	case "buddy":
		switch status {
		case StatusRequested:
			if now.Before(expires) {
				add("accept", "decline")
			}
		case StatusAccepted:
			add("cancel")
		case StatusConfirmed:
			if !now.Before(start.Add(-StartEarly)) && !now.After(end) {
				add("start")
			}
			if now.Before(start) {
				add("cancel")
			}
		case StatusInProgress:
			add("complete", "dispute")
		case StatusCompleted:
			if completed.Valid && now.Before(completed.Time.Add(DisputeWindow)) {
				add("dispute")
			}
		}
	}
	return out
}

// Get returns one booking the user takes part in (admins see any).
func (v *Views) Get(ctx context.Context, userID, id string, admin bool) (Booking, error) {
	rows, err := v.pool.QueryContext(ctx, `SELECT `+viewColumns+viewFrom+`
		WHERE b.id = platform.as_uuid($2) AND ($3 OR platform.as_uuid($1) IN (b.traveller_id, b.buddy_id))`, userID, id, admin)
	if err != nil {
		return Booking{}, err
	}
	list, err := v.scan(ctx, rows, userID)
	if err != nil {
		return Booking{}, err
	}
	if len(list) == 0 {
		return Booking{}, errBookingNotFound
	}
	b := list[0]
	erows, err := v.pool.QueryContext(ctx, `
		SELECT occurred_at, actor, from_status, to_status, detail::text FROM booking.events
		WHERE booking_id = $1::uuid ORDER BY occurred_at, id`, b.ID)
	if err != nil {
		return Booking{}, err
	}
	defer erows.Close()
	b.Timeline = []Event{}
	for erows.Next() {
		var e Event
		var from sql.NullString
		var detail string
		if err := erows.Scan(&e.At, &e.Actor, &from, &e.To, &detail); err != nil {
			return Booking{}, err
		}
		if from.Valid {
			e.From = &from.String
		}
		e.Detail = json.RawMessage(detail)
		b.Timeline = append(b.Timeline, e)
	}
	return b, erows.Err()
}

// PageInfo is cursor pagination.
type PageInfo struct {
	NextCursor *string `json:"nextCursor"`
	HasMore    bool    `json:"hasMore"`
}

// List filters.
var listFilters = map[string]map[string]struct{ where, order string }{
	"traveller": {
		"upcoming": {`b.status IN ('requested', 'accepted', 'confirmed', 'in_progress')`, `b.start_at`},
		"past":     {`b.status IN ('completed', 'declined', 'expired', 'cancelled', 'disputed')`, `b.start_at DESC`},
		"all":      {`true`, `b.start_at DESC`},
	},
	"buddy": {
		"requests": {`b.status = 'requested'`, `b.expires_at`},
		"upcoming": {`b.status IN ('accepted', 'confirmed', 'in_progress')`, `b.start_at`},
		"past":     {`b.status IN ('completed', 'declined', 'expired', 'cancelled', 'disputed')`, `b.start_at DESC`},
		"all":      {`true`, `b.start_at DESC`},
	},
	"admin": {
		"all":       {`true`, `b.created_at DESC`},
		"disputed":  {`b.status = 'disputed'`, `b.updated_at`},
		"requested": {`b.status = 'requested'`, `b.expires_at`},
		"active":    {`b.status IN ('accepted', 'confirmed', 'in_progress')`, `b.start_at`},
	},
}

// List returns the user's bookings for one side ("traveller" or "buddy").
// Admins pass side "admin" and see everyone's.
func (v *Views) List(ctx context.Context, userID, side, filter, cursor string, limit int) ([]Booking, PageInfo, error) {
	f, ok := listFilters[side][filter]
	if !ok {
		return nil, PageInfo{}, invalid("status", "is not a filter for this list")
	}
	offset := 0
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		n, err2 := strconv.Atoi(string(raw))
		if err != nil || err2 != nil || n < 0 {
			return nil, PageInfo{}, invalid("cursor", "is not a cursor from this endpoint")
		}
		offset = n
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	who := `true`
	switch side {
	case "traveller":
		who = `b.traveller_id = platform.as_uuid($1)`
	case "buddy":
		who = `b.buddy_id = platform.as_uuid($1)`
	}
	rows, err := v.pool.QueryContext(ctx, `SELECT `+viewColumns+viewFrom+`
		WHERE `+who+` AND `+f.where+` ORDER BY `+f.order+`, b.id LIMIT $2 OFFSET $3`, userID, limit+1, offset)
	if err != nil {
		return nil, PageInfo{}, err
	}
	list, err := v.scan(ctx, rows, userID)
	if err != nil {
		return nil, PageInfo{}, err
	}
	pi := PageInfo{}
	if len(list) > limit {
		list = list[:limit]
		c := base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset + limit)))
		pi = PageInfo{NextCursor: &c, HasMore: true}
	}
	if list == nil {
		list = []Booking{}
	}
	return list, pi, nil
}
