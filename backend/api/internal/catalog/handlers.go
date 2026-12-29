package catalog

import (
	"context"
	"net/http"
	"strconv"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// BuddySearch finds verified buddies by name, area or bio for GET
// /v1/search. The matching module provides it; the result is passed
// through as JSON.
type BuddySearch func(ctx context.Context, citySlug, q string) (any, error)

// Module serves the catalog endpoints.
type Module struct {
	svc         *Service
	verifier    *auth.Verifier
	buddySearch BuddySearch
}

// NewModule returns the catalog HTTP module.
func NewModule(svc *Service, v *auth.Verifier, bs BuddySearch) *Module {
	return &Module{svc: svc, verifier: v, buddySearch: bs}
}

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	optional := func(h http.HandlerFunc) http.Handler { return auth.OptionalAuth(m.verifier)(h) }

	rt.HandleFunc(http.MethodGet, "/v1/cities", m.cities)
	rt.Handle(http.MethodGet, "/v1/cities/{citySlug}/home", optional(m.home))
	rt.HandleFunc(http.MethodGet, "/v1/places", m.places)
	rt.HandleFunc(http.MethodGet, "/v1/places/{placeId}", m.place)
	rt.HandleFunc(http.MethodGet, "/v1/experiences", m.experiences)
	rt.HandleFunc(http.MethodGet, "/v1/experiences/{experienceId}", m.experience)
	rt.HandleFunc(http.MethodGet, "/v1/search", m.search)

	rt.Handle(http.MethodPost, "/v1/admin/places", admin(m.createPlace))
	rt.Handle(http.MethodPatch, "/v1/admin/places/{placeId}", admin(m.updatePlace))
	rt.Handle(http.MethodPost, "/v1/admin/experiences", admin(m.createExperience))
	rt.Handle(http.MethodPatch, "/v1/admin/experiences/{experienceId}", admin(m.updateExperience))

	// Admin console (Phase 10): cities as configuration, and the editing
	// views (unpublished rows, translations).
	rt.Handle(http.MethodGet, "/v1/admin/cities", admin(m.adminCities))
	rt.Handle(http.MethodPost, "/v1/admin/cities", admin(m.createCity))
	rt.Handle(http.MethodPatch, "/v1/admin/cities/{citySlug}", admin(m.updateCity))
	rt.Handle(http.MethodGet, "/v1/admin/places", admin(m.adminPlaces))
	rt.Handle(http.MethodGet, "/v1/admin/places/{placeId}", admin(m.adminPlace))
	rt.Handle(http.MethodGet, "/v1/admin/experiences", admin(m.adminExperiences))
	rt.Handle(http.MethodGet, "/v1/admin/experiences/{experienceId}", admin(m.adminExperience))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

// public marks a response that is the same for everyone.
func public(w http.ResponseWriter, v any) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	httpx.WriteJSON(w, http.StatusOK, v)
}

func near(w http.ResponseWriter, r *http.Request) (*LatLng, bool) {
	n, err := ParseNear(r.URL.Query().Get("near"))
	if err != nil {
		fail(w, r, err)
		return nil, false
	}
	return n, true
}

func pathID(w http.ResponseWriter, r *http.Request, name, what string) (string, bool) {
	id := r.PathValue(name)
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, what+" not found")
		return "", false
	}
	return id, true
}

