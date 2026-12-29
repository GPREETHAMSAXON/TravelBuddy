package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/internal/platform/health"
	"travelbuddy/api/internal/platform/httpx"
)

func testDeps(buf *bytes.Buffer) Deps {
	return Deps{
		Config: config.Config{
			Env:            config.EnvStaging,
			MaxBodyBytes:   1 << 20,
			RateLimitRPS:   100,
			RateLimitBurst: 100,
		},
		Log:    slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Checks: map[string]health.Checker{"database": health.CheckFunc(func(context.Context) error { return nil })},
	}
}

type echoModule struct{}

func (echoModule) Register(rt *httpx.Router) {
	rt.HandleFunc(http.MethodGet, "/v1/echo/{word}", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"word": r.PathValue("word")})
	})
}

func TestStackEndToEnd(t *testing.T) {
	var logs bytes.Buffer
	h, rt := New(testDeps(&logs), echoModule{})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/echo/hello", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "hello") {
		t.Fatalf("echo: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("X-Request-ID") == "" || rec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatalf("missing headers: %v", rec.Header())
	}

	// The access log records the matched route pattern, not just the path.
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line); err != nil {
		t.Fatalf("log line: %v: %s", err, logs.String())
	}
	if line["route"] != "GET /v1/echo/{word}" || line["request_id"] == nil {
		t.Fatalf("log line = %v", line)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/ready", nil))
	if rec.Code != 200 {
		t.Fatalf("ready: %d", rec.Code)
	}

	want := []httpx.Route{
		{Method: "GET", Path: "/v1/echo/{word}"},
		{Method: "GET", Path: "/v1/health"},
		{Method: "GET", Path: "/v1/ready"},
	}
	got := rt.Routes()
	if len(got) != len(want) {
		t.Fatalf("routes = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("routes = %v, want %v", got, want)
		}
	}
}
