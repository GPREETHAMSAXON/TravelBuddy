package safety

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/metrics"
)

// Rules.
const (
	MaxContacts    = 5
	PingInterval   = 10 * time.Second // what the app sends while an incident is open
	SignalLostFor  = time.Minute      // no ping for this long: ops see "signal lost"
	RemindOpsAfter = 2 * time.Minute  // unacknowledged incidents re-alert ops
	PingRetention  = 90 * 24 * time.Hour
	LinkLifetime   = 7 * 24 * time.Hour // after resolution the link stops working
	MaxPingBatch   = 60                 // ten minutes of pings buffered offline
	TrailLength    = 60                 // points shown on the tracking page
)

// Error is a safety error with an HTTP mapping.
type Error struct {
	Status int
	Code   string
	Detail string
	Field  string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// HTTPProblem implements httpx.ClientError.
func (e *Error) HTTPProblem() (int, string, string, string) {
	return e.Status, e.Code, e.Detail, e.Field
}

func invalid(field, msg string) *Error {
	return &Error{Status: 422, Code: "validation-failed", Field: field, Detail: field + " " + msg}
}

var errNotFound = &Error{Status: 404, Code: "not-found", Detail: "incident not found"}

// Message is an SMS to an emergency contact.
type Message struct {
	Kind string // "sos" or "all_clear"
	Name string // who pressed SOS
	Link string // live-tracking link
}

// Text is the message as plain text (log sender, tests). Real SMS in India
// go through a DLT-registered template with Name and Link as variables.
func (m Message) Text() string {
	if m.Kind == "all_clear" {
		return fmt.Sprintf("TravelBuddy: %s has marked themselves safe. Thank you for standing by.", m.Name)
	}
	return fmt.Sprintf("TravelBuddy SOS: %s needs help. Live location: %s If you can't reach them, call 112.", m.Name, m.Link)
}

// SMS sends alerts to emergency contacts.
type SMS interface {
	SendAlert(ctx context.Context, toE164 string, m Message) error
}

// Notifier reaches app users: push to phones and live events.
type Notifier interface {
	Push(ctx context.Context, userIDs []string, title, body string, data map[string]string) error
	Live(ctx context.Context, userIDs []string, kind string, data any) error
}

// Config holds the public base URL for tracking links.
type Config struct {
	// LinkBase is prepended to /t/<token>, e.g. https://api.travelbuddy.app.
	LinkBase string
}

// Service runs SOS.
type Service struct {
	pool   *sql.DB
	sms    SMS
	notify Notifier
	cfg    Config
	log    *slog.Logger
	clock  atomic.Pointer[func() time.Time] // swapped by tests while goroutines run
}

func (s *Service) now() time.Time { return (*s.clock.Load())() }

// NewService returns the safety service.
func NewService(pool *sql.DB, sms SMS, n Notifier, cfg Config, log *slog.Logger) *Service {
	s := &Service{pool: pool, sms: sms, notify: n, cfg: cfg, log: log}
	s.SetClock(time.Now)
	return s
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.clock.Store(&now) }

// --- emergency contacts -------------------------------------------------------------

// Contact is one emergency contact.
type Contact struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Phone        string `json:"phone"`
	Relationship string `json:"relationship"`
}

var (
	e164      = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
	indiaE164 = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)
	tenDigits = regexp.MustCompile(`^[6-9][0-9]{9}$`)
)

// normalizePhone accepts E.164, or a 10-digit Indian mobile number.
func normalizePhone(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '(' || r == ')' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if strings.HasPrefix(s, "0") && tenDigits.MatchString(s[1:]) {
		s = s[1:]
	}
	if tenDigits.MatchString(s) {
		s = "+91" + s
	}
	if !e164.MatchString(s) || (strings.HasPrefix(s, "+91") && !indiaE164.MatchString(s)) {
		return ""
	}
	return s
}

