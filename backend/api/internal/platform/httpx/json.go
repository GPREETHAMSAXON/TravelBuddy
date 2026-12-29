package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// DecodeJSON reads a single JSON object from r into dst. It rejects unknown
// fields, trailing data and non-JSON content types, and maps every failure to
// a problem response the caller can write directly.
func DecodeJSON(r *http.Request, dst any) *Problem {
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		p := NewProblem(http.StatusUnsupportedMediaType, CodeBadRequest, "Content-Type must be application/json")
		return &p
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		var maxErr *http.MaxBytesError
		var detail string
		status := http.StatusBadRequest
		switch {
		case errors.As(err, &maxErr):
			status, detail = http.StatusRequestEntityTooLarge, fmt.Sprintf("request body exceeds %d bytes", maxErr.Limit)
		case errors.As(err, &syntaxErr):
			detail = fmt.Sprintf("malformed JSON at byte %d", syntaxErr.Offset)
		case errors.As(err, &typeErr):
			detail = fmt.Sprintf("field %q has the wrong type", typeErr.Field)
		case errors.Is(err, io.EOF):
			detail = "request body is empty"
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			detail = "unknown field " + strings.TrimPrefix(err.Error(), "json: unknown field ")
		default:
			detail = "malformed JSON"
		}
		code := CodeBadRequest
		if status == http.StatusRequestEntityTooLarge {
			code = CodeTooLarge
		}
		p := NewProblem(status, code, detail)
		return &p
	}
	if dec.More() {
		p := NewProblem(http.StatusBadRequest, CodeBadRequest, "request body must contain a single JSON object")
		return &p
	}
	return nil
}
