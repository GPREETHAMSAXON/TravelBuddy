// Command api runs the TravelBuddy core API.
//
//	api            start the HTTP server
//	api -routes    print registered routes (used by the OpenAPI contract check)
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"travelbuddy/api/internal/app"
	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/health"
	"travelbuddy/api/internal/platform/logging"
	"travelbuddy/api/internal/platform/server"
)

func main() {
	printRoutes := flag.Bool("routes", false, "print registered routes and exit")
	healthcheck := flag.Bool("healthcheck", false, "probe the local /v1/health endpoint and exit 0 or 1 (for container health checks)")
	flag.Parse()

	if *healthcheck {
		os.Exit(probe())
	}

	if *printRoutes {
		// Route listing needs no configuration or database.
		_, rt := server.New(server.Deps{
			Config: config.Config{RateLimitRPS: 1, RateLimitBurst: 1, MaxBodyBytes: 1 << 20},
			Log:    slog.Default(),
		}, app.RouteOnlyModules()...)
		for _, r := range rt.Routes() {
			fmt.Printf("%s %s\n", r.Method, r.Path)
		}
		return
	}

	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

// probe calls the health endpoint on this container. The runtime image has
// no shell or curl, so the binary checks itself.
func probe() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/v1/health")
	if err != nil {
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	log := logging.New(os.Stdout, cfg.LogFormat, cfg.LogLevel, string(cfg.Env))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, db.Options{
		URL:         cfg.DatabaseURL,
		MaxConns:    cfg.DBMaxConns,
		MinConns:    cfg.DBMinConns,
		ConnectWait: cfg.DBConnectWait,
	}, log)
	if err != nil {
		return err
	}
	defer pool.Close()

	var out app.Out
	mods, err := app.Modules(cfg, pool, log, app.Options{Context: ctx, Out: &out})
	if err != nil {
		return err
	}
	checks := map[string]health.Checker{"database": health.CheckFunc(pool.PingContext)}
	for name, c := range out.Checks {
		checks[name] = c
	}

	h, _ := server.New(server.Deps{Config: cfg, Log: log, Checks: checks}, mods...)

	// The assistant's tools: for the AI service only, never public.
	if out.Internal != nil {
		go func() {
			if err := server.Run(ctx, cfg.AI.InternalAddr, out.Internal, cfg.ShutdownTimeout, log.With("listener", "internal")); err != nil {
				log.Error("internal listener failed", "error", err)
				stop()
			}
		}()
	}

	return server.Run(ctx, cfg.HTTPAddr, h, cfg.ShutdownTimeout, log)
}