// Contacts lists the user's emergency contacts in order.
func (s *Service) Contacts(ctx context.Context, userID string) ([]Contact, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT id::text, name, phone_e164, relationship FROM safety.emergency_contacts WHERE user_id = $1::uuid ORDER BY position`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Contact{}
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.ID, &c.Name, &c.Phone, &c.Relationship); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ReplaceContacts sets the user's emergency contacts (the whole list).
func (s *Service) ReplaceContacts(ctx context.Context, userID string, in []Contact) ([]Contact, error) {
	if len(in) > MaxContacts {
		return nil, invalid("items", fmt.Sprintf("can hold at most %d contacts", MaxContacts))
	}
	var own sql.NullString
	if err := s.pool.QueryRowContext(ctx, `SELECT phone_e164 FROM identity.users WHERE id = $1::uuid`, userID).Scan(&own); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range in {
		c := &in[i]
		field := fmt.Sprintf("items[%d]", i)
		c.Name = strings.Join(strings.Fields(c.Name), " ")
		c.Relationship = strings.TrimSpace(c.Relationship)
		c.Phone = normalizePhone(c.Phone)
		switch {
		case c.Name == "" || utf8.RuneCountInString(c.Name) > 80:
			return nil, invalid(field+".name", "must be 1 to 80 characters")
		case c.Phone == "":
			return nil, invalid(field+".phone", "must be a mobile number with country code, e.g. +919876543210")
		case own.Valid && c.Phone == own.String:
			return nil, invalid(field+".phone", "is your own number; add someone who can help you")
		case seen[c.Phone]:
			return nil, invalid(field+".phone", "is listed twice")
		case utf8.RuneCountInString(c.Relationship) > 40:
			return nil, invalid(field+".relationship", "must be at most 40 characters")
		}
		seen[c.Phone] = true
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM safety.emergency_contacts WHERE user_id = $1::uuid`, userID); err != nil {
			return err
		}
		for i, c := range in {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO safety.emergency_contacts (user_id, position, name, phone_e164, relationship)
				VALUES ($1::uuid, $2, $3, $4, $5)`, userID, i+1, c.Name, c.Phone, c.Relationship); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Contacts(ctx, userID)
}

// --- incidents ----------------------------------------------------------------------

// Point is a location fix from the phone.
type Point struct {
	Lat        float64    `json:"lat"`
	Lng        float64    `json:"lng"`
	AccuracyM  *float64   `json:"accuracyM,omitempty"`
	At         *time.Time `json:"at,omitempty"` // when the phone took it; default now
	BatteryPct *int       `json:"batteryPct,omitempty"`
}

func (p Point) valid() bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lng >= -180 && p.Lng <= 180 && !(p.Lat == 0 && p.Lng == 0) &&
		(p.AccuracyM == nil || *p.AccuracyM >= 0) && (p.BatteryPct == nil || (*p.BatteryPct >= 0 && *p.BatteryPct <= 100))
}

// OpenInput is a press of the SOS button.
type OpenInput struct {
	ClientID string `json:"clientId"`
	Location *Point `json:"location"`
	Note     string `json:"note"`
}

// AlertState is how far one contact's alert has got.
type AlertState struct {
	Name    string     `json:"name"`
	Phone   string     `json:"phone"`
	Channel string     `json:"channel"`
	Kind    string     `json:"kind"`
	Status  string     `json:"status"` // pending | sent | failed
	SentAt  *time.Time `json:"sentAt"`
}

// Incident is an SOS incident as its owner sees it.
type Incident struct {
	ID             string       `json:"id"`
	Status         string       `json:"status"` // open | resolved
	OpenedAt       time.Time    `json:"openedAt"`
	TrackingURL    string       `json:"trackingUrl"`
	BookingID      *string      `json:"bookingId"`
	LastLocation   *Fix         `json:"lastLocation"`
	Acknowledged   bool         `json:"acknowledged"` // support has seen it
	ResolvedAt     *time.Time   `json:"resolvedAt"`
	Outcome        *string      `json:"outcome"`
	Alerts         []AlertState `json:"alerts"`
	PingEverySecs  int          `json:"pingEverySeconds"`
	EmergencyPhone string       `json:"emergencyNumber"`
}

// Fix is a stored location.
type Fix struct {
	Lat       float64   `json:"lat"`
	Lng       float64   `json:"lng"`
	AccuracyM *float64  `json:"accuracyM"`
	At        time.Time `json:"at"`
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) link(token string) string {
	return strings.TrimRight(s.cfg.LinkBase, "/") + "/t/" + token
}

// Open starts an incident and alerts the user's contacts at once. A retry
// with the same clientId, or a second press while one is open, returns the
// open incident (created false) without alerting anyone twice.
func (s *Service) Open(ctx context.Context, userID string, in OpenInput) (inc *Incident, created bool, err error) {
	in.ClientID = strings.TrimSpace(in.ClientID)
	if n := len(in.ClientID); n < 8 || n > 64 {
		return nil, false, invalid("clientId", "must be 8 to 64 characters (a UUID made on the phone per press)")
	}
	if in.Location != nil && !in.Location.valid() {
		return nil, false, invalid("location", "is not a valid position")
	}
	if utf8.RuneCountInString(in.Note) > 500 {
		return nil, false, invalid("note", "must be at most 500 characters")
	}
	now := s.now()
	var id string
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		// Serialise presses by one user.
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM identity.users WHERE id = $1::uuid FOR UPDATE`, userID); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, `
			SELECT id::text FROM safety.incidents
			WHERE user_id = $1::uuid AND (status = 'open' OR client_id = $2)
			ORDER BY (status = 'open') DESC LIMIT 1`, userID, in.ClientID).Scan(&id)
		if err == nil {
			return nil // a retry, or already open
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		created = true
		var booking sql.NullString
		if err := tx.QueryRowContext(ctx, `
			SELECT id::text FROM booking.bookings
			WHERE (traveller_id = $1::uuid OR buddy_id = $1::uuid)
			  AND (status = 'in_progress' OR (status = 'confirmed' AND $2::timestamptz BETWEEN start_at - interval '2 hours' AND end_at + interval '2 hours'))
			ORDER BY (status = 'in_progress') DESC, start_at DESC LIMIT 1`, userID, now).Scan(&booking); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO safety.incidents (user_id, client_id, booking_id, note, share_token, opened_at)
			VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6) RETURNING id::text`,
			userID, in.ClientID, booking, strings.TrimSpace(in.Note), newToken(), now).Scan(&id); err != nil {
			return err
		}
		if in.Location != nil {
			if _, err := s.ping(ctx, tx, id, now, *in.Location); err != nil {
				return err
			}
		}
		// Every contact by SMS; contacts who use the app also by push.
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO safety.alerts (incident_id, contact_name, phone_e164, channel, next_attempt_at)
			SELECT $1::uuid, name, phone_e164, 'sms', $3::timestamptz FROM safety.emergency_contacts WHERE user_id = $2::uuid
			UNION ALL
			SELECT $1::uuid, c.name, c.phone_e164, 'push', $3::timestamptz FROM safety.emergency_contacts c
			JOIN identity.users u ON u.phone_e164 = c.phone_e164 AND u.phone_verified_at IS NOT NULL AND u.status = 'active'
			WHERE c.user_id = $2::uuid`, id, userID, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE safety.alerts a SET contact_user_id = u.id FROM identity.users u
			WHERE a.incident_id = $1::uuid AND a.channel = 'push' AND u.phone_e164 = a.phone_e164`, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id)
			VALUES ($1::uuid, 'user', 'sos.opened', 'incident', $2)`, userID, id)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	if created {
		// Alerts go out now, off the request: the phone gets its answer
		// without waiting for the SMS gateway. The alert loop retries.
		go s.drain(id)
		go s.tellOps(context.Background(), id, "sos.opened", true)
		metrics.Count("SOSOpened", 1)
	}
	inc, err = s.Get(ctx, userID, id)
	return inc, created, err
}

