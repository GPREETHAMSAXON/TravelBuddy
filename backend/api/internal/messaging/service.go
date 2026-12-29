package messaging

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/media"
	"travelbuddy/api/internal/platform/db"
)

// Error is a client-facing failure.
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

var errNotFound = &Error{Status: 404, Code: "not-found", Detail: "conversation not found"}

// Service runs chat: one conversation per booking.
type Service struct {
	pool  *sql.DB
	media *media.Media
	now   func() time.Time
}

// NewService wires chat.
func NewService(pool *sql.DB, m *media.Media) *Service {
	return &Service{pool: pool, media: m, now: time.Now}
}

// Open creates the booking's conversation, inside the booking transaction.
func Open(ctx context.Context, q db.Querier, bookingID, travellerID, buddyID string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `
		INSERT INTO messaging.conversations (booking_id, traveller_id, buddy_id)
		VALUES ($1::uuid, $2::uuid, $3::uuid) RETURNING id::text`, bookingID, travellerID, buddyID).Scan(&id)
	return id, err
}

// System adds an automatic message ("Ravi accepted the trip") inside the
// booking transaction, and queues it for live delivery.
func System(ctx context.Context, q db.Querier, bookingID, text string) error {
	var convID, msgID, traveller, buddy string
	err := q.QueryRowContext(ctx, `
		WITH c AS (SELECT id, traveller_id, buddy_id FROM messaging.conversations WHERE booking_id = $1::uuid)
		INSERT INTO messaging.messages (conversation_id, body) SELECT id, $2 FROM c
		RETURNING conversation_id::text, id::text,
		          (SELECT traveller_id::text FROM c), (SELECT buddy_id::text FROM c)`, bookingID, text).
		Scan(&convID, &msgID, &traveller, &buddy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `UPDATE messaging.conversations SET last_message_at = now() WHERE id = $1::uuid`, convID); err != nil {
		return err
	}
	return queue(ctx, q, convID, msgID, "", []string{traveller, buddy})
}

func queue(ctx context.Context, q db.Querier, convID, msgID, senderID string, to []string) error {
	b, _ := json.Marshal(map[string]any{"conversationId": convID, "messageId": msgID, "senderId": senderID, "to": to})
	_, err := q.ExecContext(ctx, `
		INSERT INTO platform.outbox (topic, aggregate_type, aggregate_id, payload)
		VALUES ('chat.message', 'conversation', $1::uuid, $2::jsonb)`, convID, string(b))
	return err
}

// --- contact masking ------------------------------------------------------------

// Until a trip is confirmed, phone numbers, emails and links are hidden so
// people cannot move the deal off the platform before they are protected.
var contactPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`),
	regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`),
	regexp.MustCompile(`(?i)\b(?:wa\.me|t\.me|instagram\.com|facebook\.com)/\S+`),
	// 8+ digits, allowing spaces, dots, dashes, brackets and a leading +.
	regexp.MustCompile(`\+?\d(?:[\s.\-()]*\d){7,}`),
}

// Mask hides contact details and reports whether it changed anything.
func Mask(s string) (string, bool) {
	out := s
	for _, re := range contactPatterns {
		out = re.ReplaceAllString(out, "•••")
	}
	return out, out != s
}

// --- reading and sending --------------------------------------------------------

