package matching

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves buddy discovery.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
}

// NewModule returns the matching HTTP module.
func NewModule(svc *Service, v *auth.Verifier) *Module { return &Module{svc: svc, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	optional := func(h http.HandlerFunc) http.Handler { return auth.OptionalAuth(m.verifier)(h) }
	rt.Handle(http.MethodGet, "/v1/buddies", optional(m.find))
	rt.HandleFunc(http.MethodGet, "/v1/buddies/{buddyId}", m.profile)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

// list reads a comma-separated parameter. Absent gives nil (use saved
// preferences); present but empty gives an empty list (no preference).
func list(r *http.Request, name string) []string {
	v, ok := r.URL.Query()[name]
	if !ok {
		return nil
	}
	out := []string{}
	for _, part := range strings.Split(strings.Join(v, ","), ",") {
		if part = strings.TrimSpace(part); part != "" && !contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func (m *Module) find(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	num := func(name string) (int, bool) {
		if q.Get(name) == "" {
			return 0, true
		}
		n, err := strconv.Atoi(q.Get(name))
		if err != nil {
			fail(w, r, invalid(name, "must be a whole number"))
			return 0, false
		}
		return n, true
	}
	ageMin, ok1 := num("ageMin")
	ageMax, ok2 := num("ageMax")
	limit, ok3 := num("limit")
	if !ok1 || !ok2 || !ok3 {
		return
	}
	var caller string
	if p, ok := auth.PrincipalFrom(r.Context()); ok {
		caller = p.UserID
		if !p.HasRole(auth.RoleTraveller) {
			caller = "" // only travellers have saved preferences
		}
	}
	items, pi, err := m.svc.Find(r.Context(), caller, Query{
		CitySlug: q.Get("city"), Date: q.Get("date"), Start: q.Get("start"), TripDuration: q.Get("duration"),
		Languages: list(r, "languages"), Interests: list(r, "interests"), Gender: q.Get("gender"),
		AgeMin: ageMin, AgeMax: ageMax, Background: q.Get("background"), PlaceID: q.Get("place"),
		Cursor: q.Get("cursor"), Limit: limit,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if items == nil {
		items = []*Buddy{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "page": pi})
}

func (m *Module) profile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("buddyId")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "buddy not found")
		return
	}
	b, err := m.svc.Profile(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.WriteJSON(w, http.StatusOK, b)
}

// SearchFunc adapts Search for the catalog's GET /v1/search.
func (s *Service) SearchFunc() func(ctx context.Context, citySlug, q string) (any, error) {
	return func(ctx context.Context, citySlug, q string) (any, error) { return s.Search(ctx, citySlug, q) }
}
