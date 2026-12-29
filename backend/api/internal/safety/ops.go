package safety

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/platform/db"
)

// OpsItem is one row of the ops dashboard.
type OpsItem struct {
	ID              string     `json:"id"`
	Status          string     `json:"status"`
	User            Person     `json:"user"`
	OpenedAt        time.Time  `json:"openedAt"`
	LastLocation    *Fix       `json:"lastLocation"`
	SignalLost      bool       `json:"signalLost"` // open, and no location for over a minute
	AcknowledgedAt  *time.Time `json:"acknowledgedAt"`
	EscalatedAt     *time.Time `json:"escalatedAt"`
	ResolvedAt      *time.Time `json:"resolvedAt"`
	Outcome         *string    `json:"outcome"`
	BookingID       *string    `json:"bookingId"`
	AlertsSent      int        `json:"alertsSent"`
	AlertsFailed    int        `json:"alertsFailed"`
	CalledEmergency bool       `json:"calledEmergency"`
}

// Person is someone involved in an incident, for ops.
type Person struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	Phone       *string  `json:"phone"`
	Roles       []string `json:"roles"`
}

// OpsDetail is everything ops needs on one incident.
type OpsDetail struct {
	OpsItem
	Note           string       `json:"note"`
	Contacts       []AlertState `json:"alerts"`
	Trail          []Fix        `json:"trail"` // newest first, last hour
	Calls          []Call       `json:"emergencyCalls"`
	Booking        *BookingInfo `json:"booking"`
	EscalationNote string       `json:"escalationNote"`
	Resolution     string       `json:"resolutionNote"`
	TrackingURL    string       `json:"trackingUrl"`
}

// Call is a recorded emergency call.
type Call struct {
	Number string    `json:"number"`
	At     time.Time `json:"at"`
	Where  *Fix      `json:"location"`
}