// Party is the other person in a conversation.
type Party struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"displayName"`
	AvatarURL   *string `json:"avatarUrl"`
	Role        string  `json:"role"` // traveller | buddy
}

// Message is one chat message. SenderID is null for system messages.
type Message struct {
	ID        string    `json:"id"`
	SenderID  *string   `json:"senderId"`
	Body      string    `json:"body"`
	Masked    bool      `json:"masked"`
	ClientID  *string   `json:"clientId"`
	CreatedAt time.Time `json:"createdAt"`
}

// Conversation is a chat in the inbox.
type Conversation struct {
	ID            string   `json:"id"`
	BookingID     string   `json:"bookingId"`
	Reference     string   `json:"bookingReference"`
	BookingStatus string   `json:"bookingStatus"`
	With          Party    `json:"with"`
	LastMessage   *Message `json:"lastMessage"`
	Unread        int      `json:"unread"`
	CanSend       bool     `json:"canSend"`
	ContactHidden bool     `json:"contactHidden"`
}

// Chat stays open while the trip is live and for a week after it ends.
const afterTrip = 7 * 24 * time.Hour

func canSend(status string, completedAt sql.NullTime, now time.Time) bool {
	switch status {
	case "requested", "accepted", "confirmed", "in_progress":
		return true
	case "completed", "disputed":
		return completedAt.Valid && now.Before(completedAt.Time.Add(afterTrip))
	}
	return false
}

func contactHidden(status string) bool {
	return status == "requested" || status == "accepted"
}

type convRow struct {
	id, bookingID, reference, status, traveller, buddy string
	completedAt                                        sql.NullTime
}

func (s *Service) load(ctx context.Context, q db.Querier, userID, convID string, lock bool) (convRow, error) {
	var r convRow
	sfx := ""
	if lock {
		sfx = " FOR SHARE OF b"
	}
	err := q.QueryRowContext(ctx, `
		SELECT c.id::text, b.id::text, b.reference, b.status, c.traveller_id::text, c.buddy_id::text, b.completed_at
		FROM messaging.conversations c JOIN booking.bookings b ON b.id = c.booking_id
		WHERE c.id = platform.as_uuid($1) AND platform.as_uuid($2) IN (c.traveller_id, c.buddy_id)`+sfx, convID, userID).
		Scan(&r.id, &r.bookingID, &r.reference, &r.status, &r.traveller, &r.buddy, &r.completedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, errNotFound
	}
	return r, err
}

// Conversations lists the user's chats, most recent first.
func (s *Service) Conversations(ctx context.Context, userID string) ([]Conversation, error) {
	rows, err := s.pool.QueryContext(ctx, `
		WITH mine AS (
		    -- Pick the page first, so the last-message and unread lookups
		    -- below run for 100 chats, not every chat a busy buddy has had.
		    SELECT * FROM messaging.conversations c
		    WHERE platform.as_uuid($1) IN (c.traveller_id, c.buddy_id)
		    ORDER BY coalesce(c.last_message_at, c.created_at) DESC
		    LIMIT 100)
		SELECT c.id::text, b.id::text, b.reference, b.status, b.completed_at,
		       CASE WHEN c.traveller_id::text = $1 THEN 'buddy' ELSE 'traveller' END,
		       o.id::text, o.display_name, coalesce(av.small_key, ''),
		       m.id::text, m.sender_id::text, m.body, m.masked, m.created_at,
		       (SELECT count(*) FROM messaging.messages x WHERE x.conversation_id = c.id
		          AND x.sender_id IS DISTINCT FROM $1::uuid
		          AND x.id > coalesce((SELECT last_read_id FROM messaging.reads r WHERE r.conversation_id = c.id AND r.user_id = $1::uuid),
		                              '00000000-0000-0000-0000-000000000000'))
		FROM mine c
		JOIN booking.bookings b ON b.id = c.booking_id
		JOIN identity.users o ON o.id = CASE WHEN c.traveller_id::text = $1 THEN c.buddy_id ELSE c.traveller_id END
		LEFT JOIN profile.avatars av ON av.user_id = o.id
		LEFT JOIN LATERAL (SELECT * FROM messaging.messages mm WHERE mm.conversation_id = c.id ORDER BY mm.id DESC LIMIT 1) m ON true
		ORDER BY coalesce(c.last_message_at, c.created_at) DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	now := s.now()
	for rows.Next() {
		var c Conversation
		var completed sql.NullTime
		var avatar string
		var mID, mSender, mBody sql.NullString
		var mMasked sql.NullBool
		var mAt sql.NullTime
		if err := rows.Scan(&c.ID, &c.BookingID, &c.Reference, &c.BookingStatus, &completed, &c.With.Role,
			&c.With.ID, &c.With.DisplayName, &avatar, &mID, &mSender, &mBody, &mMasked, &mAt, &c.Unread); err != nil {
			return nil, err
		}
		if avatar != "" {
			u := s.media.URL(ctx, avatar)
			c.With.AvatarURL = &u
		}
		if mID.Valid {
			m := Message{ID: mID.String, Body: mBody.String, Masked: mMasked.Bool, CreatedAt: mAt.Time}
			if mSender.Valid {
				m.SenderID = &mSender.String
			}
			c.LastMessage = &m
		}
		c.CanSend = canSend(c.BookingStatus, completed, now)
		c.ContactHidden = contactHidden(c.BookingStatus)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Messages returns up to limit messages before the given message ID,
// newest first.
func (s *Service) Messages(ctx context.Context, userID, convID, before string, limit int) ([]Message, bool, error) {
	if _, err := s.load(ctx, s.pool, userID, convID, false); err != nil {
		return nil, false, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT id::text, sender_id::text, body, masked, client_id, created_at FROM messaging.messages
		WHERE conversation_id = $1::uuid AND ($2 = '' OR id < $2::uuid)
		ORDER BY id DESC LIMIT $3`, convID, before, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		var sender, client sql.NullString
		if err := rows.Scan(&m.ID, &sender, &m.Body, &m.Masked, &client, &m.CreatedAt); err != nil {
			return nil, false, err
		}
		if sender.Valid {
			m.SenderID = &sender.String
		}
		if client.Valid {
			m.ClientID = &client.String
		}
		out = append(out, m)
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, rows.Err()
}

var clientIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// Send stores a message and queues it for live delivery and push. A retry
// with the same clientId returns the first copy.
func (s *Service) Send(ctx context.Context, userID, convID, body, clientID string) (Message, error) {
	body = strings.TrimSpace(body)
	if n := utf8.RuneCountInString(body); n < 1 || n > 2000 {
		return Message{}, &Error{Status: 422, Code: "validation-failed", Field: "body", Detail: "body must be 1 to 2000 characters"}
	}
	if clientID != "" && !clientIDRE.MatchString(clientID) {
		return Message{}, &Error{Status: 422, Code: "validation-failed", Field: "clientId", Detail: "clientId must be 8 to 64 letters, digits, - or _"}
	}
	var m Message
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		c, err := s.load(ctx, tx, userID, convID, true)
		if err != nil {
			return err
		}
		if clientID != "" {
			found, err := scanOne(tx.QueryRowContext(ctx, `
				SELECT id::text, sender_id::text, body, masked, client_id, created_at FROM messaging.messages
				WHERE conversation_id = $1::uuid AND sender_id = $2::uuid AND client_id = $3`, convID, userID, clientID))
			if err == nil {
				m = found
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if !canSend(c.status, c.completedAt, s.now()) {
			return &Error{Status: 409, Code: "conversation-closed", Detail: "this chat is closed because the trip is no longer active"}
		}
		var recent int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM messaging.messages WHERE sender_id = $1::uuid AND created_at > now() - interval '1 minute'`,
			userID).Scan(&recent); err != nil {
			return err
		}
		if recent >= 30 {
			return &Error{Status: 429, Code: "rate-limited", Detail: "too many messages; wait a minute"}
		}
		masked := false
		if contactHidden(c.status) {
			body, masked = Mask(body)
		}
		var cid any
		if clientID != "" {
			cid = clientID
		}
		m, err = scanOne(tx.QueryRowContext(ctx, `
			INSERT INTO messaging.messages (conversation_id, sender_id, body, masked, client_id)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)
			RETURNING id::text, sender_id::text, body, masked, client_id, created_at`, convID, userID, body, masked, cid))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE messaging.conversations SET last_message_at = now() WHERE id = $1::uuid`, convID); err != nil {
			return err
		}
		if err := s.markRead(ctx, tx, userID, convID, m.ID); err != nil {
			return err
		}
		return queue(ctx, tx, convID, m.ID, userID, []string{c.traveller, c.buddy})
	})
	return m, err
}

func scanOne(row *sql.Row) (Message, error) {
	var m Message
	var sender, client sql.NullString
	if err := row.Scan(&m.ID, &sender, &m.Body, &m.Masked, &client, &m.CreatedAt); err != nil {
		return m, err
	}
	if sender.Valid {
		m.SenderID = &sender.String
	}
	if client.Valid {
		m.ClientID = &client.String
	}
	return m, nil
}

func (s *Service) markRead(ctx context.Context, q db.Querier, userID, convID, msgID string) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO messaging.reads (conversation_id, user_id, last_read_id) VALUES ($1::uuid, $2::uuid, $3::uuid)
		ON CONFLICT (conversation_id, user_id) DO UPDATE
		SET last_read_id = greatest(messaging.reads.last_read_id, EXCLUDED.last_read_id), read_at = now()`,
		convID, userID, msgID)
	return err
}

