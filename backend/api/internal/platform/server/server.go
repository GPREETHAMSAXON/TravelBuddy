// Package server assembles the router, middleware and modules, and runs the
// HTTP server with graceful shutdown.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/internal/platform/health"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/i18n"
)

// Deps are the shared dependencies modules receive.
type Deps struct {
	Config config.Config
	Log    *slog.Logger
	// Checks are readiness checks keyed by dependency name.
	Checks map[string]health.Checker
}

// Module is implemented by every feature module (identity, booking, ...).
type Module interface {
	Register(rt *httpx.Router)
}

// New builds the router with all modules and wraps it in the middleware
// stack. It returns the handler and the router (for route listing).
func New(d Deps, modules ...Module) (http.Handler, *httpx.Router) {
	rt := httpx.NewRouter()
	health.New(d.Checks, 2*time.Second).Register(rt)
	for _, m := range modules {
		m.Register(rt)
	}

	isProbe := func(r *http.Request) bool {
		return r.URL.Path == "/v1/health" || r.URL.Path == "/v1/ready"
	}

	// Order matters. Middleware that clones the request (RequestID,
	// ClientIP, the language) runs outside AccessLog so the request
	// AccessLog holds is the one the router fills in with the matched route
	// pattern (route labels in logs and metrics).
	h := httpx.Chain(rt,
		httpx.RequestID(d.Log),
		httpx.ClientIP(d.Config.TrustProxy),
		i18n.Middleware,
		httpx.AccessLog(),
		httpx.Recover(),
		httpx.SecurityHeaders(d.Config.Env != config.EnvLocal),
		httpx.CORS(d.Config.CORSAllowedOrigins),
		httpx.RateLimit(httpx.NewMemoryLimiter(d.Config.RateLimitRPS, d.Config.RateLimitBurst), isProbe),
		httpx.MaxBody(d.Config.MaxBodyBytes),
	)
	return h, rt
}

// Run serves h on addr until ctx is cancelled, then drains in-flight requests
// for up to shutdownTimeout.
func Run(ctx context.Context, addr string, h http.Handler, shutdownTimeout time.Duration, log *slog.Logger) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down", "timeout", shutdownTimeout.String())
	// ctx is already cancelled, so drain with a fresh deadline.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return nil
}