func (m *Module) cities(w http.ResponseWriter, r *http.Request) {
	c, err := m.svc.Cities(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	public(w, map[string]any{"items": c})
}

func (m *Module) home(w http.ResponseWriter, r *http.Request) {
	n, ok := near(w, r)
	if !ok {
		return
	}
	var userID string
	if p, ok := auth.PrincipalFrom(r.Context()); ok && p.HasRole(auth.RoleTraveller) {
		userID = p.UserID
	}
	h, err := m.svc.Home(r.Context(), r.PathValue("citySlug"), n, userID)
	if err != nil {
		fail(w, r, err)
		return
	}
	if userID != "" || n != nil {
		w.Header().Set("Cache-Control", "private, max-age=60")
		httpx.WriteJSON(w, http.StatusOK, h)
		return
	}
	public(w, h)
}

func (m *Module) places(w http.ResponseWriter, r *http.Request) {
	n, ok := near(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, pi, err := m.svc.ListPlaces(r.Context(), PlaceQuery{
		CitySlug: q.Get("city"), Category: q.Get("category"), Near: n, Sort: q.Get("sort"),
		Cursor: q.Get("cursor"), Limit: limit,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	public(w, map[string]any{"items": items, "page": pi})
}

func (m *Module) place(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "placeId", "place")
	if !ok {
		return
	}
	n, ok := near(w, r)
	if !ok {
		return
	}
	p, err := m.svc.Place(r.Context(), id, n, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	public(w, p)
}

func (m *Module) experiences(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := m.svc.ListExperiences(r.Context(), q.Get("city"), q.Get("featured") == "true")
	if err != nil {
		fail(w, r, err)
		return
	}
	public(w, map[string]any{"items": items})
}

func (m *Module) experience(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "experienceId", "experience")
	if !ok {
		return
	}
	e, err := m.svc.Experience(r.Context(), id, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	public(w, e)
}

func (m *Module) search(w http.ResponseWriter, r *http.Request) {
	n, ok := near(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := m.svc.Search(r.Context(), q.Get("city"), q.Get("q"), n)
	if err != nil {
		fail(w, r, err)
		return
	}
	var buddies any = []any{}
	if m.buddySearch != nil {
		if buddies, err = m.buddySearch(r.Context(), q.Get("city"), q.Get("q")); err != nil {
			fail(w, r, err)
			return
		}
	}
	public(w, map[string]any{"places": res.Places, "experiences": res.Experiences, "buddies": buddies})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if p := httpx.DecodeJSON(r, dst); p != nil {
		httpx.WriteProblem(w, r, *p)
		return false
	}
	return true
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func (m *Module) createPlace(w http.ResponseWriter, r *http.Request) {
	var in PlaceInput
	if !decode(w, r, &in) {
		return
	}
	p, err := m.svc.CreatePlace(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, p)
}

func (m *Module) updatePlace(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "placeId", "place")
	if !ok {
		return
	}
	var in PlaceInput
	if !decode(w, r, &in) {
		return
	}
	p, err := m.svc.UpdatePlace(r.Context(), me(r), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (m *Module) createExperience(w http.ResponseWriter, r *http.Request) {
	var in ExperienceInput
	if !decode(w, r, &in) {
		return
	}
	e, err := m.svc.CreateExperience(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, e)
}

func (m *Module) updateExperience(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "experienceId", "experience")
	if !ok {
		return
	}
	var in ExperienceInput
	if !decode(w, r, &in) {
		return
	}
	e, err := m.svc.UpdateExperience(r.Context(), me(r), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, e)
}

func (m *Module) adminCities(w http.ResponseWriter, r *http.Request) {
	c, err := m.svc.AdminCities(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": c})
}

func (m *Module) createCity(w http.ResponseWriter, r *http.Request) {
	var in CityInput
	if !decode(w, r, &in) {
		return
	}
	c, err := m.svc.CreateCity(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (m *Module) updateCity(w http.ResponseWriter, r *http.Request) {
	var in CityInput
	if !decode(w, r, &in) {
		return
	}
	c, err := m.svc.UpdateCity(r.Context(), me(r), r.PathValue("citySlug"), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (m *Module) adminPlaces(w http.ResponseWriter, r *http.Request) {
	city := r.URL.Query().Get("city")
	if city == "" {
		city = m.svc.DefaultCity
	}
	p, err := m.svc.AdminPlaces(r.Context(), city)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": p})
}

func (m *Module) adminPlace(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "placeId", "place")
	if !ok {
		return
	}
	p, err := m.svc.Place(r.Context(), id, nil, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (m *Module) adminExperiences(w http.ResponseWriter, r *http.Request) {
	city := r.URL.Query().Get("city")
	if city == "" {
		city = m.svc.DefaultCity
	}
	e, err := m.svc.AdminExperiences(r.Context(), city)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": e})
}

func (m *Module) adminExperience(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "experienceId", "experience")
	if !ok {
		return
	}
	e, err := m.svc.Experience(r.Context(), id, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, e)
}
