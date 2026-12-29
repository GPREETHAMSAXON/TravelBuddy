package partner

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module is the partners HTTP module.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
}

// NewModule returns the module.
func NewModule(s *Service, v *auth.Verifier) *Module { return &Module{svc: s, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	optional := func(h http.HandlerFunc) http.Handler { return auth.OptionalAuth(m.verifier)(h) }
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	rt.HandleFunc(http.MethodGet, "/v1/partners/hotels", m.hotels)
	rt.HandleFunc(http.MethodGet, "/v1/partners/transport", m.transport)
	rt.HandleFunc(http.MethodGet, "/v1/partners/rentals", m.rentals)
	rt.Handle(http.MethodGet, "/v1/partners/go/{token}", optional(m.follow))
	rt.Handle(http.MethodGet, "/v1/admin/partners/clicks", admin(m.clicks))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func intParam(r *http.Request, name string, def int) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

func (m *Module) hotels(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	guests, ok1 := intParam(r, "guests", 2)
	rooms, ok2 := intParam(r, "rooms", 1)
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusUnprocessableEntity, httpx.CodeValidation, "guests and rooms must be numbers")
		return
	}
	res, err := m.svc.Hotels(r.Context(), q.Get("city"), q.Get("checkIn"), q.Get("checkOut"), guests, rooms)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (m *Module) rentals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	withDriver := q.Get("withDriver") == "true"
	if v := q.Get("withDriver"); v != "" && v != "true" && v != "false" {
		httpx.Error(w, r, http.StatusUnprocessableEntity, httpx.CodeValidation, "withDriver must be true or false")
		return
	}
	res, err := m.svc.Rentals(r.Context(), q.Get("city"), q.Get("pickupAt"), q.Get("dropoffAt"), withDriver)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (m *Module) transport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	bad := func(msg string) { httpx.Error(w, r, http.StatusUnprocessableEntity, httpx.CodeValidation, msg) }
	city, _, err := m.svc.city(r.Context(), q.Get("city"))
	if err != nil {
		fail(w, r, err)
		return
	}
	from := city.Center
	if v := q.Get("from"); v != "" {
		p, err := catalog.ParseNear(v)
		if err != nil {
			bad("from must be lat,lng")
			return
		}
		from = *p
	}
	var to catalog.LatLng
	switch {
	case q.Get("toPlace") != "":
		if !httpx.ValidUUID(q.Get("toPlace")) {
			bad("toPlace must be a place ID")
			return
		}
		p, err := m.svc.catalog.Place(r.Context(), q.Get("toPlace"), nil, false)
		if err != nil {
			fail(w, r, err)
			return
		}
		to = p.Location
	case q.Get("to") != "":
		p, err := catalog.ParseNear(q.Get("to"))
		if err != nil {
			bad("to must be lat,lng")
			return
		}
		to = *p
	default:
		bad("send to (lat,lng) or toPlace (a place ID)")
		return
	}
	at := m.svc.now()
	if v := q.Get("at"); v != "" {
		if at, err = time.Parse(time.RFC3339, v); err != nil {
			bad("at must be an RFC 3339 time")
			return
		}
	}
	res, err := m.svc.Transport(r.Context(), city.Slug, from, to, at)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (m *Module) follow(w http.ResponseWriter, r *http.Request) {
	var userID string
	if p, ok := auth.PrincipalFrom(r.Context()); ok {
		userID = p.UserID
	}
	target, err := m.svc.Follow(r.Context(), r.PathValue("token"), userID)
	if errors.Is(err, ErrBadLink) {
		httpx.Error(w, r, http.StatusGone, "link-expired", "this offer link has expired; search again for current prices")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, target, http.StatusFound)
}

func (m *Module) clicks(w http.ResponseWriter, r *http.Request) {
	days, ok := intParam(r, "days", 30)
	if !ok || days < 1 || days > 400 {
		httpx.Error(w, r, http.StatusUnprocessableEntity, httpx.CodeValidation, "days must be 1 to 400")
		return
	}
	list, err := m.svc.Clicks(r.Context(), days)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
}
