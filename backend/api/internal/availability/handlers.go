package availability

import (
	"net/http"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves the buddy's own availability endpoints. Travellers see
// availability through search and booking (Phases 4 and 5).
type Module struct {
	svc      *Service
	verifier *auth.Verifier
}

// NewModule returns the availability HTTP module.
func NewModule(svc *Service, v *auth.Verifier) *Module { return &Module{svc: svc, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	buddy := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleBuddy)(h))
	}
	rt.Handle(http.MethodGet, "/v1/buddies/me/availability", buddy(m.get))
	rt.Handle(http.MethodPut, "/v1/buddies/me/availability/weekly", buddy(m.putWeekly))
	rt.Handle(http.MethodPost, "/v1/buddies/me/availability/exceptions", buddy(m.addException))
	rt.Handle(http.MethodDelete, "/v1/buddies/me/availability/exceptions/{exceptionId}", buddy(m.deleteException))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	a, err := m.svc.Get(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (m *Module) putWeekly(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Slots []Slot `json:"slots"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if err := m.svc.ReplaceWeekly(r.Context(), me(r), b.Slots); err != nil {
		fail(w, r, err)
		return
	}
	m.get(w, r)
}

func (m *Module) addException(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Date      string  `json:"date"`
		Available bool    `json:"available"`
		Start     *string `json:"start"`
		End       *string `json:"end"`
		Note      string  `json:"note"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	in := ExceptionInput{Date: b.Date, Available: b.Available, Note: b.Note}
	if b.Start != nil {
		in.Start = *b.Start
	}
	if b.End != nil {
		in.End = *b.End
	}
	e, err := m.svc.AddException(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, e)
}

func (m *Module) deleteException(w http.ResponseWriter, r *http.Request) {
	if err := m.svc.DeleteException(r.Context(), me(r), r.PathValue("exceptionId")); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
