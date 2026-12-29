package notification

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"travelbuddy/api/internal/platform/i18n"
	"unicode/utf8"

	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/metrics"
)

// Realtime delivers live events to connected devices.
type Realtime interface {
	Send(ctx context.Context, to []string, kind string, data any) error
}

// ChatMessages loads a chat message for delivery (messaging module).
type ChatMessages interface {
	ForDelivery(ctx context.Context, msgID string) (msg any, senderName, body string, err error)
}

// Dispatcher publishes outbox rows: in-app notifications, push and live
// events. Rows are claimed with SKIP LOCKED, so several API instances can
// run it at once; delivery is at least once.
type Dispatcher struct {
	pool     *sql.DB
	push     Push
	realtime Realtime
	chat     ChatMessages
	log      *slog.Logger
	kick     chan struct{}
}

// NewDispatcher wires the dispatcher.
func NewDispatcher(pool *sql.DB, push Push, rt Realtime, chat ChatMessages, log *slog.Logger) *Dispatcher {
	return &Dispatcher{pool: pool, push: push, realtime: rt, chat: chat, log: log, kick: make(chan struct{}, 1)}
}

// Kick asks for an immediate pass (after a commit that queued something).
func (d *Dispatcher) Kick() {
	select {
	case d.kick <- struct{}{}:
	default:
	}
}

// Run processes the outbox until ctx ends.
func (d *Dispatcher) Run(ctx context.Context) {
	for {
		for {
			n, err := d.RunOnce(ctx)
			if err != nil && ctx.Err() == nil {
				d.log.Error("outbox pass failed", "error", err)
			}
			if n == 0 || err != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-d.kick:
		case <-time.After(2 * time.Second):
		}
	}
}

const maxAttempts = 10

