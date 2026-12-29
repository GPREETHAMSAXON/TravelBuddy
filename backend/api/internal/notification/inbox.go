package notification

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Item is one in-app notification (the bell).
type Item struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	Title     string            `json:"title"`
	Body      string            `json:"body"`
	Data      map[string]string `json:"data"`
	CreatedAt time.Time         `json:"createdAt"`
	Read      bool              `json:"read"`
}

// Inbox serves GET /v1/notifications and marking them read.
type Inbox struct {
	pool     *sql.DB
	verifier *auth.Verifier
}

// NewInbox returns the notifications HTTP module.
func NewInbox(pool *sql.DB, v *auth.Verifier) *Inbox { return &Inbox{pool: pool, verifier: v} }

// Register implements server.Module.
func (i *Inbox) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(i.verifier)(h) }
	rt.Handle(http.MethodGet, "/v1/notifications", user(i.list))
	rt.Handle(http.MethodPost, "/v1/notifications/read", user(i.read))
}

func (i *Inbox) list(w http.ResponseWriter, r *http.Request) {
	uid := auth.MustPrincipal(r.Context()).UserID
	before := r.URL.Query().Get("before")
	if before != "" && !httpx.ValidUUID(before) {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "validation-failed", "before must be a notification ID")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	items, unread, more, err := i.fetch(r.Context(), uid, before, limit)
	if err != nil {
		httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "unread": unread, "hasMore": more})
}

func (i *Inbox) fetch(ctx context.Context, uid, before string, limit int) ([]Item, int, bool, error) {
	var unread int
	if err := i.pool.QueryRowContext(ctx, `SELECT count(*) FROM platform.notifications WHERE user_id = $1::uuid AND read_at IS NULL`, uid).Scan(&unread); err != nil {
		return nil, 0, false, err
	}
	rows, err := i.pool.QueryContext(ctx, `
		SELECT id::text, kind, title, body, data::text, created_at, read_at IS NOT NULL
		FROM platform.notifications WHERE user_id = $1::uuid AND ($2 = '' OR id < $2::uuid)
		ORDER BY id DESC LIMIT $3`, uid, before, limit+1)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()
	items := []Item{}
	for rows.Next() {
		var it Item
		var data string
		if err := rows.Scan(&it.ID, &it.Kind, &it.Title, &it.Body, &data, &it.CreatedAt, &it.Read); err != nil {
			return nil, 0, false, err
		}
		_ = json.Unmarshal([]byte(data), &it.Data)
		items = append(items, it)
	}
	more := len(items) > limit
	if more {
		items = items[:limit]
	}
	return items, unread, more, rows.Err()
}

func (i *Inbox) read(w http.ResponseWriter, r *http.Request) {
	uid := auth.MustPrincipal(r.Context()).UserID
	var b struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if !b.All && (len(b.IDs) == 0 || len(b.IDs) > 100) {
		httpx.Error(w, r, http.StatusUnprocessableEntity, "validation-failed", "send ids (1 to 100) or all: true")
		return
	}
	for _, id := range b.IDs {
		if !httpx.ValidUUID(id) {
			httpx.Error(w, r, http.StatusUnprocessableEntity, "validation-failed", "ids must be notification IDs")
			return
		}
	}
	ids, _ := json.Marshal(b.IDs)
	_, err := i.pool.ExecContext(r.Context(), `
		UPDATE platform.notifications SET read_at = now()
		WHERE user_id = $1::uuid AND read_at IS NULL
		  AND ($2 OR id IN (SELECT json_array_elements_text($3::json)::uuid))`, uid, b.All, string(ids))
	if err != nil {
		httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
