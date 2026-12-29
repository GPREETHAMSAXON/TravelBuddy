package recommend

import (
	"errors"
	"net/http"
	"strconv"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module is the recommendations HTTP module.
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
	rt.Handle(http.MethodGet, "/v1/recommendations", optional(m.recommend))
	rt.Handle(http.MethodGet, "/v1/admin/recommendations/models", admin(m.models))
	rt.Handle(http.MethodPost, "/v1/admin/recommendations/retrain", admin(m.retrain))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func (m *Module) recommend(w http.ResponseWriter, r *http.Request) {
	limit := 10
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 30 {
			httpx.Error(w, r, http.StatusUnprocessableEntity, httpx.CodeValidation, "limit must be 1 to 30")
			return
		}
		limit = n
	}
	var userID string
	if p, ok := auth.PrincipalFrom(r.Context()); ok && p.HasRole(auth.RoleTraveller) {
		userID = p.UserID
	}
	out, err := m.svc.Recommend(r.Context(), userID, r.URL.Query().Get("city"), limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	// Personal lists must not be cached by shared caches.
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) models(w http.ResponseWriter, r *http.Request) {
	list, err := m.svc.Models(r.Context(), 30)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (m *Module) retrain(w http.ResponseWriter, r *http.Request) {
	info, err := m.svc.Retrain(r.Context())
	if errors.Is(err, ErrBusy) {
		httpx.Error(w, r, http.StatusConflict, "training-running", "a training run is already in progress; try again in a minute")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, info)
}