// RunOnce handles one batch and reports how many rows it took.
func (d *Dispatcher) RunOnce(ctx context.Context) (int, error) {
	n := 0
	err := db.InTx(ctx, d.pool, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, topic, payload::text, attempts FROM platform.outbox
			WHERE published_at IS NULL AND available_at <= now()
			ORDER BY available_at, id LIMIT 20 FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		type row struct {
			id, topic, payload string
			attempts           int
		}
		var batch []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.topic, &r.payload, &r.attempts); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, r)
		}
		rows.Close()
		n = len(batch)
		for _, r := range batch {
			herr := d.handle(ctx, tx, r.id, r.topic, []byte(r.payload))
			if herr == nil {
				if _, err := tx.ExecContext(ctx, `UPDATE platform.outbox SET published_at = now(), attempts = attempts + 1 WHERE id = $1::uuid`, r.id); err != nil {
					return err
				}
				continue
			}
			d.log.Warn("outbox event failed", "id", r.id, "topic", r.topic, "attempt", r.attempts+1, "error", herr)
			metrics.Count("OutboxFailures", 1)
			giveUp := r.attempts+1 >= maxAttempts
			backoff := time.Duration(1<<min(r.attempts, 10)) * 5 * time.Second
			if _, err := tx.ExecContext(ctx, `
				UPDATE platform.outbox SET attempts = attempts + 1, last_error = $2,
				       available_at = now() + make_interval(secs => $3),
				       published_at = CASE WHEN $4 THEN now() END
				WHERE id = $1::uuid`, r.id, herr.Error(), backoff.Seconds(), giveUp); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

func (d *Dispatcher) handle(ctx context.Context, tx *sql.Tx, outboxID, topic string, payload []byte) error {
	switch {
	case strings.HasPrefix(topic, "booking."):
		return d.booking(ctx, tx, outboxID, payload)
	case topic == "chat.message":
		return d.chatMessage(ctx, tx, payload)
	case strings.HasPrefix(topic, "payment."), strings.HasPrefix(topic, "review."):
		return d.money(ctx, tx, outboxID, topic, payload)
	}
	return nil // other topics are for later phases
}

type bookingEvent struct {
	BookingID     string          `json:"bookingId"`
	Reference     string          `json:"reference"`
	From          string          `json:"from"`
	Status        string          `json:"status"`
	Actor         string          `json:"actor"`
	TravellerID   string          `json:"travellerId"`
	BuddyID       string          `json:"buddyId"`
	TravellerName string          `json:"travellerName"`
	BuddyName     string          `json:"buddyName"`
	StartLocal    string          `json:"startLocal"`
	Detail        json.RawMessage `json:"detail"`
}

// note is one message for one user: a message key ("notify.<key>.title" and
// ".body" in package i18n) and the body's arguments, written in the
// recipient's language when delivered.
type note struct {
	to   string
	key  string
	args []any
}

// bookingNotes decides who is told what. The status in the payload is the
// one the event moved to.
func bookingNotes(e bookingEvent, currentStatus string) []note {
	var detail struct {
		Reason  string `json:"reason"`
		Payment string `json:"payment"`
	}
	_ = json.Unmarshal(e.Detail, &detail)
	t, b := e.TravellerID, e.BuddyID
	other := func() string {
		if e.Actor == "buddy" {
			return t
		}
		return b
	}
	switch e.Status {
	case "requested":
		return []note{{b, "requested", []any{e.TravellerName, e.StartLocal}}}
	case "accepted":
		if currentStatus != "accepted" { // confirmed in the same step: one message is enough
			return nil
		}
		return []note{{t, "accepted", []any{e.BuddyName, e.StartLocal}}}
	case "confirmed":
		if detail.Payment == "paid" {
			return []note{
				{t, "paid_traveller", []any{e.BuddyName, e.StartLocal}},
				{b, "paid_buddy", []any{e.TravellerName, e.StartLocal}},
			}
		}
		return []note{{t, "confirmed", []any{e.BuddyName, e.StartLocal}}}
	case "declined":
		if detail.Reason == "buddy_booked" {
			return []note{{t, "buddy_booked", []any{e.BuddyName, e.StartLocal}}}
		}
		return []note{{t, "declined", []any{e.BuddyName, e.StartLocal}}}
	case "expired":
		return []note{
			{t, "expired_traveller", []any{e.BuddyName, e.StartLocal}},
			{b, "expired_buddy", []any{e.TravellerName, e.StartLocal}},
		}
	case "cancelled":
		who := e.TravellerName
		if e.Actor == "buddy" {
			who = e.BuddyName
		}
		if e.Actor == "system" || e.Actor == "admin" {
			return []note{{t, "cancelled_traveller", []any{e.StartLocal}}, {b, "cancelled_buddy", []any{e.StartLocal}}}
		}
		return []note{{other(), "cancelled_by", []any{who, e.StartLocal}}}
	case "in_progress":
		return []note{{t, "started", []any{e.BuddyName}}}
	case "completed":
		return []note{
			{t, "completed_traveller", []any{e.BuddyName}},
			{b, "completed_buddy", []any{e.TravellerName}},
		}
	case "disputed":
		return []note{{other(), "disputed", []any{e.Reference}}}
	}
	return nil
}

func (d *Dispatcher) booking(ctx context.Context, tx *sql.Tx, outboxID string, payload []byte) error {
	var e bookingEvent
	if err := json.Unmarshal(payload, &e); err != nil {
		return nil // malformed: nothing sensible to retry
	}
	var current string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM booking.bookings WHERE id = platform.as_uuid($1)`, e.BookingID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	// Both sides' screens refresh, whoever acted.
	live := map[string]string{"bookingId": e.BookingID, "reference": e.Reference, "status": current}
	if err := d.realtime.Send(ctx, []string{e.TravellerID, e.BuddyID}, "booking.updated", live); err != nil {
		return err
	}
	data := map[string]string{"bookingId": e.BookingID, "kind": "booking." + e.Status}
	return d.deliver(ctx, tx, outboxID, "booking."+e.Status, bookingNotes(e, current), data)
}

// deliver stores each note in the inbox (once per outbox event), sends it
// live and pushes it.
func (d *Dispatcher) deliver(ctx context.Context, tx *sql.Tx, outboxID, kind string, notes []note, data map[string]string) error {
	channel, link, actions := pushStyle(kind, data)
	stored := map[string]string{}
	for k, v := range data {
		stored[k] = v
	}
	if link != "" {
		stored["link"] = link // the bell opens the same screen as the push
	}
	raw, _ := json.Marshal(stored)
	for _, n := range notes {
		var locale string
		if err := tx.QueryRowContext(ctx, `SELECT locale FROM identity.users WHERE id = platform.as_uuid($1)`, n.to).Scan(&locale); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		title, body := i18n.T(locale, "notify."+n.key+".title"), i18n.T(locale, "notify."+n.key+".body", n.args...)
		var id string
		err := tx.QueryRowContext(ctx, `
			INSERT INTO platform.notifications (user_id, kind, title, body, data, outbox_id)
			VALUES ($1::uuid, $2, $3, $4, $5::jsonb, $6::uuid)
			ON CONFLICT (outbox_id, user_id) DO NOTHING RETURNING id::text`,
			n.to, kind, title, body, string(raw), outboxID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			continue // already delivered on an earlier attempt
		}
		if err != nil {
			return err
		}
		if err := d.realtime.Send(ctx, []string{n.to}, "notification",
			map[string]any{"id": id, "kind": kind, "title": title, "body": body, "data": data}); err != nil {
			return err
		}
		m := PushMessage{Title: title, Body: body, Data: data, ID: id, Channel: channel, Link: link, Actions: actions}
		if err := d.pushTo(ctx, tx, []string{n.to}, m); err != nil {
			return err
		}
	}
	return nil
}

// pushStyle picks the channel, the tap target and the buttons for an event.
func pushStyle(kind string, data map[string]string) (channel, link string, actions []PushAction) {
	trip := ""
	if id := data["bookingId"]; id != "" {
		trip = "tb://bookings/" + id
	}
	view := PushAction{ID: "view", Title: "View trip", Link: trip}
	switch kind {
	case "booking.requested":
		return "bookings", trip, []PushAction{{ID: "view", Title: "Review request", Link: trip}}
	case "booking.accepted":
		return "payments", trip, []PushAction{{ID: "pay", Title: "Pay now", Link: trip + "/pay"}, view}
	case "booking.confirmed", "payment.released", "payment.refund_issued":
		return "payments", trip, []PushAction{view}
	case "payment.failed":
		return "payments", trip, []PushAction{{ID: "retry", Title: "Try again", Link: trip + "/pay"}}
	case "booking.in_progress", "booking.completed":
		return "bookings", trip, []PushAction{view, {ID: "chat", Title: "Chat", Link: trip + "/chat"}}
	case "review.received":
		return "bookings", trip, nil
	}
	if trip == "" {
		return "bookings", "", nil
	}
	return "bookings", trip, []PushAction{view}
}

// rupees formats paise as ₹1,234 or ₹1,234.50.
func rupees(paise int64) string {
	r, p := paise/100, paise%100
	digits := fmt.Sprint(r)
	// Indian grouping: last three digits, then pairs.
	out := ""
	if len(digits) > 3 {
		out = "," + digits[len(digits)-3:]
		digits = digits[:len(digits)-3]
		for len(digits) > 2 {
			out = "," + digits[len(digits)-2:] + out
			digits = digits[:len(digits)-2]
		}
	} else {
		digits, out = "", digits
	}
	s := "₹" + digits + out
	if p != 0 {
		s += fmt.Sprintf(".%02d", p)
	}
	return s
}

// money handles payment and review events.
func (d *Dispatcher) money(ctx context.Context, tx *sql.Tx, outboxID, topic string, payload []byte) error {
	var p struct {
		BookingID   string `json:"bookingId"`
		TravellerID string `json:"travellerId"`
		BuddyID     string `json:"buddyId"`
		SubjectID   string `json:"subjectId"`
		Amount      int64  `json:"amount"`
		Rating      int    `json:"rating"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || p.BookingID == "" {
		return nil
	}
	var ref string
	if err := tx.QueryRowContext(ctx, `SELECT reference FROM booking.bookings WHERE id = platform.as_uuid($1)`, p.BookingID).Scan(&ref); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	var notes []note
	switch topic {
	case "payment.failed":
		notes = []note{{p.TravellerID, "payment_failed", []any{rupees(p.Amount), ref}}}
	case "payment.refund_issued":
		notes = []note{{p.TravellerID, "refund", []any{rupees(p.Amount), ref}}}
	case "payment.released":
		notes = []note{{p.BuddyID, "payout", []any{rupees(p.Amount), ref}}}
	case "review.received":
		notes = []note{{p.SubjectID, "review", []any{p.Rating, ref}}}
	default:
		return nil
	}
	return d.deliver(ctx, tx, outboxID, topic, notes, map[string]string{"bookingId": p.BookingID, "kind": topic})
}

func (d *Dispatcher) chatMessage(ctx context.Context, tx *sql.Tx, payload []byte) error {
	var p struct {
		ConversationID string   `json:"conversationId"`
		MessageID      string   `json:"messageId"`
		SenderID       string   `json:"senderId"`
		To             []string `json:"to"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil
	}
	msg, sender, body, err := d.chat.ForDelivery(ctx, p.MessageID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// The sender's other devices get it live too.
	if err := d.realtime.Send(ctx, p.To, "chat.message", map[string]any{"conversationId": p.ConversationID, "message": msg}); err != nil {
		return err
	}
	if p.SenderID == "" {
		return nil // system lines accompany a booking event that already pushed
	}
	var recipients []string
	for _, u := range p.To {
		if u != p.SenderID {
			recipients = append(recipients, u)
		}
	}
	if utf8.RuneCountInString(body) > 120 {
		body = string([]rune(body)[:117]) + "..."
	}
	link := "tb://chat/" + p.ConversationID
	return d.pushTo(ctx, tx, recipients, PushMessage{Title: sender, Body: body,
		Data:    map[string]string{"conversationId": p.ConversationID, "kind": "chat.message"},
		Channel: "chat", Link: link, Actions: []PushAction{{ID: "reply", Title: "Reply", Link: link}}})
}

// pushTo sends to all the users' devices and forgets dead tokens. Push
// failures are logged, not retried: the in-app notification and the live
// event already went out, and a late duplicate push is worse than none.
func (d *Dispatcher) pushTo(ctx context.Context, tx *sql.Tx, users []string, m PushMessage) error {
	if len(users) == 0 {
		return nil
	}
	ids, _ := json.Marshal(users)
	rows, err := tx.QueryContext(ctx, `
		SELECT fcm_token FROM identity.devices WHERE user_id IN (SELECT json_array_elements_text($1::json)::uuid)`, string(ids))
	if err != nil {
		return err
	}
	var tokens []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		tokens = append(tokens, t)
	}
	rows.Close()
	if len(tokens) == 0 {
		return nil
	}
	dead, err := d.push.Send(ctx, tokens, m)
	if err != nil {
		d.log.Warn("push failed", "error", err, "devices", len(tokens))
	}
	if len(dead) > 0 {
		b, _ := json.Marshal(dead)
		if _, err := tx.ExecContext(ctx, `DELETE FROM identity.devices WHERE fcm_token IN (SELECT json_array_elements_text($1::json))`, string(b)); err != nil {
			return err
		}
	}
	return nil
}

// Send stores one notification for a user outside any outbox event (offers,
// campaigns, reminders), shows it live and pushes it. It returns the inbox
// notification's ID.
func (d *Dispatcher) Send(ctx context.Context, userID, kind string, m PushMessage) (string, error) {
	stored := map[string]string{"kind": kind}
	for k, v := range m.Data {
		stored[k] = v
	}
	if m.Link != "" {
		stored["link"] = m.Link
	}
	if m.Image != "" {
		stored["image"] = m.Image
	}
	if len(m.Actions) > 0 {
		b, _ := json.Marshal(m.Actions)
		stored["actions"] = string(b)
	}
	raw, _ := json.Marshal(stored)
	tx, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var id string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO platform.notifications (user_id, kind, title, body, data)
		VALUES ($1::uuid, $2, $3, $4, $5::jsonb) RETURNING id::text`,
		userID, kind, m.Title, m.Body, string(raw)).Scan(&id); err != nil {
		return "", err
	}
	if err := d.realtime.Send(ctx, []string{userID}, "notification",
		map[string]any{"id": id, "kind": kind, "title": m.Title, "body": m.Body, "data": stored}); err != nil {
		return "", err
	}
	m.ID = id
	if m.Data == nil {
		m.Data = map[string]string{}
	}
	m.Data["kind"] = kind
	if err := d.pushTo(ctx, tx, []string{userID}, m); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

// PushUsers pushes one message to every device of the users, outside any
// outbox event (SOS alerts send at once).
func (d *Dispatcher) PushUsers(ctx context.Context, users []string, m PushMessage) error {
	tx, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := d.pushTo(ctx, tx, users, m); err != nil {
		return err
	}
	return tx.Commit()
}
