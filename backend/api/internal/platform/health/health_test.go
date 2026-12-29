package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"travelbuddy/api/internal/platform/httpx"
)

func serve(t *testing.T, h *Handler, path string) (*http.Response, map[string]any) {
	t.Helper()
	rt := httpx.NewRouter()
	h.Register(rt)
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body)
	}
	return rec.Result(), body
}

func TestHealthAlwaysOK(t *testing.T) {
	h := New(map[string]Checker{"database": CheckFunc(func(context.Context) error { return errors.New("down") })}, time.Second)
	res, body := serve(t, h, "/v1/health")
	if res.StatusCode != 200 || body["status"] != "ok" || body["version"] == nil {
		t.Fatalf("got %d %v", res.StatusCode, body)
	}
}

func TestReadyAllPass(t *testing.T) {
	ok := CheckFunc(func(context.Context) error { return nil })
	res, body := serve(t, New(map[string]Checker{"database": ok, "cache": ok}, time.Second), "/v1/ready")
	if res.StatusCode != 200 || body["status"] != "ready" {
		t.Fatalf("got %d %v", res.StatusCode, body)
	}
}

func TestReadyOneFails(t *testing.T) {
	ok := CheckFunc(func(context.Context) error { return nil })
	bad := CheckFunc(func(context.Context) error { return errors.New("dial tcp db:5432: refused") })
	res, body := serve(t, New(map[string]Checker{"database": bad, "cache": ok}, time.Second), "/v1/ready")
	if res.StatusCode != 503 || body["status"] != "unavailable" {
		t.Fatalf("got %d %v", res.StatusCode, body)
	}
	checks := body["checks"].(map[string]any)
	if checks["database"] != "failed" || checks["cache"] != "ok" {
		t.Fatalf("checks = %v", checks)
	}
}

func TestReadyTimesOut(t *testing.T) {
	slow := CheckFunc(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	start := time.Now()
	res, _ := serve(t, New(map[string]Checker{"database": slow}, 50*time.Millisecond), "/v1/ready")
	if res.StatusCode != 503 || time.Since(start) > time.Second {
		t.Fatalf("got %d after %v", res.StatusCode, time.Since(start))
	}
}
