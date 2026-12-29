package assistant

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

	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/metrics"
)

// Error is an assistant error with an HTTP mapping.
type Error struct {
	Status     int
	Code       string
	Detail     string
	Field      string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// HTTPProblem implements httpx.ClientError.
func (e *Error) HTTPProblem() (int, string, string, string) {
	return e.Status, e.Code, e.Detail, e.Field
}

func invalid(field, msg string) *Error {
	return &Error{Status: 422, Code: "validation-failed", Field: field, Detail: field + " " + msg}
}

var errSessionNotFound = &Error{Status: 404, Code: "not-found", Detail: "conversation not found"}

// Limits bound use per user and overall.
type Limits struct {
	PerMinute           int   // user messages per minute
	DailyMessages       int   // user messages per day (India date)
	UserDailyCostMicros int64 // model spend per user per day, US$ x 1e6
	DailyBudgetMicros   int64 // model spend for everyone per day
}

// DefaultLimits suit launch.
var DefaultLimits = Limits{PerMinute: 6, DailyMessages: 60, UserDailyCostMicros: 200_000, DailyBudgetMicros: 50_000_000}

// QuickAction is one of the assistant screen's six buttons.
type QuickAction struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Prompt string `json:"prompt"`
	Icon   string `json:"icon"`
}

var quickActions = []QuickAction{
	{"best_beaches", "Best beaches", "What are the best beaches in %s?", "beach_access"},
	{"must_visit", "Must visit places", "What are the must-visit places in %s?", "place"},
	{"plan_itinerary", "Plan itinerary", "Plan a one-day itinerary in %s for me.", "route"},
	{"cab_fare", "Show cab fare", "What do cabs and autos cost from the city centre to the main sights in %s?", "local_taxi"},
	{"food", "Food recommendations", "What and where should I eat in %s?", "restaurant"},
	{"find_buddies", "Find travel buddies", "Find me a verified travel buddy in %s.", "people"},
}

// QuickActions returns the buttons for a city.
func QuickActions(cityName string) []QuickAction {
	out := make([]QuickAction, len(quickActions))
	for i, q := range quickActions {
		q.Prompt = fmt.Sprintf(q.Prompt, cityName)
		out[i] = q
	}
	return out
}

// Service runs conversations.
type Service struct {
	pool    *sql.DB
	catalog *catalog.Service
	ai      *AIClient
	limits  Limits
	log     *slog.Logger
	now     func() time.Time
}

// NewService returns the assistant service.
func NewService(pool *sql.DB, c *catalog.Service, ai *AIClient, l Limits, log *slog.Logger) *Service {
	return &Service{pool: pool, catalog: c, ai: ai, limits: l, log: log, now: time.Now}
}

// Session is a conversation.
type Session struct {
	ID            string    `json:"id"`
	City          string    `json:"city"`
	Area          string    `json:"area"`
	Title         string    `json:"title"`
	CreatedAt     time.Time `json:"createdAt"`
	LastMessageAt time.Time `json:"lastMessageAt"`
	Messages      []Message `json:"messages,omitempty"`
}

// Message is one turn.
type Message struct {
	ID          string          `json:"id"`
	Role        string          `json:"role"`
	Content     string          `json:"content"`
	QuickAction *string         `json:"quickAction"`
	Cards       json.RawMessage `json:"cards"`
	Status      string          `json:"status"`
	Feedback    *string         `json:"feedback"` // up | down, on assistant turns
	CreatedAt   time.Time       `json:"createdAt"`
}

// CreateSession starts a conversation about a city (and optionally an area
// of it, from the app's location picker).
func (s *Service) CreateSession(ctx context.Context, userID, citySlug, area string) (*Session, error) {
	if citySlug == "" {
		citySlug = s.catalog.DefaultCity
	}
	city, err := s.catalog.City(ctx, strings.ToLower(citySlug))
	if err != nil {
		return nil, invalid("city", "is not a city TravelBuddy covers")
	}
	area = strings.TrimSpace(area)
	if utf8.RuneCountInString(area) > 80 {
		return nil, invalid("area", "must be at most 80 characters")
	}
	var id string
	if err := s.pool.QueryRowContext(ctx, `
		INSERT INTO assistant.sessions (user_id, city_id, area) VALUES ($1::uuid, $2::uuid, $3) RETURNING id::text`,
		userID, city.ID, area).Scan(&id); err != nil {
		return nil, err
	}
	return s.Session(ctx, userID, id)
}

