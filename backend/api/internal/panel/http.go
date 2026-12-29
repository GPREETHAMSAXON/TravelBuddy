// Package panel serves the API of the admin panel in content-admin/ (built
// by vijaysampath3 for Supabase): GET/POST/PATCH/DELETE /v1/panel/...
//
// The routes, request bodies, replies and error shape are those of the
// panel's original Supabase function (content-admin/supabase/functions/
// admin-api), so the panel's UI works unchanged:
//
//   - replies are the rows themselves, with snake_case keys;
//   - lists are {rows, total, page, pageSize};
//   - errors are {"error": {code, message, fields}}, not problem+json.
//
// Content (tags, destinations, hotels, reels, home sections) lives in the
// content schema; people, requests, bookings and SOS come from this
// backend's own tables. Every route needs an admin with two-factor sign-in.
package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// apiError is a reply the panel shows to the admin.
type apiError struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
}

func (e *apiError) Error() string { return e.Message }

func errf(status int, code, msg string) *apiError {
	return &apiError{Status: status, Code: code, Message: msg}
}

func invalid(field, msg string) *apiError {
	return &apiError{Status: 422, Code: "invalid", Message: msg, Fields: map[string]string{field: msg}}
}

func notFound(what string) *apiError { return errf(404, "not_found", what+" was not found.") }

// duplicates names the unique constraints the panel explains.
var duplicates = map[string][2]string{
	"place_tags_name_key":     {"name", "This category already exists."},
	"place_tags_name_key_ci":  {"name", "This category already exists."},
	"destinations_place_key":  {"name", "This destination already exists in that city."},
	"hotels_source_id_key":    {"source_id", "This hotel was already imported."},
	"app_content_sections_pk": {"key", "This section already exists."},
}

// dbError turns a database error into a reply that is safe to show.
func dbError(err error) *apiError {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return nil
	}
	switch pg.Code {
	case "P0001":
		return errf(409, "conflict", pg.Message)
	case "23505":
		if d, ok := duplicates[pg.ConstraintName]; ok {
			return &apiError{Status: 409, Code: "duplicate", Message: d[1], Fields: map[string]string{d[0]: d[1]}}
		}
		return errf(409, "duplicate", "A record with these details already exists.")
	case "23503":
		if pg.ConstraintName == "destinations_category_fkey" {
			if strings.HasPrefix(pg.Message, "update or delete") {
				return errf(409, "in_use", "Destinations still use this category. Give them another category first, or hide this one.")
			}
			return invalid("category", "Choose a category from the list.")
		}
		return errf(409, "in_use", "This record is still used elsewhere, so it cannot be deleted. Deactivate it instead.")
	case "23514", "22P02", "22007", "22008":
		return errf(422, "invalid", "The database rejected one of these values. Check the form and try again.")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fail writes err in the panel's error shape.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *apiError
	var ce httpx.ClientError
	if !errors.As(err, &e) && errors.As(err, &ce) {
		// An error from another module (KYC review, for example).
		status, code, detail, field := ce.HTTPProblem()
		e = errf(status, strings.ReplaceAll(code, "-", "_"), sentence(detail))
		if field != "" {
			e.Fields = map[string]string{field: e.Message}
		}
	}
	if e == nil {
		if d := dbError(err); d != nil {
			e = d
		} else {
			logging.FromContext(r.Context()).Error("panel request failed", "path", r.URL.Path, "error", err)
			e = errf(500, "internal", "Something went wrong on the server.")
		}
	}
	body := map[string]any{"code": e.Code, "message": e.Message}
	if len(e.Fields) > 0 {
		body["fields"] = e.Fields
	}
	writeJSON(w, e.Status, map[string]any{"error": body})
}

