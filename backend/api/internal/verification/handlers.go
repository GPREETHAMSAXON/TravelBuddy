package verification

import (
	"net/http"
	"strconv"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves the verification endpoints.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
}

// NewModule returns the verification HTTP module.
func NewModule(svc *Service, v *auth.Verifier) *Module { return &Module{svc: svc, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	user := func(h http.HandlerFunc) http.Handler { return auth.RequireAuth(m.verifier)(h) }
	buddy := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleBuddy)(h))
	}
	traveller := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleTraveller)(h))
	}
	admin := func(h http.HandlerFunc) http.Handler {
		return auth.RequireAuth(m.verifier)(auth.RequireRole(auth.RoleAdmin)(h))
	}

	rt.Handle(http.MethodGet, "/v1/kyc/me", user(m.status))
	rt.Handle(http.MethodPost, "/v1/kyc/cases", buddy(m.submitDocument))
	rt.Handle(http.MethodPost, "/v1/kyc/digilocker/start", buddy(m.startDigiLocker))
	// The browser comes back here from DigiLocker: no bearer token, the
	// one-time state identifies the case.
	rt.HandleFunc(http.MethodGet, "/v1/kyc/digilocker/callback", m.digiLockerCallback)
	rt.Handle(http.MethodPost, "/v1/kyc/passport", traveller(m.submitPassport))

	rt.Handle(http.MethodGet, "/v1/admin/kyc/cases", admin(m.queue))
	rt.Handle(http.MethodGet, "/v1/admin/kyc/cases/{caseId}", admin(m.caseDetail))
	rt.Handle(http.MethodPost, "/v1/admin/kyc/cases/{caseId}/decision", admin(m.decide))
	rt.Handle(http.MethodPost, "/v1/admin/users/{userId}/badges/{badge}/revoke", admin(m.revoke))
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
}

func me(r *http.Request) string { return auth.MustPrincipal(r.Context()).UserID }

func private(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, v)
}

func (m *Module) status(w http.ResponseWriter, r *http.Request) {
	s, err := m.svc.MyStatus(r.Context(), me(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, s)
}

func (m *Module) submitDocument(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDType         string `json:"idType"`
		IDNumber       string `json:"idNumber"`
		FrontUploadID  string `json:"frontUploadId"`
		BackUploadID   string `json:"backUploadId"`
		SelfieUploadID string `json:"selfieUploadId"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	v, err := m.svc.SubmitDocument(r.Context(), me(r), DocumentInput(b))
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusCreated, v)
}

func (m *Module) startDigiLocker(w http.ResponseWriter, r *http.Request) {
	var b struct {
		SelfieUploadID string `json:"selfieUploadId"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	s, err := m.svc.StartDigiLocker(r.Context(), me(r), b.SelfieUploadID)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusCreated, s)
}

func (m *Module) digiLockerCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	target := m.svc.FinishDigiLocker(r.Context(), q.Get("state"), q.Get("code"), q.Get("error"))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, target, http.StatusFound)
}

func (m *Module) submitPassport(w http.ResponseWriter, r *http.Request) {
	var b struct {
		PassportNumber string `json:"passportNumber"`
		IssuingCountry string `json:"issuingCountry"`
		ExpiryDate     string `json:"expiryDate"`
		MRZLine1       string `json:"mrzLine1"`
		MRZLine2       string `json:"mrzLine2"`
		PageUploadID   string `json:"pageUploadId"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	v, err := m.svc.SubmitPassport(r.Context(), me(r), PassportInput{
		Number: b.PassportNumber, IssuingCountry: b.IssuingCountry, ExpiryDate: b.ExpiryDate,
		MRZLine1: b.MRZLine1, MRZLine2: b.MRZLine2, PageUploadID: b.PageUploadID,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusCreated, v)
}

func (m *Module) queue(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := m.svc.Queue(r.Context(), r.URL.Query().Get("status"), limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, map[string]any{"items": items})
}

func caseID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("caseId")
	if !httpx.ValidUUID(id) {
		httpx.Error(w, r, http.StatusNotFound, "not-found", "case not found")
		return "", false
	}
	return id, true
}

func (m *Module) caseDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := caseID(w, r)
	if !ok {
		return
	}
	d, err := m.svc.CaseForReview(r.Context(), me(r), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, d)
}

func (m *Module) decide(w http.ResponseWriter, r *http.Request) {
	id, ok := caseID(w, r)
	if !ok {
		return
	}
	var b struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	d, err := m.svc.Decide(r.Context(), me(r), id, b.Decision, b.Reason)
	if err != nil {
		fail(w, r, err)
		return
	}
	private(w, http.StatusOK, d)
}

func (m *Module) revoke(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	if !httpx.ValidUUID(userID) {
		httpx.Error(w, r, http.StatusNotFound, "not-found", "user not found")
		return
	}
	var b struct {
		Reason string `json:"reason"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if err := m.svc.RevokeBadge(r.Context(), me(r), userID, r.PathValue("badge"), b.Reason); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
