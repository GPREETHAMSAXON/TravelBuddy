package safety

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"travelbuddy/api/internal/platform/metrics"
)

// MaxAttempts is how often one alert is tried before it is marked failed
// (about 4 minutes of retries).
const MaxAttempts = 10

// backoff after the nth failed attempt: quick at first, because the first
// seconds matter most.
func backoff(attempt int) time.Duration {
	steps := []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 5 * time.Second, 10 * time.Second,
		20 * time.Second, 40 * time.Second, 60 * time.Second, 120 * time.Second}
	if attempt-1 < len(steps) {
		return steps[attempt-1]
	}
	return 5 * time.Minute
}

// SendDue sends every alert that is due. Several instances may run it: each
// alert is claimed with SKIP LOCKED.
func (s *Service) SendDue(ctx context.Context) (int, error) {
	sent := 0
	for {
		n, more, err := s.sendBatch(ctx)
		sent += n
		if err != nil || !more {
			return sent, err
		}
	}
}

func (s *Service) sendBatch(ctx context.Context) (int, bool, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT id::text FROM safety.alerts WHERE status = 'pending' AND next_attempt_at <= $1
		ORDER BY kind DESC, next_attempt_at LIMIT 20`, s.now())
	if err != nil {
		return 0, false, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, false, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	sent := 0
	for _, id := range ids {
		ok, err := s.sendOne(ctx, id)
		if err != nil {
			return sent, false, err
		}
		if ok {
			sent++
		}
	}
	return sent, len(ids) == 20, nil
}

// sendOne sends one alert under a row lock, so two instances never send it
// twice. A failed send is retried with backoff.
func (s *Service) sendOne(ctx context.Context, id string) (bool, error) {
	tx, err := s.pool.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var a struct {
		incident, kind, channel, phone, name, owner, token string
		contactUser                                        sql.NullString
		attempts                                           int
		created                                            time.Time
	}
	err = tx.QueryRowContext(ctx, `
		SELECT a.incident_id::text, a.kind, a.channel, a.phone_e164, a.contact_user_id::text, a.attempts,
		       u.display_name, u.id::text, i.share_token, a.created_at
		FROM safety.alerts a JOIN safety.incidents i ON i.id = a.incident_id JOIN identity.users u ON u.id = i.user_id
		WHERE a.id = $1::uuid AND a.status = 'pending' AND a.next_attempt_at <= $2
		FOR UPDATE OF a SKIP LOCKED`, id, s.now()).
		Scan(&a.incident, &a.kind, &a.channel, &a.phone, &a.contactUser, &a.attempts, &a.name, &a.owner, &a.token, &a.created)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil // sent by someone else, or not due
	}
	if err != nil {
		return false, err
	}
	msg := Message{Kind: a.kind, Name: a.name, Link: s.link(a.token)}
	sendCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	switch a.channel {
	case "sms":
		err = s.sms.SendAlert(sendCtx, a.phone, msg)
	case "push":
		title, body := "SOS from "+a.name, a.name+" pressed SOS in TravelBuddy. Tap to see their live location."
		if a.kind == "all_clear" {
			title, body = a.name+" is safe", a.name+" has marked themselves safe."
		}
		err = s.notify.Push(sendCtx, []string{a.contactUser.String}, title, body,
			map[string]string{"kind": "sos." + a.kind, "incidentId": a.incident, "trackingUrl": msg.Link})
	}
	cancel()
	a.attempts++
	switch {
	case err == nil:
		if a.kind == "sos" { // from the press to this contact's alert leaving us
			metrics.Observe("SOSAlertDelay", "Seconds", s.now().Sub(a.created).Seconds(), "Channel", a.channel)
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE safety.alerts SET status = 'sent', attempts = $2, sent_at = $3, last_error = NULL WHERE id = $1::uuid`,
			id, a.attempts, s.now())
	case errors.Is(err, ErrNoSMSProvider) || a.attempts >= MaxAttempts:
		s.log.Error("SOS alert failed for good", "incident", a.incident, "channel", a.channel, "error", err)
		metrics.Count("SOSAlertFailed", 1, "Channel", a.channel)
		_, err = tx.ExecContext(ctx, `
			UPDATE safety.alerts SET status = 'failed', attempts = $2, last_error = $3 WHERE id = $1::uuid`,
			id, a.attempts, trim(err.Error()))
	default:
		s.log.Warn("SOS alert failed; retrying", "incident", a.incident, "channel", a.channel, "attempt", a.attempts, "error", err)
		_, err = tx.ExecContext(ctx, `
			UPDATE safety.alerts SET attempts = $2, last_error = $3, next_attempt_at = $4 WHERE id = $1::uuid`,
			id, a.attempts, trim(err.Error()), s.now().Add(backoff(a.attempts)))
	}
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func trim(s string) string {
	if len(s) > 500 {
		return s[:500]
	}
	return s
}

// NextAlertIn is how long until the next pending alert is due (capped).
func (s *Service) NextAlertIn(ctx context.Context, max time.Duration) time.Duration {
	var next sql.NullTime
	_ = s.pool.QueryRowContext(ctx, `SELECT min(next_attempt_at) FROM safety.alerts WHERE status = 'pending'`).Scan(&next)
	if !next.Valid {
		return max
	}
	d := next.Time.Sub(s.now())
	switch {
	case d < 50*time.Millisecond:
		return 50 * time.Millisecond
	case d > max:
		return max
	}
	return d
}

// RemindOps re-alerts ops about incidents nobody has acknowledged.
func (s *Service) RemindOps(ctx context.Context) (int, error) {
	rows, err := s.pool.QueryContext(ctx, `
		UPDATE safety.incidents SET ops_reminded_at = $1
		WHERE status = 'open' AND acknowledged_at IS NULL AND opened_at <= $2
		  AND (ops_reminded_at IS NULL OR ops_reminded_at <= $2)
		RETURNING id::text`, s.now(), s.now().Add(-RemindOpsAfter))
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		s.tellOps(ctx, id, "sos.unacknowledged", true)
	}
	return len(ids), nil
}

// PurgePings deletes location older than the retention period, except for
// escalated incidents (kept as evidence until ops clear them by hand).
func (s *Service) PurgePings(ctx context.Context) (int64, error) {
	res, err := s.pool.ExecContext(ctx, `
		DELETE FROM safety.location_pings p USING safety.incidents i
		WHERE p.incident_id = i.id AND i.escalated_at IS NULL AND p.at < $1`, s.now().Add(-PingRetention))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if _, err := s.pool.ExecContext(ctx, `
		UPDATE safety.incidents SET last_location = NULL, last_accuracy_m = NULL
		WHERE escalated_at IS NULL AND last_ping_at < $1 AND last_location IS NOT NULL`, s.now().Add(-PingRetention)); err != nil {
		return n, err
	}
	return n, nil
}

// LogSMS writes alerts to the log instead of sending them (local only).
type LogSMS struct{ Log *slog.Logger }

// ErrNoSMSProvider means no SMS service is set up, so the text was only
// logged. The alert is marked failed at once (no retries), so the app tells
// the user to text their contacts themselves instead of showing "Sent".
var ErrNoSMSProvider = errors.New("SMS is not set up on this server")

// SendAlert implements SMS.
func (l LogSMS) SendAlert(_ context.Context, to string, m Message) error {
	l.Log.Warn("DEV SOS SMS (not delivered)", "to", to, "message", m.Text())
	return ErrNoSMSProvider
}
