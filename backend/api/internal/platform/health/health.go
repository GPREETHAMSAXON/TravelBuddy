// Package health serves liveness and readiness endpoints.
//
//   - GET /v1/health answers 200 while the process is running. Load balancers
//     and ECS use it to decide whether to restart a task.
//   - GET /v1/ready answers 200 only when every dependency check passes, and
//     503 otherwise. The load balancer uses it to decide whether to send
//     traffic to a task.
package health

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	"travelbuddy/api/internal/platform/buildinfo"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Checker reports whether one dependency is usable.
type Checker interface {
	Check(ctx context.Context) error
}

// CheckFunc adapts a function to Checker.
type CheckFunc func(ctx context.Context) error

// Check implements Checker.
func (f CheckFunc) Check(ctx context.Context) error { return f(ctx) }

// Handler serves the health endpoints.
type Handler struct {
	checks  map[string]Checker
	timeout time.Duration
	started time.Time
}

// New returns a Handler running checks with the given per-request timeout.
func New(checks map[string]Checker, timeout time.Duration) *Handler {
	return &Handler{checks: checks, timeout: timeout, started: time.Now()}
}

// Register adds the endpoints to rt.
func (h *Handler) Register(rt *httpx.Router) {
	rt.HandleFunc(http.MethodGet, "/v1/health", h.health)
	rt.HandleFunc(http.MethodGet, "/v1/ready", h.ready)
}

// HealthResponse is the body of GET /v1/health.
type HealthResponse struct {
	Status        string `json:"status"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, HealthResponse{
		Status:        "ok",
		Version:       buildinfo.Version,
		Commit:        buildinfo.Commit,
		UptimeSeconds: int64(time.Since(h.started).Seconds()),
	})
}

// ReadyResponse is the body of GET /v1/ready.
type ReadyResponse struct {
	Status string            `json:"status"` // "ready" | "unavailable"
	Checks map[string]string `json:"checks"` // name -> "ok" | "failed"
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	names := make([]string, 0, len(h.checks))
	for n := range h.checks {
		names = append(names, n)
	}
	sort.Strings(names)

	results := make(map[string]string, len(names))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func(name string, c Checker) {
			defer wg.Done()
			status := "ok"
			if err := c.Check(ctx); err != nil {
				status = "failed"
				// The error goes to logs only: it can contain hostnames.
				logging.FromContext(r.Context()).Warn("readiness check failed", "check", name, "error", err)
			}
			mu.Lock()
			results[name] = status
			mu.Unlock()
		}(name, h.checks[name])
	}
	wg.Wait()

	resp := ReadyResponse{Status: "ready", Checks: results}
	code := http.StatusOK
	for _, s := range results {
		if s != "ok" {
			resp.Status, code = "unavailable", http.StatusServiceUnavailable
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, code, resp)
}