// drain sends an incident's alerts now and keeps retrying failures on their
// short backoff for two minutes; after that the alert loop carries on.
func (s *Service) drain(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for {
		if _, err := s.SendDue(ctx); err != nil {
			s.log.Error("sending SOS alerts failed; the alert loop will retry", "incident", id, "error", err)
			return
		}
		var next sql.NullTime
		if err := s.pool.QueryRowContext(ctx, `
			SELECT min(next_attempt_at) FROM safety.alerts WHERE incident_id = $1::uuid AND status = 'pending'`, id).Scan(&next); err != nil || !next.Valid {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(next.Time.Sub(s.now()), 50*time.Millisecond)):
		}
	}
}

// ping stores one fix and moves the incident's last location if it is newer.
func (s *Service) ping(ctx context.Context, tx *sql.Tx, incidentID string, at time.Time, p Point) (bool, error) {
	if p.At != nil {
		at = *p.At
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO safety.location_pings (incident_id, at, location, accuracy_m, battery_pct, received_at)
		VALUES ($1::uuid, $2, ST_SetSRID(ST_MakePoint($4::float8, $3::float8), 4326)::geography, $5, $6, $7)
		ON CONFLICT DO NOTHING`, incidentID, at, p.Lat, p.Lng, p.AccuracyM, p.BatteryPct, s.now())
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE safety.incidents SET last_location = ST_SetSRID(ST_MakePoint($4::float8, $3::float8), 4326)::geography,
		       last_accuracy_m = $5, last_ping_at = $2
		WHERE id = $1::uuid AND (last_ping_at IS NULL OR last_ping_at < $2)`, incidentID, at, p.Lat, p.Lng, p.AccuracyM)
	return true, err
}