// BookingInfo is the trip the incident happened on, with the other person.
type BookingInfo struct {
	ID        string    `json:"id"`
	Reference string    `json:"reference"`
	Status    string    `json:"status"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Traveller Person    `json:"traveller"`
	Buddy     Person    `json:"buddy"`
}

const opsColumns = `
	i.id::text, i.status, u.id::text, u.display_name, u.phone_e164, array_to_json(u.roles)::text, i.opened_at,
	ST_Y(i.last_location::geometry), ST_X(i.last_location::geometry), i.last_accuracy_m, i.last_ping_at,
	i.acknowledged_at, i.escalated_at, i.resolved_at, i.outcome, i.booking_id::text,
	(SELECT count(*) FROM safety.alerts a WHERE a.incident_id = i.id AND a.kind = 'sos' AND a.status = 'sent'),
	(SELECT count(*) FROM safety.alerts a WHERE a.incident_id = i.id AND a.kind = 'sos' AND a.status = 'failed'),
	EXISTS (SELECT 1 FROM safety.emergency_calls c WHERE c.incident_id = i.id)`

func (s *Service) scanOps(row interface{ Scan(...any) error }, extra ...any) (OpsItem, error) {
	var it OpsItem
	var phone, outcome, booking sql.NullString
	var roles string
	var lat, lng, acc sql.NullFloat64
	var lastAt, ack, esc, res sql.NullTime
	if err := row.Scan(append([]any{&it.ID, &it.Status, &it.User.ID, &it.User.DisplayName, &phone, &roles, &it.OpenedAt,
		&lat, &lng, &acc, &lastAt, &ack, &esc, &res, &outcome, &booking, &it.AlertsSent, &it.AlertsFailed, &it.CalledEmergency}, extra...)...); err != nil {
		return it, err
	}
	_ = json.Unmarshal([]byte(roles), &it.User.Roles)
	if phone.Valid {
		it.User.Phone = &phone.String
	}
	if lat.Valid {
		it.LastLocation = &Fix{Lat: lat.Float64, Lng: lng.Float64, At: lastAt.Time}
		if acc.Valid {
			it.LastLocation.AccuracyM = &acc.Float64
		}
	}
	last := it.OpenedAt
	if lastAt.Valid {
		last = lastAt.Time
	}
	it.SignalLost = it.Status == "open" && s.now().Sub(last) > SignalLostFor
	for dst, src := range map[**time.Time]sql.NullTime{&it.AcknowledgedAt: ack, &it.EscalatedAt: esc, &it.ResolvedAt: res} {
		if src.Valid {
			t := src.Time
			*dst = &t
		}
	}
	if outcome.Valid {
		it.Outcome = &outcome.String
	}
	if booking.Valid {
		it.BookingID = &booking.String
	}
	return it, nil
}

// OpsList lists incidents: open ones first (unacknowledged before
// acknowledged, oldest first), or recent resolved ones.
func (s *Service) OpsList(ctx context.Context, status string, limit int) ([]OpsItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var q string
	switch status {
	case "", "open":
		q = `WHERE i.status = 'open' ORDER BY (i.acknowledged_at IS NULL) DESC, i.opened_at`
	case "resolved":
		q = `WHERE i.status = 'resolved' ORDER BY i.resolved_at DESC`
	case "all":
		q = `ORDER BY i.opened_at DESC`
	default:
		return nil, invalid("status", "must be open, resolved or all")
	}
	rows, err := s.pool.QueryContext(ctx, `SELECT `+opsColumns+`
		FROM safety.incidents i JOIN identity.users u ON u.id = i.user_id `+q+` LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpsItem{}
	for rows.Next() {
		it, err := s.scanOps(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// OpsGet returns one incident in full. Viewing is audited: it shows a
// person's live location.
func (s *Service) OpsGet(ctx context.Context, adminID, id string) (*OpsDetail, error) {
	var d OpsDetail
	var token string
	row := s.pool.QueryRowContext(ctx, `SELECT `+opsColumns+`, i.note, i.escalation_note, i.resolution_note, i.share_token
		FROM safety.incidents i JOIN identity.users u ON u.id = i.user_id WHERE i.id = $1::uuid`, id)
	item, err := s.scanOps(row, &d.Note, &d.EscalationNote, &d.Resolution, &token)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	d.OpsItem = item
	d.TrackingURL = s.link(token)
	if d.Contacts, err = s.alerts(ctx, id); err != nil {
		return nil, err
	}
	if d.Trail, err = s.trail(ctx, id, time.Hour, 360); err != nil {
		return nil, err
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT number, called_at, ST_Y(location::geometry), ST_X(location::geometry)
		FROM safety.emergency_calls WHERE incident_id = $1::uuid ORDER BY called_at`, id)
	if err != nil {
		return nil, err
	}
	d.Calls = []Call{}
	for rows.Next() {
		var c Call
		var lat, lng sql.NullFloat64
		if err := rows.Scan(&c.Number, &c.At, &lat, &lng); err != nil {
			rows.Close()
			return nil, err
		}
		if lat.Valid {
			c.Where = &Fix{Lat: lat.Float64, Lng: lng.Float64, At: c.At}
		}
		d.Calls = append(d.Calls, c)
	}
	rows.Close()
	if d.BookingID != nil {
		var b BookingInfo
		var tp, bp sql.NullString
		var tr, br string
		err := s.pool.QueryRowContext(ctx, `
			SELECT b.id::text, b.reference, b.status, b.start_at, b.end_at,
			       t.id::text, t.display_name, t.phone_e164, array_to_json(t.roles)::text,
			       u.id::text, u.display_name, u.phone_e164, array_to_json(u.roles)::text
			FROM booking.bookings b JOIN identity.users t ON t.id = b.traveller_id JOIN identity.users u ON u.id = b.buddy_id
			WHERE b.id = $1::uuid`, *d.BookingID).Scan(&b.ID, &b.Reference, &b.Status, &b.Start, &b.End,
			&b.Traveller.ID, &b.Traveller.DisplayName, &tp, &tr, &b.Buddy.ID, &b.Buddy.DisplayName, &bp, &br)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			_ = json.Unmarshal([]byte(tr), &b.Traveller.Roles)
			_ = json.Unmarshal([]byte(br), &b.Buddy.Roles)
			if tp.Valid {
				b.Traveller.Phone = &tp.String
			}
			if bp.Valid {
				b.Buddy.Phone = &bp.String
			}
			d.Booking = &b
		}
	}
	if _, err := s.pool.ExecContext(ctx, `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id)
		VALUES ($1::uuid, 'admin', 'sos.viewed', 'incident', $2)`, adminID, id); err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Service) trail(ctx context.Context, id string, span time.Duration, limit int) ([]Fix, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT ST_Y(location::geometry), ST_X(location::geometry), accuracy_m, at FROM safety.location_pings
		WHERE incident_id = $1::uuid AND at >= (SELECT coalesce(max(at), now()) FROM safety.location_pings WHERE incident_id = $1::uuid) - make_interval(secs => $2)
		ORDER BY at DESC LIMIT $3`, id, span.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Fix{}
	for rows.Next() {
		var f Fix
		var acc sql.NullFloat64
		if err := rows.Scan(&f.Lat, &f.Lng, &acc, &f.At); err != nil {
			return nil, err
		}
		if acc.Valid {
			f.AccuracyM = &acc.Float64
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// opsAction runs an ops change on an open incident and audits it.
func (s *Service) opsAction(ctx context.Context, adminID, id, action string, set string, args []any, meta map[string]string) error {
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRowContext(ctx, `SELECT status FROM safety.incidents WHERE id = $1::uuid FOR UPDATE`, id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != "open" {
			return &Error{Status: 409, Code: "incident-closed", Detail: "already resolved"}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE safety.incidents SET `+set+` WHERE id = $1::uuid`, append([]any{id}, args...)...); err != nil {
			return err
		}
		m, _ := json.Marshal(meta)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, metadata)
			VALUES ($1::uuid, 'admin', $2, 'incident', $3, $4::jsonb)`, adminID, action, id, string(m))
		return err
	})
	if err == nil {
		go s.tellOps(context.Background(), id, "sos.updated", false)
	}
	return err
}

// Acknowledge records that ops have the incident in hand; the user's app
// shows that support has seen it.
func (s *Service) Acknowledge(ctx context.Context, adminID, id string) error {
	err := s.opsAction(ctx, adminID, id, "sos.acknowledged",
		`acknowledged_at = coalesce(acknowledged_at, $2), acknowledged_by = coalesce(acknowledged_by, $3::uuid)`,
		[]any{s.now(), adminID}, nil)
	if err == nil {
		go s.tellUser(id, "Support has seen your SOS", "We're on it. Keep your phone with you.")
	}
	return err
}

// Escalate records that ops involved police or another service. Location
// of escalated incidents is kept beyond the usual 90 days.
func (s *Service) Escalate(ctx context.Context, adminID, id, note string) error {
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n < 5 || n > 1000 {
		return invalid("note", "must say who was contacted and when (5 to 1000 characters)")
	}
	return s.opsAction(ctx, adminID, id, "sos.escalated",
		`escalated_at = coalesce(escalated_at, $2), escalation_note = $3,
		 acknowledged_at = coalesce(acknowledged_at, $2), acknowledged_by = coalesce(acknowledged_by, $4::uuid)`,
		[]any{s.now(), note, adminID}, map[string]string{"note": note})
}

// OpsResolve closes an incident from the ops side.
func (s *Service) OpsResolve(ctx context.Context, adminID, id, outcome, note string) error {
	switch outcome {
	case "safe", "false_alarm", "handled":
	default:
		return invalid("outcome", "must be safe, false_alarm or handled")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(note)); n < 5 {
		return invalid("note", "must explain how it ended (at least 5 characters)")
	}
	if err := s.resolve(ctx, id, "ops", adminID, outcome, note); err != nil {
		return err
	}
	go s.tellUser(id, "SOS closed", "Support has closed your SOS. Press it again any time you need help.")
	return nil
}

func (s *Service) tellUser(id, title, body string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var user string
	if err := s.pool.QueryRowContext(ctx, `SELECT user_id::text FROM safety.incidents WHERE id = $1::uuid`, id).Scan(&user); err != nil {
		return
	}
	data := map[string]string{"incidentId": id, "kind": "sos.updated"}
	_ = s.notify.Live(ctx, []string{user}, "sos.updated", data)
	_ = s.notify.Push(ctx, []string{user}, title, body, data)
}
