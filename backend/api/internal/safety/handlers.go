package safety

import (
	"net/http"
	"strconv"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves emergency contacts, SOS, live tracking and the ops tools.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
}

// NewModule returns the safety HTTP module.
func NewModule(s *Service, v *auth.Verifier) *Module { return &Module{svc: s, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}
	rt.Handle(http.MethodGet, "/v1/me/emergency-contacts", user(m.contacts))
	rt.Handle(http.MethodPut, "/v1/me/emergency-contacts", user(m.setContacts))

	rt.Handle(http.MethodPost, "/v1/sos", user(m.open))
	rt.Handle(http.MethodGet, "/v1/sos/active", user(m.active))
	rt.Handle(http.MethodGet, "/v1/sos/{id}", user(m.get))
	rt.Handle(http.MethodPost, "/v1/sos/{id}/location", user(m.location))
	rt.Handle(http.MethodPost, "/v1/sos/{id}/resolve", user(m.resolve))
	rt.Handle(http.MethodPost, "/v1/sos/emergency-calls", user(m.call))

	rt.HandleFunc(http.MethodGet, "/v1/track/{token}", m.track)
	rt.HandleFunc(http.MethodGet, "/t/{token}", m.trackPage)

	rt.Handle(http.MethodGet, "/v1/admin/sos", admin(m.opsList))
	rt.Handle(http.MethodGet, "/v1/admin/sos/{id}", admin(m.opsGet))
	rt.Handle(http.MethodPost, "/v1/admin/sos/{id}/acknowledge", admin(m.ack))
	rt.Handle(http.MethodPost, "/v1/admin/sos/{id}/escalate", admin(m.escalate))
	rt.Handle(http.MethodPost, "/v1/admin/sos/{id}/resolve", admin(m.opsResolve))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func private(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, v)
}

func incidentID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, httpx.CodeNotFound, "incident not found")
		return "", false
	}
	return id, true
}

func (m *Module) contacts(w http.ResponseWriter, r *http.Request) {
	list, err := m.svc.Contacts(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": list})
}

func (m *Module) setContacts(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Items []Contact `json:"items"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	list, err := m.svc.ReplaceContacts(r.Context(), me(r), b.Items)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": list})
}

func (m *Module) open(w http.ResponseWriter, r *http.Request) {
	var in OpenInput
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	inc, created, err := m.svc.Open(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	private(w, status, inc)
}

func (m *Module) active(w http.ResponseWriter, r *http.Request) {
	inc, err := m.svc.Active(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	if inc == nil {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	private(w, http.StatusOK, inc)
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, ok := incidentID(w, r)
	if !ok {
		return
	}
	inc, err := m.svc.Get(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, inc)
}

func (m *Module) location(w http.ResponseWriter, r *http.Request) {
	id, ok := incidentID(w, r)
	if !ok {
		return
	}
	var b struct {
		Pings []Point `json:"pings"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	n, err := m.svc.AddPings(r.Context(), me(r), id, b.Pings)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusAccepted, map[string]any{"accepted": n, "pingEverySeconds": int(PingInterval.Seconds())})
}

func (m *Module) resolve(w http.ResponseWriter, r *http.Request) {
	id, ok := incidentID(w, r)
	if !ok {
		return
	}
	var b struct {
		Outcome string `json:"outcome"`
		Note    string `json:"note"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	inc, err := m.svc.Resolve(r.Context(), me(r), id, b.Outcome, b.Note)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, inc)
}

func (m *Module) call(w http.ResponseWriter, r *http.Request) {
	var in CallInput
	if p := httpx.DecodeJSON(r, &in); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	incident, err := m.svc.RecordCall(r.Context(), me(r), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	var inc *string
	if incident != "" {
		inc = &incident
	}
	private(w, http.StatusCreated, map[string]any{"incidentId": inc})
}

func (m *Module) track(w http.ResponseWriter, r *http.Request) {
	t, err := m.svc.Track(r.Context(), r.PathValue("token"))
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	private(w, http.StatusOK, t)
}

func (m *Module) trackPage(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(trackPage))
}

func (m *Module) opsList(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := m.svc.OpsList(r.Context(), r.URL.Query().Get("status"), limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": list})
}

func (m *Module) opsGet(w http.ResponseWriter, r *http.Request) {
	id, ok := incidentID(w, r)
	if !ok {
		return
	}
	d, err := m.svc.OpsGet(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, d)
}

func (m *Module) opsRespond(w http.ResponseWriter, r *http.Request, id string, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	d, err := m.svc.OpsGet(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, d)
}

func (m *Module) ack(w http.ResponseWriter, r *http.Request) {
	if id, ok := incidentID(w, r); ok {
		m.opsRespond(w, r, id, m.svc.Acknowledge(r.Context(), me(r), id))
	}
}

type opsBody struct {
	Outcome string `json:"outcome"`
	Note    string `json:"note"`
}

func (m *Module) escalate(w http.ResponseWriter, r *http.Request) {
	id, ok := incidentID(w, r)
	if !ok {
		return
	}
	var b opsBody
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	m.opsRespond(w, r, id, m.svc.Escalate(r.Context(), me(r), id, b.Note))
}

func (m *Module) opsResolve(w http.ResponseWriter, r *http.Request) {
	id, ok := incidentID(w, r)
	if !ok {
		return
	}
	var b opsBody
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	m.opsRespond(w, r, id, m.svc.OpsResolve(r.Context(), me(r), id, b.Outcome, b.Note))
}
