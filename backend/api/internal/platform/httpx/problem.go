// Package httpx holds the HTTP building blocks shared by every module:
// RFC 9457 problem responses, JSON helpers, middleware and the router.
package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
)

// ProblemTypeBase prefixes every problem "type" URI. The URIs are stable
// identifiers clients can switch on; they do not need to resolve.
const ProblemTypeBase = "https://api.travelbuddy.app/problems/"

// FieldError describes one invalid input field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Problem is an RFC 9457 problem details response body.
type Problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Detail    string       `json:"detail,omitempty"`
	Instance  string       `json:"instance,omitempty"`
	RequestID string       `json:"requestId,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
}

// Common problem codes. Modules add their own (for example "booking-conflict").
const (
	CodeBadRequest       = "bad-request"
	CodeValidation       = "validation-failed"
	CodeUnauthorized     = "unauthorized"
	CodeForbidden        = "forbidden"
	CodeNotFound         = "not-found"
	CodeMethodNotAllowed = "method-not-allowed"
	CodeConflict         = "conflict"
	CodeTooLarge         = "payload-too-large"
	CodeRateLimited      = "rate-limited"
	CodeInternal         = "internal-error"
	CodeUnavailable      = "service-unavailable"
)

// NewProblem builds a problem for code with the standard title for status.
func NewProblem(status int, code, detail string) Problem {
	return Problem{
		Type:   ProblemTypeBase + code,
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
	}
}

// WriteProblem writes p as application/problem+json, filling the request ID
// and instance from r.
func WriteProblem(w http.ResponseWriter, r *http.Request, p Problem) {
	if p.RequestID == "" {
		p.RequestID = RequestIDFrom(r.Context())
	}
	if p.Instance == "" {
		p.Instance = r.URL.Path
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// Error writes a problem with the given status, code and detail.
func Error(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	WriteProblem(w, r, NewProblem(status, code, detail))
}

// ClientError is implemented by module errors that map to a problem
// response (validation failures, conflicts, not found).
type ClientError interface {
	error
	HTTPProblem() (status int, code, detail, field string)
}

// Fail writes err as a problem response: a ClientError keeps its status and
// code; anything else is logged and becomes a generic 500.
func Fail(w http.ResponseWriter, r *http.Request, err error, log func(msg string, args ...any)) {
	var ce ClientError
	if errors.As(err, &ce) {
		status, code, detail, field := ce.HTTPProblem()
		p := NewProblem(status, code, detail)
		if field != "" {
			p.Errors = []FieldError{{Field: field, Message: detail}}
		}
		WriteProblem(w, r, p)
		return
	}
	log("request failed", "error", err)
	Error(w, r, http.StatusInternalServerError, CodeInternal, "an unexpected error occurred")
}

// ValidUUID reports whether s is a canonical textual UUID.
func ValidUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}
