// Package i18n picks the response language (English, Hindi or Telugu) and
// applies stored translations.
//
// Catalog rows and reference lists keep English in their normal columns and
// translations in an i18n jsonb column shaped {"hi": {"name": "..."}, "te":
// {...}}. A missing translation falls back to English, field by field, so a
// half-translated place still shows.
package i18n

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Supported lists the locales the API can answer in. English is the default
// and the fallback.
var Supported = []string{"en", "hi", "te"}

// Default is the locale when the client asks for nothing we support.
const Default = "en"

type key struct{}

// With returns ctx carrying locale.
func With(ctx context.Context, locale string) context.Context {
	return context.WithValue(ctx, key{}, locale)
}

// From returns the request's locale, or Default.
func From(ctx context.Context) string {
	if l, ok := ctx.Value(key{}).(string); ok && l != "" {
		return l
	}
	return Default
}

// Valid reports whether locale is supported.
func Valid(locale string) bool { return slices.Contains(Supported, locale) }

// Negotiate picks a supported locale: the ?lang= query parameter wins, then
// Accept-Language by q-value ("te-IN,te;q=0.9,en;q=0.8"), then Default.
func Negotiate(r *http.Request) string {
	if l := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang"))); Valid(l) {
		return l
	}
	best, bestQ := "", -1.0
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if !Valid(base) {
			continue
		}
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		if q > bestQ {
			best, bestQ = base, q
		}
	}
	if best == "" || bestQ <= 0 {
		return Default
	}
	return best
}

// Middleware stores the negotiated locale in the request context and tells
// caches the answer depends on it.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l := Negotiate(r)
		w.Header().Set("Content-Language", l)
		w.Header().Add("Vary", "Accept-Language")
		next.ServeHTTP(w, r.WithContext(With(r.Context(), l)))
	})
}

// Texts is a decoded i18n column: locale → field → text.
type Texts map[string]map[string]string

// Parse decodes an i18n column (its ::text form). Bad or empty input gives
// no translations, never an error: English still shows.
func Parse(raw string) Texts {
	var t Texts
	if raw == "" || json.Unmarshal([]byte(raw), &t) != nil {
		return nil
	}
	return t
}

// Get returns the translation of field in locale, if there is one.
func (t Texts) Get(locale, field string) (string, bool) {
	if locale == Default || t == nil {
		return "", false
	}
	v, ok := t[locale][field]
	return v, ok && strings.TrimSpace(v) != ""
}

// Apply overwrites *dst with the translation of field, when there is one.
func (t Texts) Apply(locale, field string, dst *string) {
	if dst == nil {
		return
	}
	if v, ok := t.Get(locale, field); ok {
		*dst = v
	}
}

// Localize applies the translation stored in raw to each field → pointer.
func Localize(ctx context.Context, raw string, fields map[string]*string) {
	locale := From(ctx)
	if locale == Default || raw == "" || raw == "{}" {
		return
	}
	t := Parse(raw)
	for f, dst := range fields {
		t.Apply(locale, f, dst)
	}
}

// Validate checks translations an admin sends: only supported non-English
// locales, only the allowed fields, each at most maxLen characters.
func Validate(t Texts, allowed []string, maxLen int) (field, msg string, ok bool) {
	for locale, fields := range t {
		if locale == Default || !Valid(locale) {
			return "i18n", "locales must be hi or te", false
		}
		for f, v := range fields {
			if !slices.Contains(allowed, f) {
				return "i18n." + locale, "unknown field " + f + "; allowed: " + strings.Join(allowed, ", "), false
			}
			if len([]rune(v)) > maxLen {
				return "i18n." + locale + "." + f, "is too long", false
			}
		}
	}
	return "", "", true
}