// Get returns the user's incident.
func (s *Service) Get(ctx context.Context, userID, id string) (*Incident, error) {
	var inc Incident
	var owner, token string
	var booking sql.NullString
	var lat, lng, acc sql.NullFloat64
	var lastAt, ack, resolved sql.NullTime
	var outcome sql.NullString
	err := s.pool.QueryRowContext(ctx, `
		SELECT id::text, user_id::text, status, opened_at, share_token, booking_id::text,
		       ST_Y(last_location::geometry), ST_X(last_location::geometry), last_accuracy_m, last_ping_at,
		       acknowledged_at, resolved_at, outcome
		FROM safety.incidents WHERE id = $1::uuid`, id).
		Scan(&inc.ID, &owner, &inc.Status, &inc.OpenedAt, &token, &booking, &lat, &lng, &acc, &lastAt, &ack, &resolved, &outcome)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != userID) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	inc.TrackingURL = s.link(token)
	inc.PingEverySecs = int(PingInterval / time.Second)
	inc.EmergencyPhone = "112"
	inc.Acknowledged = ack.Valid
	if booking.Valid {
		inc.BookingID = &booking.String
	}
	if lat.Valid {
		inc.LastLocation = &Fix{Lat: lat.Float64, Lng: lng.Float64, At: lastAt.Time}
		if acc.Valid {
			inc.LastLocation.AccuracyM = &acc.Float64
		}
	}
	if resolved.Valid {
		inc.ResolvedAt = &resolved.Time
	}
	if outcome.Valid {
		inc.Outcome = &outcome.String
	}
	inc.Alerts, err = s.alerts(ctx, id)
	return &inc, err
}

