package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves the assistant to the app.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
}

// NewModule returns the assistant HTTP module.
func NewModule(s *Service, v *auth.Verifier) *Module { return &Module{svc: s, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	rt.Handle(http.MethodGet, "/v1/assistant/quick-actions", user(m.quickActions))
	rt.Handle(http.MethodPost, "/v1/assistant/sessions", user(m.create))
	rt.Handle(http.MethodGet, "/v1/assistant/sessions", user(m.list))
	rt.Handle(http.MethodGet, "/v1/assistant/sessions/{id}", user(m.get))
	rt.Handle(http.MethodDelete, "/v1/assistant/sessions/{id}", user(m.remove))
	rt.Handle(http.MethodPost, "/v1/assistant/sessions/{id}/messages", user(m.send))
	rt.Handle(http.MethodPut, "/v1/assistant/messages/{id}/feedback", user(m.feedback))
	rt.Handle(http.MethodGet, "/v1/admin/assistant/stats", admin(m.stats))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if errors.As(err, &e) && e.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(e.RetryAfter.Seconds())))
	}
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func private(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, v)
}

func sessionID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "conversation not found")
		return "", false
	}
	return id, true
}

func (m *Module) quickActions(w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("city")
	if slug == "" {
		slug = m.svc.catalog.DefaultCity
	}
	city, err := m.svc.catalog.City(r.Context(), strings.ToLower(slug))
	if err != nil {
		fail(w, r, invalid("city", "is not a city TravelBuddy covers"))
		return
	}
	private(w, http.StatusOK, map[string]any{"items": QuickActions(city.Name)})
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var b struct {
		City string `json:"city"`
		Area string `json:"area"`
	}
	if r.ContentLength != 0 {
		if p := httpx.DecodeJSON(r, &b); p != nil {
			httpx.WriteProblem(w, r, *p)
			return
		}
	}
	s, err := m.svc.CreateSession(r.Context(), me(r), b.City, b.Area)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusCreated, s)
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	list, err := m.svc.Sessions(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": list})
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, ok := sessionID(w, r)
	if !ok {
		return
	}
	s, err := m.svc.Session(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, s)
}

func (m *Module) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := sessionID(w, r)
	if !ok {
		return
	}
	if err := m.svc.DeleteSession(r.Context(), me(r), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sse writes server-sent events, flushing each and pushing the write
// deadline out so a long reply isn't cut by the server's write timeout.
type sse struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func (s *sse) Send(event string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_ = s.rc.SetWriteDeadline(time.Now().Add(2 * time.Minute))
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b); err != nil {
		return err
	}
	return s.rc.Flush()
}

func (m *Module) send(w http.ResponseWriter, r *http.Request) {
	id, ok := sessionID(w, r)
	if !ok {
		return
	}
	var in SendInput
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	t, err := m.svc.Prepare(r.Context(), me(r), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	out := &sse{w: w, rc: http.NewResponseController(w)}
	_ = out.Send("start", map[string]string{"userMessageId": t.userMsgID})
	if err := m.svc.Answer(r.Context(), t, out); err != nil {
		logging.FromContext(r.Context()).Error("storing assistant reply failed", "error", err)
		_ = out.Send("error", map[string]string{"code": "internal-error", "message": "The reply could not be saved."})
	}
}

func (m *Module) feedback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "reply not found")
		return
	}
	var in FeedbackInput
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if err := m.svc.Feedback(r.Context(), me(r), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) stats(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	list, err := m.svc.DailyStats(r.Context(), days)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": list})
}
