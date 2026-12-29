package media

import (
	"net/http"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module serves the upload endpoint.
type Module struct {
	media    *Media
	verifier *auth.Verifier
}

// NewModule returns the media HTTP module.
func NewModule(m *Media, v *auth.Verifier) *Module { return &Module{media: m, verifier: v} }

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	rt.Handle(http.MethodPost, "/v1/uploads", auth.RequireAuth(m.verifier)(http.HandlerFunc(m.create)))
}

type createBody struct {
	Purpose     string `json:"purpose"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
}

type uploadJSON struct {
	UploadID  string            `json:"uploadId"`
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expiresAt"`
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var b createBody
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	up, err := m.media.CreateUpload(r.Context(), auth.MustPrincipal(r.Context()).UserID, b.Purpose, b.ContentType, b.SizeBytes)
	if err != nil {
		httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusCreated, uploadJSON{
		UploadID: up.ID, Method: up.Request.Method, URL: up.Request.URL,
		Headers: up.Request.Headers, ExpiresAt: up.Request.ExpiresAt.UTC(),
	})
}
