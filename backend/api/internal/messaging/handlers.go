package messaging

import (
	"net/http"
	"strconv"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Kicker wakes the outbox dispatcher so a message goes out at once rather
// than at the next poll.
type Kicker interface{ Kick() }

// Module serves chat.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
	kick     Kicker
}

// NewModule returns the chat HTTP module.
func NewModule(s *Service, v *auth.Verifier, k Kicker) *Module {
	return &Module{svc: s, verifier: v, kick: k}
}

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	rt.Handle(http.MethodGet, "/v1/conversations", user(m.list))
	rt.Handle(http.MethodGet, "/v1/conversations/{id}/messages", user(m.messages))
	rt.Handle(http.MethodPost, "/v1/conversations/{id}/messages", user(m.send))
	rt.Handle(http.MethodPost, "/v1/conversations/{id}/read", user(m.read))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func private(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, v)
}

func convID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "conversation not found")
		return "", false
	}
	return id, true
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	items, err := m.svc.Conversations(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": items})
}

func (m *Module) messages(w http.ResponseWriter, r *http.Request) {
	id, ok := convID(w, r)
	if !ok {
		return
	}
	before := r.URL.Query().Get("before")
	if before != "" && !httpx.ValidUUID(before) {
		fail(w, r, &Error{Status: 422, Code: "validation-failed", Field: "before", Detail: "before must be a message ID"})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, more, err := m.svc.Messages(r.Context(), me(r), id, before, limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": items, "hasMore": more})
}

func (m *Module) send(w http.ResponseWriter, r *http.Request) {
	id, ok := convID(w, r)
	if !ok {
		return
	}
	var b struct {
		Body     string `json:"body"`
		ClientID string `json:"clientId"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	msg, err := m.svc.Send(r.Context(), me(r), id, b.Body, b.ClientID)
	if err != nil {
		fail(w, r, err)
		return
	}
	if m.kick != nil {
		m.kick.Kick()
	}
	private(w, http.StatusCreated, msg)
}

func (m *Module) read(w http.ResponseWriter, r *http.Request) {
	id, ok := convID(w, r)
	if !ok {
		return
	}
	var b struct {
		LastReadID string `json:"lastReadId"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if err := m.svc.MarkRead(r.Context(), me(r), id, b.LastReadID); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
