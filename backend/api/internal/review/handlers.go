package review

import (
	"net/http"
	"strconv"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves reviews.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
	Kick     func()
}

// NewModule returns the review HTTP module.
func NewModule(s *Service, v *auth.Verifier) *Module { return &Module{svc: s, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	rt.Handle(http.MethodPut, "/v1/bookings/{id}/review", user(m.submit))
	rt.Handle(http.MethodGet, "/v1/bookings/{id}/reviews", user(m.forBooking))
	rt.HandleFunc(http.MethodGet, "/v1/buddies/{id}/reviews", m.forBuddy)
	rt.Handle(http.MethodPost, "/v1/admin/reviews/{id}/visibility", admin(m.visibility))
}

func pathID(w http.ResponseWriter, r *http.Request, what string) (string, bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, what+" not found")
		return "", false
	}
	return id, true
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func (m *Module) submit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "booking")
	if !ok {
		return
	}
	var in Input
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	rev, created, err := m.svc.Submit(r.Context(), me(r), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	if created && m.Kick != nil {
		m.Kick()
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, rev)
}

func (m *Module) forBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "booking")
	if !ok {
		return
	}
	p := auth.MustPrincipal(r.Context())
	list, err := m.svc.ForBooking(r.Context(), p.UserID, id, p.HasRole(auth.RoleAdmin))
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
}

// forBuddy is public: travellers browse reviews before signing in. The
// cursor is the createdAt of the last review seen.
func (m *Module) forBuddy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "buddy")
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	var before time.Time
	if c := q.Get("cursor"); c != "" {
		t, err := time.Parse(time.RFC3339Nano, c)
		if err != nil {
			fail(w, r, invalid("cursor", "is not a valid cursor"))
			return
		}
		before = t
	}
	list, sum, err := m.svc.ForBuddy(r.Context(), id, limit, before)
	if err != nil {
		fail(w, r, err)
		return
	}
	var next *string
	if l := limitOr(limit); len(list) == l {
		c := list[len(list)-1].CreatedAt.Format(time.RFC3339Nano)
		next = &c
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"summary": sum, "items": list, "page": map[string]any{"nextCursor": next}})
}

func limitOr(l int) int {
	if l <= 0 || l > 50 {
		return 20
	}
	return l
}

func (m *Module) visibility(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "review")
	if !ok {
		return
	}
	var b struct {
		Hidden *bool  `json:"hidden"`
		Note   string `json:"note"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if b.Hidden == nil {
		fail(w, r, invalid("hidden", "is required"))
		return
	}
	rev, err := m.svc.SetHidden(r.Context(), me(r), id, *b.Hidden, b.Note)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, rev)
}