// MarkRead records that the user has read up to msgID.
func (s *Service) MarkRead(ctx context.Context, userID, convID, msgID string) error {
	if _, err := s.load(ctx, s.pool, userID, convID, false); err != nil {
		return err
	}
	var ok bool
	if err := s.pool.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM messaging.messages WHERE id = platform.as_uuid($1) AND conversation_id = $2::uuid)`,
		msgID, convID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return &Error{Status: 422, Code: "validation-failed", Field: "lastReadId", Detail: "lastReadId is not a message in this conversation"}
	}
	return s.markRead(ctx, s.pool, userID, convID, msgID)
}

// ConversationFor returns the conversation ID of a booking the user is part of.
func (s *Service) ConversationFor(ctx context.Context, bookingID string) (string, error) {
	var id string
	err := s.pool.QueryRowContext(ctx, `SELECT id::text FROM messaging.conversations WHERE booking_id = $1::uuid`, bookingID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// MessageForDelivery loads a message with the sender's name, for push text.
func (s *Service) MessageForDelivery(ctx context.Context, msgID string) (Message, string, string, error) {
	var m Message
	var sender, client sql.NullString
	var senderName, bookingID string
	err := s.pool.QueryRowContext(ctx, `
		SELECT m.id::text, m.sender_id::text, m.body, m.masked, m.client_id, m.created_at,
		       coalesce(u.display_name, 'TravelBuddy'), c.booking_id::text
		FROM messaging.messages m JOIN messaging.conversations c ON c.id = m.conversation_id
		LEFT JOIN identity.users u ON u.id = m.sender_id
		WHERE m.id = platform.as_uuid($1)`, msgID).Scan(&m.ID, &sender, &m.Body, &m.Masked, &client, &m.CreatedAt, &senderName, &bookingID)
	if err != nil {
		return m, "", "", err
	}
	if sender.Valid {
		m.SenderID = &sender.String
	}
	if client.Valid {
		m.ClientID = &client.String
	}
	return m, senderName, bookingID, nil
}

// ForDelivery adapts MessageForDelivery for the notification dispatcher.
func (s *Service) ForDelivery(ctx context.Context, msgID string) (any, string, string, error) {
	m, sender, _, err := s.MessageForDelivery(ctx, msgID)
	return m, sender, m.Body, err
}