func (s *Service) alerts(ctx context.Context, id string) ([]AlertState, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT contact_name, phone_e164, channel, kind, status, sent_at FROM safety.alerts
		WHERE incident_id = $1::uuid ORDER BY kind DESC, created_at, channel DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertState{}
	for rows.Next() {
		var a AlertState
		var sent sql.NullTime
		if err := rows.Scan(&a.Name, &a.Phone, &a.Channel, &a.Kind, &a.Status, &sent); err != nil {
			return nil, err
		}
		if sent.Valid {
			a.SentAt = &sent.Time
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Active returns the user's open incident, if any (the app reopens the SOS
// screen after a restart).
func (s *Service) Active(ctx context.Context, userID string) (*Incident, error) {
	var id string
	err := s.pool.QueryRowContext(ctx, `SELECT id::text FROM safety.incidents WHERE user_id = $1::uuid AND status = 'open'`, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, userID, id)
}

// AddPings stores location fixes sent by the phone (several at once after
// a gap in signal). Duplicates are ignored, so resending is safe.
func (s *Service) AddPings(ctx context.Context, userID, id string, pings []Point) (int, error) {
	if len(pings) == 0 || len(pings) > MaxPingBatch {
		return 0, invalid("pings", fmt.Sprintf("must hold 1 to %d fixes", MaxPingBatch))
	}
	now := s.now()
	accepted := 0
	var opened time.Time
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var owner, status string
		err := tx.QueryRowContext(ctx, `SELECT user_id::text, status, opened_at FROM safety.incidents WHERE id = $1::uuid FOR UPDATE`, id).
			Scan(&owner, &status, &opened)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != userID) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != "open" {
			return &Error{Status: 409, Code: "incident-closed", Detail: "this SOS has been resolved; stop sending location"}
		}
		for i, p := range pings {
			if !p.valid() {
				return invalid(fmt.Sprintf("pings[%d]", i), "is not a valid position")
			}
			at := now
			if p.At != nil {
				at = *p.At
				if at.Before(opened.Add(-5*time.Minute)) || at.After(now.Add(time.Minute)) {
					return invalid(fmt.Sprintf("pings[%d].at", i), "is outside this incident")
				}
			}
			ok, err := s.ping(ctx, tx, id, at, p)
			if err != nil {
				return err
			}
			if ok {
				accepted++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if accepted > 0 {
		go s.tellOps(context.Background(), id, "sos.location", false)
	}
	return accepted, nil
}

// Resolve closes the user's own incident and tells contacts they are safe.
func (s *Service) Resolve(ctx context.Context, userID, id, outcome, note string) (*Incident, error) {
	if outcome != "safe" && outcome != "false_alarm" {
		return nil, invalid("outcome", "must be safe or false_alarm")
	}
	if err := s.resolve(ctx, id, "user", userID, outcome, note); err != nil {
		return nil, err
	}
	return s.Get(ctx, userID, id)
}

func (s *Service) resolve(ctx context.Context, id, by, actorID, outcome, note string) error {
	if utf8.RuneCountInString(note) > 1000 {
		return invalid("note", "must be at most 1000 characters")
	}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var owner, status string
		err := tx.QueryRowContext(ctx, `SELECT user_id::text, status FROM safety.incidents WHERE id = $1::uuid FOR UPDATE`, id).Scan(&owner, &status)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && by == "user" && owner != actorID) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != "open" {
			return &Error{Status: 409, Code: "incident-closed", Detail: "already resolved"}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE safety.incidents SET status = 'resolved', resolved_at = $2, resolved_by = $3, outcome = $4, resolution_note = $5
			WHERE id = $1::uuid`, id, s.now(), by, outcome, strings.TrimSpace(note)); err != nil {
			return err
		}
		// An all-clear for every contact the alert reached (or is still trying).
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO safety.alerts (incident_id, kind, contact_name, phone_e164, channel, contact_user_id, next_attempt_at)
			SELECT incident_id, 'all_clear', contact_name, phone_e164, channel, contact_user_id, $2 FROM safety.alerts
			WHERE incident_id = $1::uuid AND kind = 'sos' AND status <> 'failed'
			ON CONFLICT DO NOTHING`, id, s.now()); err != nil {
			return err
		}
		// Alerts not yet out are moot.
		if _, err := tx.ExecContext(ctx, `
			UPDATE safety.alerts SET status = 'failed', last_error = 'resolved before delivery'
			WHERE incident_id = $1::uuid AND kind = 'sos' AND status = 'pending'`, id); err != nil {
			return err
		}
		role := "user"
		if by == "ops" {
			role = "admin"
		}
		meta, _ := json.Marshal(map[string]string{"outcome": outcome})
		_, err = tx.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, metadata)
			VALUES ($1::uuid, $2, 'sos.resolved', 'incident', $3, $4::jsonb)`, actorID, role, id, string(meta))
		return err
	})
	if err != nil {
		return err
	}
	go s.drain(id)
	go s.tellOps(context.Background(), id, "sos.resolved", false)
	return nil
}

// CallInput records an emergency call made from the phone.
type CallInput struct {
	Number     string     `json:"number"`
	At         *time.Time `json:"at"`
	Location   *Point     `json:"location"`
	IncidentID string     `json:"incidentId"`
}

// RecordCall notes that the user called an emergency number. The call
// itself never goes through us. It attaches to the user's open incident.
func (s *Service) RecordCall(ctx context.Context, userID string, in CallInput) (string, error) {
	in.Number = strings.TrimSpace(in.Number)
	if !regexp.MustCompile(`^[0-9]{3,6}$`).MatchString(in.Number) {
		return "", invalid("number", "must be the number dialled, e.g. 112")
	}
	if in.Location != nil && !in.Location.valid() {
		return "", invalid("location", "is not a valid position")
	}
	at := s.now()
	if in.At != nil && in.At.Before(at.Add(time.Minute)) && in.At.After(at.Add(-24*time.Hour)) {
		at = *in.At
	}
	var lat, lng any
	if in.Location != nil {
		lat, lng = in.Location.Lat, in.Location.Lng
	}
	var id string
	err := s.pool.QueryRowContext(ctx, `
		INSERT INTO safety.emergency_calls (user_id, incident_id, number, location, called_at)
		VALUES ($1::uuid,
		        (SELECT id FROM safety.incidents WHERE user_id = $1::uuid AND status = 'open'),
		        $2, CASE WHEN $3::float8 IS NULL THEN NULL ELSE ST_SetSRID(ST_MakePoint($4::float8, $3::float8), 4326)::geography END, $5)
		RETURNING coalesce(incident_id::text, '')`, userID, in.Number, lat, lng, at).Scan(&id)
	if err != nil {
		return "", err
	}
	if id != "" {
		go s.tellOps(context.Background(), id, "sos.called_emergency", false)
	}
	return id, nil
}

// tellOps sends a live event to every admin, and a push when urgent.
func (s *Service) tellOps(ctx context.Context, id, kind string, push bool) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	admins, err := s.admins(ctx)
	if err != nil || len(admins) == 0 {
		return
	}
	if err := s.notify.Live(ctx, admins, kind, map[string]string{"incidentId": id}); err != nil {
		s.log.Warn("live event to ops failed", "error", err)
	}
	if push {
		var name string
		_ = s.pool.QueryRowContext(ctx, `
			SELECT u.display_name FROM safety.incidents i JOIN identity.users u ON u.id = i.user_id WHERE i.id = $1::uuid`, id).Scan(&name)
		if err := s.notify.Push(ctx, admins, "SOS: "+name, "Open the incident and acknowledge it.",
			map[string]string{"incidentId": id, "kind": kind}); err != nil {
			s.log.Warn("push to ops failed", "error", err)
		}
	}
}

func (s *Service) admins(ctx context.Context) ([]string, error) {
	rows, err := s.pool.QueryContext(ctx, `SELECT id::text FROM identity.users WHERE 'admin' = ANY (roles) AND status = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