// Sessions lists the user's conversations, most recent first.
func (s *Service) Sessions(ctx context.Context, userID string) ([]Session, error) {
	rows, err := s.pool.QueryContext(ctx, `
		SELECT s.id::text, c.slug::text, s.area, s.title, s.created_at, s.last_message_at
		FROM assistant.sessions s JOIN catalog.cities c ON c.id = s.city_id
		WHERE s.user_id = $1::uuid ORDER BY s.last_message_at DESC LIMIT 50`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var x Session
		if err := rows.Scan(&x.ID, &x.City, &x.Area, &x.Title, &x.CreatedAt, &x.LastMessageAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Session returns a conversation with its messages.
func (s *Service) Session(ctx context.Context, userID, id string) (*Session, error) {
	var x Session
	var owner string
	err := s.pool.QueryRowContext(ctx, `
		SELECT s.id::text, s.user_id::text, c.slug::text, s.area, s.title, s.created_at, s.last_message_at
		FROM assistant.sessions s JOIN catalog.cities c ON c.id = s.city_id WHERE s.id = $1::uuid`, id).
		Scan(&x.ID, &owner, &x.City, &x.Area, &x.Title, &x.CreatedAt, &x.LastMessageAt)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != userID) {
		return nil, errSessionNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT m.id::text, m.role, m.content, m.quick_action, m.cards::text, m.status, f.rating, m.created_at
		FROM assistant.messages m LEFT JOIN assistant.feedback f ON f.message_id = m.id
		WHERE m.session_id = $1::uuid ORDER BY m.created_at, m.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	x.Messages = []Message{}
	for rows.Next() {
		var m Message
		var cards string
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.QuickAction, &cards, &m.Status, &m.Feedback, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.Cards = json.RawMessage(cards)
		x.Messages = append(x.Messages, m)
	}
	return &x, rows.Err()
}

// DeleteSession forgets a conversation.
func (s *Service) DeleteSession(ctx context.Context, userID, id string) error {
	_, err := s.pool.ExecContext(ctx, `DELETE FROM assistant.sessions WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	return err
}

// Stream receives what to send to the app as the reply is produced.
type Stream interface {
	Send(event string, data any) error
}

// SendInput is a user's message.
type SendInput struct {
	Text        string `json:"text"`
	QuickAction string `json:"quickAction"`
}

// Prepare checks limits and stores the user's message. It runs before the
// response turns into a stream, so a refusal is a normal problem response.
func (s *Service) Prepare(ctx context.Context, userID, sessionID string, in SendInput) (*turn, error) {
	in.Text = strings.TrimSpace(in.Text)
	var city catalog.City
	var area, owner, citySlug, userName string
	err := s.pool.QueryRowContext(ctx, `
		SELECT s.user_id::text, c.slug::text, s.area, u.display_name FROM assistant.sessions s
		JOIN catalog.cities c ON c.id = s.city_id JOIN identity.users u ON u.id = s.user_id WHERE s.id = $1::uuid`, sessionID).
		Scan(&owner, &citySlug, &area, &userName)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != userID) {
		return nil, errSessionNotFound
	}
	if err != nil {
		return nil, err
	}
	if city, err = s.catalog.City(ctx, citySlug); err != nil {
		return nil, err
	}
	if in.QuickAction != "" {
		found := false
		for _, q := range QuickActions(city.Name) {
			if q.ID == in.QuickAction {
				found = true
				if in.Text == "" {
					in.Text = q.Prompt
				}
			}
		}
		if !found {
			return nil, invalid("quickAction", "is not one of the quick actions")
		}
	}
	if n := utf8.RuneCountInString(in.Text); n < 1 || n > 1000 {
		return nil, invalid("text", "must be 1 to 1000 characters")
	}
	t := &turn{sessionID: sessionID, userID: userID, city: city, area: area, userName: userName, text: in.Text, quick: in.QuickAction,
		history: []ChatTurn{}}
	day := s.now().In(time.FixedZone("IST", 19800)).Format("2006-01-02")
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		// Serialise one user's sends so the limits hold under parallel taps.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('assistant:' || $1))`, userID); err != nil {
			return err
		}
		var lastMinute int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM assistant.messages WHERE user_id = $1::uuid AND role = 'user' AND created_at > $2`,
			userID, s.now().Add(-time.Minute)).Scan(&lastMinute); err != nil {
			return err
		}
		if lastMinute >= s.limits.PerMinute {
			return &Error{Status: 429, Code: "rate-limited", Detail: "slow down a little: try again in a minute", RetryAfter: time.Minute}
		}
		var msgs int
		var cost, all int64
		if err := tx.QueryRowContext(ctx, `
			SELECT coalesce((SELECT messages FROM assistant.usage_daily WHERE user_id = $1::uuid AND day = $2::date), 0),
			       coalesce((SELECT cost_micros FROM assistant.usage_daily WHERE user_id = $1::uuid AND day = $2::date), 0),
			       coalesce((SELECT sum(cost_micros) FROM assistant.usage_daily WHERE day = $2::date), 0)`, userID, day).
			Scan(&msgs, &cost, &all); err != nil {
			return err
		}
		switch {
		case msgs >= s.limits.DailyMessages || cost >= s.limits.UserDailyCostMicros:
			return &Error{Status: 429, Code: "daily-limit", Detail: "you've reached today's assistant limit; it resets at midnight", RetryAfter: time.Hour}
		case all >= s.limits.DailyBudgetMicros:
			s.log.Error("assistant daily budget reached", "spentMicros", all)
			return &Error{Status: 503, Code: "assistant-busy", Detail: "the assistant is resting for today; try again tomorrow", RetryAfter: time.Hour}
		}
		var quick any
		if t.quick != "" {
			quick = t.quick
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO assistant.messages (session_id, user_id, role, content, quick_action, created_at)
			VALUES ($1::uuid, $2::uuid, 'user', $3, $4, $5) RETURNING id::text`, sessionID, userID, in.Text, quick, s.now()).Scan(&t.userMsgID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO assistant.usage_daily (user_id, day, messages) VALUES ($1::uuid, $2::date, 1)
			ON CONFLICT (user_id, day) DO UPDATE SET messages = assistant.usage_daily.messages + 1`, userID, day)
		return err
	})
	if err != nil {
		return nil, err
	}
	// Recent history, oldest first, without the message just stored.
	rows, err := s.pool.QueryContext(ctx, `
		SELECT role, content FROM (
			SELECT role, content, created_at, id FROM assistant.messages
			WHERE session_id = $1::uuid AND id <> $2::uuid AND status IN ('complete', 'stopped') AND content <> ''
			ORDER BY created_at DESC, id DESC LIMIT 12) x ORDER BY created_at, id`, sessionID, t.userMsgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h ChatTurn
		if err := rows.Scan(&h.Role, &h.Content); err != nil {
			return nil, err
		}
		if len(h.Content) > 2000 {
			h.Content = h.Content[:2000]
		}
		t.history = append(t.history, h)
	}
	return t, rows.Err()
}

type turn struct {
	sessionID, userID, userMsgID, area, userName, text, quick string
	city                                                      catalog.City
	history                                                   []ChatTurn
}

// MaxCards caps the cards kept with one reply.
const MaxCards = 12

// Answer streams the reply to a prepared turn and stores it.
func (s *Service) Answer(ctx context.Context, t *turn, out Stream) error {
	started := time.Now()
	var text strings.Builder
	cards := []json.RawMessage{}
	var done struct {
		Model        string          `json:"model"`
		InputTokens  int             `json:"inputTokens"`
		OutputTokens int             `json:"outputTokens"`
		CostMicros   int64           `json:"costMicros"`
		ToolCalls    json.RawMessage `json:"toolCalls"`
		Blocked      bool            `json:"blocked"`
	}
	status := "complete"
	gotDone := false
	clientGone := false
	aiCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err := s.ai.Chat(aiCtx, ChatRequest{SessionID: t.sessionID, UserID: t.userID, City: ChatCity{t.city.Slug, t.city.Name},
		Area: t.area, History: t.history, Message: t.text, QuickAction: t.quick, Now: s.now(), UserName: firstWord(t.userName),
		Language: i18n.From(ctx)},
		func(e Event) error {
			var send any = e.Data
			switch e.Name {
			case "delta":
				var d struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(e.Data, &d) != nil {
					return nil
				}
				text.WriteString(d.Text)
			case "card":
				if len(cards) >= MaxCards {
					return nil
				}
				cards = append(cards, e.Data)
			case "status":
			case "done":
				gotDone = true
				_ = json.Unmarshal(e.Data, &done)
				return nil // our own done follows, once stored
			case "error":
				status = "failed"
			default:
				return nil
			}
			if err := out.Send(e.Name, send); err != nil {
				clientGone = true
				return err
			}
			return nil
		})
	switch {
	case clientGone || ctx.Err() != nil:
		status = "stopped"
	case err != nil:
		s.log.Error("assistant reply failed", "session", t.sessionID, "error", err)
		status = "failed"
	case !gotDone && status == "complete":
		status = "failed"
	case done.Blocked:
		status = "blocked"
	}
	if status == "failed" && text.Len() == 0 {
		_ = out.Send("error", map[string]string{"code": "assistant-unavailable",
			"message": "The assistant couldn't answer just now. Please try again."})
	}
	metrics.Count("AssistantReplies", 1, "Status", status)
	metrics.Observe("AssistantLatency", "Milliseconds", float64(time.Since(started).Milliseconds()))
	toolCalls := done.ToolCalls
	if len(toolCalls) == 0 {
		toolCalls = json.RawMessage("[]")
	}
	cardsJSON, _ := json.Marshal(cards)
	// Store even if the client left: the reply was paid for.
	storeCtx, storeCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer storeCancel()
	var msgID string
	day := s.now().In(time.FixedZone("IST", 19800)).Format("2006-01-02")
	err = db.InTx(storeCtx, s.pool, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(storeCtx, `
			INSERT INTO assistant.messages (session_id, user_id, role, content, cards, tool_calls, status, model,
			                                input_tokens, output_tokens, cost_micros, latency_ms, created_at)
			VALUES ($1::uuid, $2::uuid, 'assistant', $3, $4::jsonb, $5::jsonb, $6, $7, $8, $9, $10, $11, $12) RETURNING id::text`,
			t.sessionID, t.userID, truncate(text.String(), 20000), string(cardsJSON), string(toolCalls), status, done.Model,
			done.InputTokens, done.OutputTokens, done.CostMicros, int(time.Since(started).Milliseconds()), s.now().Add(time.Millisecond)).Scan(&msgID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(storeCtx, `
			UPDATE assistant.sessions SET last_message_at = $2,
			       title = CASE WHEN title = '' THEN left($3, 60) ELSE title END WHERE id = $1::uuid`,
			t.sessionID, s.now(), t.text); err != nil {
			return err
		}
		_, err := tx.ExecContext(storeCtx, `
			UPDATE assistant.usage_daily SET cost_micros = cost_micros + $3 WHERE user_id = $1::uuid AND day = $2::date`,
			t.userID, day, done.CostMicros)
		return err
	})
	if err != nil {
		return err
	}
	if !clientGone {
		_ = out.Send("done", map[string]string{"messageId": msgID, "userMessageId": t.userMsgID, "status": status})
	}
	return nil
}

// FeedbackInput is a thumbs up or down.
type FeedbackInput struct {
	Rating  string `json:"rating"`
	Reason  string `json:"reason"`
	Comment string `json:"comment"`
}

// Feedback records the user's rating of an assistant reply.
func (s *Service) Feedback(ctx context.Context, userID, messageID string, in FeedbackInput) error {
	if in.Rating != "up" && in.Rating != "down" {
		return invalid("rating", "must be up or down")
	}
	switch in.Reason {
	case "", "wrong", "unhelpful", "unsafe", "outdated", "other":
	default:
		return invalid("reason", "must be wrong, unhelpful, unsafe, outdated or other")
	}
	if utf8.RuneCountInString(in.Comment) > 1000 {
		return invalid("comment", "must be at most 1000 characters")
	}
	var owner, role string
	err := s.pool.QueryRowContext(ctx, `SELECT user_id::text, role FROM assistant.messages WHERE id = $1::uuid`, messageID).Scan(&owner, &role)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (owner != userID || role != "assistant")) {
		return &Error{Status: 404, Code: "not-found", Detail: "reply not found"}
	}
	if err != nil {
		return err
	}
	var reason any
	if in.Reason != "" {
		reason = in.Reason
	}
	_, err = s.pool.ExecContext(ctx, `
		INSERT INTO assistant.feedback (message_id, user_id, rating, reason, comment) VALUES ($1::uuid, $2::uuid, $3, $4, $5)
		ON CONFLICT (message_id) DO UPDATE SET rating = EXCLUDED.rating, reason = EXCLUDED.reason, comment = EXCLUDED.comment, updated_at = now()`,
		messageID, userID, in.Rating, reason, strings.TrimSpace(in.Comment))
	return err
}

// Stats summarises recent use for admins.
type Stats struct {
	Day           string  `json:"day"`
	Users         int     `json:"users"`
	Messages      int     `json:"messages"`
	CostUSD       float64 `json:"costUsd"`
	ThumbsUp      int     `json:"thumbsUp"`
	ThumbsDown    int     `json:"thumbsDown"`
	Failed        int     `json:"failedReplies"`
	Blocked       int     `json:"blockedReplies"`
	MedianLatency int     `json:"medianLatencyMs"`
}

// DailyStats returns the last n days, newest first.
func (s *Service) DailyStats(ctx context.Context, days int) ([]Stats, error) {
	if days <= 0 || days > 90 {
		days = 14
	}
	rows, err := s.pool.QueryContext(ctx, `
		WITH d AS (SELECT (now() AT TIME ZONE 'Asia/Kolkata')::date - g AS day FROM generate_series(0, $1 - 1) g)
		SELECT to_char(d.day, 'YYYY-MM-DD'),
		       (SELECT count(DISTINCT user_id) FROM assistant.usage_daily u WHERE u.day = d.day),
		       coalesce((SELECT sum(messages) FROM assistant.usage_daily u WHERE u.day = d.day), 0),
		       coalesce((SELECT sum(cost_micros) FROM assistant.usage_daily u WHERE u.day = d.day), 0),
		       (SELECT count(*) FROM assistant.feedback f WHERE (f.created_at AT TIME ZONE 'Asia/Kolkata')::date = d.day AND rating = 'up'),
		       (SELECT count(*) FROM assistant.feedback f WHERE (f.created_at AT TIME ZONE 'Asia/Kolkata')::date = d.day AND rating = 'down'),
		       (SELECT count(*) FROM assistant.messages m WHERE (m.created_at AT TIME ZONE 'Asia/Kolkata')::date = d.day AND m.status = 'failed'),
		       (SELECT count(*) FROM assistant.messages m WHERE (m.created_at AT TIME ZONE 'Asia/Kolkata')::date = d.day AND m.status = 'blocked'),
		       coalesce((SELECT percentile_disc(0.5) WITHIN GROUP (ORDER BY latency_ms) FROM assistant.messages m
		                 WHERE (m.created_at AT TIME ZONE 'Asia/Kolkata')::date = d.day AND m.role = 'assistant'), 0)
		FROM d ORDER BY d.day DESC`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Stats{}
	for rows.Next() {
		var x Stats
		var micros int64
		if err := rows.Scan(&x.Day, &x.Users, &x.Messages, &micros, &x.ThumbsUp, &x.ThumbsDown, &x.Failed, &x.Blocked, &x.MedianLatency); err != nil {
			return nil, err
		}
		x.CostUSD = float64(micros) / 1e6
		out = append(out, x)
	}
	return out, rows.Err()
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}