// sentence starts a message with a capital letter and ends it with a stop.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// readJSON decodes an object body. Numbers stay json.Number.
func readJSON(r *http.Request) (map[string]any, error) {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.UseNumber()
	var body map[string]any
	if err := dec.Decode(&body); err != nil || body == nil {
		return nil, errf(400, "bad_json", "The request body must be valid JSON.")
	}
	return body, nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func pathUUID(r *http.Request) (string, error) {
	id := r.PathValue("id")
	if !uuidRe.MatchString(id) {
		return "", errf(422, "invalid", "Invalid ID.")
	}
	return strings.ToLower(id), nil
}

// ---- validation: a small stand-in for the zod schemas of the original API.

// rule checks one field. present is false when the key is missing.
type rule func(v any) (any, string)

type schema struct {
	order    []string // also the allowed keys
	rules    map[string]rule
	required map[string]string // key -> message when missing on create
}

// check validates body. partial (PATCH) skips required checks and needs at
// least one field.
func (s schema) check(body map[string]any, partial bool) (map[string]any, error) {
	out := map[string]any{}
	fields := map[string]string{}
	for k := range body {
		if _, ok := s.rules[k]; !ok {
			fields[k] = "Unknown field."
		}
	}
	for _, k := range s.order {
		v, ok := body[k]
		if !ok {
			if msg, req := s.required[k]; req && !partial {
				fields[k] = msg
			}
			continue
		}
		val, msg := s.rules[k](v)
		if msg != "" {
			fields[k] = msg
			continue
		}
		out[k] = val
	}
	if len(fields) > 0 {
		first := ""
		for _, k := range append(append([]string{}, s.order...), sortedKeys(fields)...) {
			if m, ok := fields[k]; ok {
				first = m
				break
			}
		}
		return nil, &apiError{Status: 422, Code: "invalid", Message: first, Fields: fields}
	}
	if partial && len(out) == 0 {
		return nil, errf(422, "invalid", "Nothing to change.")
	}
	return out, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func reqText(label string, max int) rule {
	return func(v any) (any, string) {
		s, ok := v.(string)
		if !ok {
			return nil, label + " is required."
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, label + " is required."
		}
		if len([]rune(s)) > max {
			return nil, label + " is too long."
		}
		return s, ""
	}
}

// optText: a string or null; "" becomes null.
func optText(max int) rule {
	return func(v any) (any, string) {
		if v == nil {
			return nil, ""
		}
		s, ok := v.(string)
		if !ok {
			return nil, "Enter text."
		}
		s = strings.TrimSpace(s)
		if len([]rune(s)) > max {
			return nil, fmt.Sprintf("Use at most %d characters.", max)
		}
		if s == "" {
			return nil, ""
		}
		return s, ""
	}
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	}
	return 0, false
}

// price: a whole number of rupees, or null.
func price(v any) (any, string) {
	if v == nil {
		return nil, ""
	}
	f, ok := number(v)
	if !ok {
		return nil, "Price must be a number."
	}
	if f != float64(int64(f)) {
		return nil, "Use a whole number."
	}
	if f < 0 {
		return nil, "Price cannot be negative."
	}
	if f > 9999999 {
		return nil, "Price is too large."
	}
	return int64(f), ""
}

func budget(v any) (any, string) {
	if v == nil {
		return nil, ""
	}
	f, ok := number(v)
	if !ok {
		return nil, "Budget must be a number."
	}
	if f < 0 {
		return nil, "Budget cannot be negative."
	}
	if f > 99999999 {
		return nil, "Budget is too large."
	}
	return f, ""
}

func coordinate(label string, limit float64) rule {
	return func(v any) (any, string) {
		f, ok := number(v)
		if !ok {
			return nil, label + " must be a number."
		}
		if f < -limit || f > limit {
			return nil, fmt.Sprintf("%s must be between -%g and %g.", label, limit, limit)
		}
		return f, ""
	}
}

func boolean(v any) (any, string) {
	b, ok := v.(bool)
	if !ok {
		return nil, "Choose yes or no."
	}
	return b, ""
}

// texts: a list of non-empty strings.
func texts(label string, itemMax, count int) rule {
	return func(v any) (any, string) {
		list, ok := v.([]any)
		if !ok {
			return nil, "Enter a list."
		}
		if len(list) > count {
			return nil, fmt.Sprintf("Use at most %d.", count)
		}
		out := make([]string, 0, len(list))
		for _, item := range list {
			s, msg := reqText(label, itemMax)(item)
			if msg != "" {
				return nil, msg
			}
			out = append(out, s.(string))
		}
		return out, ""
	}
}

// matching: a string matching re, optionally null.
func matching(re *regexp.Regexp, msg string, nullable bool) rule {
	return func(v any) (any, string) {
		if v == nil {
			if nullable {
				return nil, ""
			}
			return nil, msg
		}
		s, ok := v.(string)
		if !ok || !re.MatchString(s) {
			return nil, msg
		}
		return s, ""
	}
}

var (
	imageName = regexp.MustCompile(`^[\w-]+\.(jpg|png|webp)$`)
	videoName = regexp.MustCompile(`^[\w-]+\.mp4$`)
)

func imagePaths(v any) (any, string) {
	list, ok := v.([]any)
	if !ok {
		return nil, "Upload the images again."
	}
	if len(list) > 8 {
		return nil, "Use at most 8 images."
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok || !imageName.MatchString(s) {
			return nil, "Upload the image again."
		}
		out = append(out, s)
	}
	return out, ""
}

// dateTime: an RFC 3339 time with an offset, or null.
func dateTime(v any) (any, string) {
	if v == nil {
		return nil, ""
	}
	s, ok := v.(string)
	if !ok {
		return nil, "Enter a valid date and time."
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil, "Enter a valid date and time."
	}
	return t.UTC().Format(time.RFC3339Nano), ""
}

var phoneRe = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{6,19}$`)

func phone(v any) (any, string) {
	if v == nil {
		return nil, ""
	}
	s, ok := v.(string)
	if !ok || !phoneRe.MatchString(strings.TrimSpace(s)) {
		return nil, "Enter a valid phone number."
	}
	return strings.TrimSpace(s), ""
}

var httpsRe = regexp.MustCompile(`^https://\S+$`)

func httpsURL(v any) (any, string) {
	if v == nil {
		return nil, ""
	}
	s, ok := v.(string)
	if !ok {
		return nil, "Enter a link that starts with https://"
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ""
	}
	if len(s) > 500 || !httpsRe.MatchString(s) {
		return nil, "Enter a link that starts with https://"
	}
	return s, ""
}

// ---- lists

type listParams struct {
	page, pageSize int
	search         string
}

func readList(r *http.Request) (listParams, error) {
	q := r.URL.Query()
	p := listParams{page: 1, pageSize: 10, search: strings.TrimSpace(q.Get("search"))}
	if s := q.Get("page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 100000 {
			return p, invalid("page", "Invalid page.")
		}
		p.page = n
	}
	if s := q.Get("pageSize"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 50 {
			return p, invalid("pageSize", "Invalid page size.")
		}
		p.pageSize = n
	}
	if len([]rune(p.search)) > 100 {
		return p, invalid("search", "The search is too long.")
	}
	return p, nil
}

// likePattern escapes a search term for ILIKE.
func likePattern(term string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(term) + "%"
}

type page struct {
	Rows     []json.RawMessage `json:"rows"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
}
