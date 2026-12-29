package booking

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"

	"travelbuddy/api/internal/messaging"
	"travelbuddy/api/internal/platform/db"
)

// Support actions from the admin panel. Each moves the booking through the
// same state machine as the app, records the admin as the actor, and
// notifies both sides through the usual events.

func adminNote(note string, required bool) (string, error) {
	note = strings.TrimSpace(note)
	n := utf8.RuneCountInString(note)
	if required && n < 5 {
		return "", invalid("note", "must explain the decision (at least 5 characters); both people see it")
	}
	if n > 500 {
		return "", invalid("note", "must be at most 500 characters")
	}
	return note, nil
}

// AdminCancel cancels a booking before the trip starts. A paid booking is
// refunded in full: support cancelled it, not the traveller.
func (e *Engine) AdminCancel(ctx context.Context, adminID, id, note string) error {
	note, err := adminNote(note, true)
	if err != nil {
		return err
	}
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		switch l.status {
		case StatusRequested, StatusAccepted, StatusConfirmed:
		default:
			return wrongState(l.status)
		}
		wasPaid := l.status == StatusConfirmed
		hoursBefore := l.start.Sub(e.now()).Hours()
		if err := e.move(ctx, tx, &l, "admin", adminID, StatusCancelled,
			`, cancel_reason = 'support', cancel_note = $3, cancelled_by = 'admin', closed_at = now()`,
			map[string]any{"reason": "support", "note": note}, note); err != nil {
			return err
		}
		if wasPaid && e.payments != nil {
			if err := e.payments.OnCancelled(ctx, tx, l.id, "admin", "support", hoursBefore); err != nil {
				return err
			}
		}
		return messaging.System(ctx, tx, l.id, "TravelBuddy support cancelled this trip: "+note)
	})
}

// AdminDecline turns down a request the buddy has not answered.
func (e *Engine) AdminDecline(ctx context.Context, adminID, id, note string) error {
	note, err := adminNote(note, true)
	if err != nil {
		return err
	}
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.status != StatusRequested {
			return wrongState(l.status)
		}
		if err := e.move(ctx, tx, &l, "admin", adminID, StatusDeclined,
			`, decline_reason = 'other', cancel_note = $3, closed_at = now()`,
			map[string]any{"reason": "support", "note": note}, note); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "TravelBuddy support declined this request: "+note)
	})
}

// AdminComplete marks a trip that is under way as completed, for when the
// buddy forgot to. Payment release follows as if the buddy had done it.
func (e *Engine) AdminComplete(ctx context.Context, adminID, id string) error {
	return db.InTx(ctx, e.pool, func(tx *sql.Tx) error {
		l, err := e.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.status != StatusInProgress {
			if l.status == StatusConfirmed {
				return conflict("not-started", "the trip has not started yet; it can be completed once it is under way")
			}
			return wrongState(l.status)
		}
		if err := e.move(ctx, tx, &l, "admin", adminID, StatusCompleted, `, completed_at = $3`, nil, e.now()); err != nil {
			return err
		}
		if err := e.completed(ctx, tx, l.id); err != nil {
			return err
		}
		return messaging.System(ctx, tx, l.id, "TravelBuddy support marked the trip complete.")
	})
}

// BuddyOf returns a booking's buddy, so support can accept on their behalf.
func (e *Engine) BuddyOf(ctx context.Context, id string) (string, error) {
	var buddy string
	err := e.pool.QueryRowContext(ctx, `SELECT buddy_id::text FROM booking.bookings WHERE id = platform.as_uuid($1)`, id).Scan(&buddy)
	if err == sql.ErrNoRows {
		return "", errBookingNotFound
	}
	return buddy, err
}
