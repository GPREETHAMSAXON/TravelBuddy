package engage

import (
	"database/sql"
	"net/http"
	"regexp"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves the user's notification preferences and records opens.
type Module struct {
	pool     *sql.DB
	verifier *auth.Verifier
}

// NewModule returns the HTTP module.
func NewModule(pool *sql.DB, v *auth.Verifier) *Module { return &Module{pool: pool, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	rt.Handle(http.MethodGet, "/v1/me/notification-preferences", user(m.getPrefs))
	rt.Handle(http.MethodPut, "/v1/me/notification-preferences", user(m.putPrefs))
	rt.Handle(http.MethodPost, "/v1/notifications/{notificationId}/opened", user(m.opened))
}

// Preferences is what a user chose. Bookings, payments and SOS are always
// sent and are not listed.
type Preferences struct {
	Chat       bool   `json:"chat"`
	Reminders  bool   `json:"reminders"`
	Offers     bool   `json:"offers"`
	MealIdeas  bool   `json:"mealIdeas"`
	QuietStart string `json:"quietStart"` // "22:00" India time
	QuietEnd   string `json:"quietEnd"`   // "08:00"; equal to quietStart = no quiet hours
}

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func toMinutes(s string) int {
	return (int(s[0]-'0')*10+int(s[1]-'0'))*60 + int(s[3]-'0')*10 + int(s[4]-'0')
}

func fromMinutes(n int) string {
	return string([]byte{byte('0' + n/600), byte('0' + n/60%10), ':', byte('0' + n%60/10), byte('0' + n%10)})
}

func (m *Module) getPrefs(w http.ResponseWriter, r *http.Request) {
	uid := auth.MustPrincipal(r.Context()).UserID
	p := Preferences{Chat: true, Reminders: true, Offers: true, MealIdeas: true}
	qs, qe := 1320, 480
	err := m.pool.QueryRowContext(r.Context(), `
		SELECT chat, reminders, offers, meal_ideas, quiet_start, quiet_end
		FROM engage.preferences WHERE user_id = $1::uuid`, uid).
		Scan(&p.Chat, &p.Reminders, &p.Offers, &p.MealIdeas, &qs, &qe)
	if err != nil && err != sql.ErrNoRows {
		httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
		return
	}
	p.QuietStart, p.QuietEnd = fromMinutes(qs), fromMinutes(qe)
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (m *Module) putPrefs(w http.ResponseWriter, r *http.Request) {
	uid := auth.MustPrincipal(r.Context()).UserID
	var p Preferences
	if prob := httpx.DecodeJSON(r, &p); prob != nil {
		httpx.WriteProblem(w, r, *prob)
		return
	}
	if !hhmm.MatchString(p.QuietStart) || !hhmm.MatchString(p.QuietEnd) {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "validation-failed", "quietStart and quietEnd must be times like 22:00")
		return
	}
	_, err := m.pool.ExecContext(r.Context(), `
		INSERT INTO engage.preferences (user_id, chat, reminders, offers, meal_ideas, quiet_start, quiet_end)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id) DO UPDATE SET chat = $2, reminders = $3, offers = $4, meal_ideas = $5,
			quiet_start = $6, quiet_end = $7`,
		uid, p.Chat, p.Reminders, p.Offers, p.MealIdeas, toMinutes(p.QuietStart), toMinutes(p.QuietEnd))
	if err != nil {
		httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

var actionRe = regexp.MustCompile(`^[a-z_]{1,24}$`)

// opened marks a notification read and records which button, if any, was
// tapped (for campaign and offer results).
func (m *Module) opened(w http.ResponseWriter, r *http.Request) {
	uid := auth.MustPrincipal(r.Context()).UserID
	id := r.PathValue("notificationId")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "validation-failed", "notificationId must be a notification ID")
		return
	}
	var b struct {
		Action string `json:"action"`
	}
	if r.ContentLength != 0 {
		if prob := httpx.DecodeJSON(r, &b); prob != nil {
			httpx.WriteProblem(w, r, *prob)
			return
		}
	}
	if b.Action != "" && !actionRe.MatchString(b.Action) {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "validation-failed", "action must be a button ID")
		return
	}
	ctx := r.Context()
	res, err := m.pool.ExecContext(ctx, `
		UPDATE platform.notifications SET read_at = coalesce(read_at, now())
		WHERE id = $1::uuid AND user_id = $2::uuid`, id, uid)
	if err != nil {
		httpx.Fail(w, r, err, logging.FromContext(ctx).Error)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Error(w, r, http.StatusNotFound, "not-found", "no such notification")
		return
	}
	if _, err := m.pool.ExecContext(ctx, `
		UPDATE engage.deliveries SET opened_at = coalesce(opened_at, now()),
			action = coalesce(nullif($3, ''), action)
		WHERE notification_id = $1::uuid AND user_id = $2::uuid`, id, uid, b.Action); err != nil {
		httpx.Fail(w, r, err, logging.FromContext(ctx).Error)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
