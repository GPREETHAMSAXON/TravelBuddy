package httpx

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func decodeProblem(t *testing.T, res *http.Response) Problem {
	t.Helper()
	if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type = %q, want application/problem+json", ct)
	}
	var p Problem
	if err := json.NewDecoder(res.Body).Decode(&p); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	return p
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestRouterNotFoundAndMethodNotAllowed(t *testing.T) {
	rt := NewRouter()
	rt.HandleFunc(http.MethodGet, "/v1/things/{id}", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
	})
	h := Chain(rt, RequestID(quietLogger()))

	// Match.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/things/42", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"42"`) {
		t.Fatalf("match: got %d %s", rec.Code, rec.Body)
	}

	// 404.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/nope", nil))
	res := rec.Result()
	p := decodeProblem(t, res)
	if res.StatusCode != 404 || p.Type != ProblemTypeBase+CodeNotFound || p.RequestID == "" || p.Instance != "/v1/nope" {
		t.Fatalf("404: got %d %+v", res.StatusCode, p)
	}

	// 405 keeps the Allow header.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/v1/things/42", nil))
	res = rec.Result()
	p = decodeProblem(t, res)
	if res.StatusCode != 405 || p.Type != ProblemTypeBase+CodeMethodNotAllowed {
		t.Fatalf("405: got %d %+v", res.StatusCode, p)
	}
	if allow := res.Header.Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("Allow header = %q", allow)
	}
}

func TestRouterRoutesSorted(t *testing.T) {
	rt := NewRouter()
	noop := func(http.ResponseWriter, *http.Request) {}
	rt.HandleFunc(http.MethodPost, "/v1/b", noop)
	rt.HandleFunc(http.MethodGet, "/v1/b", noop)
	rt.HandleFunc(http.MethodGet, "/v1/a", noop)
	got := rt.Routes()
	want := []Route{{"GET", "/v1/a"}, {"GET", "/v1/b"}, {"POST", "/v1/b"}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("routes = %v, want %v", got, want)
		}
	}
}

func TestRequestIDAcceptsValidAndReplacesInvalid(t *testing.T) {
	var seen string
	h := RequestID(quietLogger())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFrom(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(RequestIDHeader, "abc-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if seen != "abc-123" || rec.Header().Get(RequestIDHeader) != "abc-123" {
		t.Fatalf("valid id not kept: %q", seen)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(RequestIDHeader, "bad id\nwith newline")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if seen == "" || strings.Contains(seen, " ") || len(seen) != 32 {
		t.Fatalf("invalid id not replaced: %q", seen)
	}
}

func TestRecoverReturnsProblem(t *testing.T) {
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		RequestID(quietLogger()), Recover())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	res := rec.Result()
	p := decodeProblem(t, res)
	if res.StatusCode != 500 || p.Type != ProblemTypeBase+CodeInternal || strings.Contains(p.Detail, "boom") {
		t.Fatalf("got %d %+v", res.StatusCode, p)
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		name  string
		trust bool
		xff   string
		want  string
	}{
		{"untrusted ignores header", false, "1.2.3.4", "10.0.0.9"},
		{"trusted uses rightmost", true, "6.6.6.6, 1.2.3.4", "1.2.3.4"},
		{"trusted skips garbage", true, "1.2.3.4, not-an-ip", "1.2.3.4"},
		{"trusted no header", true, "", "10.0.0.9"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got string
			h := ClientIP(c.trust)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = ClientIPFrom(r.Context())
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = "10.0.0.9:5555"
			if c.xff != "" {
				req.Header.Set("X-Forwarded-For", c.xff)
			}
			h.ServeHTTP(httptest.NewRecorder(), req)
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestMemoryLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewMemoryLimiter(1, 2)
	l.now = func() time.Time { return now }

	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("first request should pass")
	}
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("second request (burst) should pass")
	}
	ok, wait := l.Allow("a")
	if ok || wait <= 0 || wait > time.Second {
		t.Fatalf("third request should be limited, got ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("other keys are independent")
	}
	now = now.Add(time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("token should refill after one second")
	}
}

func TestRateLimitMiddleware(t *testing.T) {
	l := NewMemoryLimiter(0.001, 1)
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }),
		RequestID(quietLogger()), ClientIP(false), RateLimit(l, nil))

	do := func() *http.Response {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "9.9.9.9:1"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Result()
	}
	if res := do(); res.StatusCode != 204 {
		t.Fatalf("first: %d", res.StatusCode)
	}
	res := do()
	if res.StatusCode != 429 || res.Header.Get("Retry-After") == "" {
		t.Fatalf("second: %d retry-after=%q", res.StatusCode, res.Header.Get("Retry-After"))
	}
	decodeProblem(t, res)
}

func TestCORS(t *testing.T) {
	h := CORS([]string{"https://admin.example"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))

	req := httptest.NewRequest(http.MethodOptions, "/v1/x", nil)
	req.Header.Set("Origin", "https://admin.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "https://admin.example" {
		t.Fatalf("preflight: %d %v", rec.Code, rec.Header())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/x", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unlisted origin must not get CORS headers")
	}
}

func TestDecodeJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	cases := []struct {
		name, ct, body string
		status         int
	}{
		{"ok", "application/json", `{"name":"x"}`, 0},
		{"empty", "application/json", ``, 400},
		{"syntax", "application/json", `{"name":`, 400},
		{"unknown field", "application/json", `{"nam":"x"}`, 400},
		{"wrong type", "application/json", `{"name":1}`, 400},
		{"two objects", "application/json", `{"name":"a"}{"name":"b"}`, 400},
		{"wrong content type", "text/plain", `{"name":"x"}`, 415},
		{"too large", "application/json", `{"name":"` + strings.Repeat("x", 100) + `"}`, 413},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(c.body))
			req.Header.Set("Content-Type", c.ct)
			req.Body = http.MaxBytesReader(httptest.NewRecorder(), req.Body, 64)
			var b body
			p := DecodeJSON(req, &b)
			switch {
			case c.status == 0 && p != nil:
				t.Fatalf("unexpected problem %+v", p)
			case c.status != 0 && (p == nil || p.Status != c.status):
				t.Fatalf("want status %d, got %+v", c.status, p)
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := SecurityHeaders(true)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, k := range []string{"X-Content-Type-Options", "Strict-Transport-Security", "Content-Security-Policy"} {
		if rec.Header().Get(k) == "" {
			t.Errorf("missing %s", k)
		}
	}
}

func TestModuleOf(t *testing.T) {
	for pattern, want := range map[string]string{
		"GET /v1/bookings/{id}":          "bookings",
		"GET /v1/buddies/me/bookings":    "buddies",
		"GET /v1/me/mfa":                 "me",
		"POST /v1/me/emergency-contacts": "me",
		"GET /v1/me":                     "me",
		"GET /v1/ready":                  "ready",
		"GET /t/{token}":                 "{token}",
		"GET /":                          "other",
	} {
		if got := moduleOf(pattern); got != want {
			t.Errorf("moduleOf(%q) = %q, want %q", pattern, got, want)
		}
	}
}
