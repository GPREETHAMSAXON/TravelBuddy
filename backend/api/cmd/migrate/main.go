// Command migrate applies the embedded SQL migrations with goose.
//
//	migrate up        apply all pending migrations (default)
//	migrate down      roll back the most recent migration
//	migrate status    list applied and pending migrations
//
// It reads the database settings the API uses (DATABASE_URL, or DB_HOST,
// DB_USER, DB_PASSWORD and DB_NAME). In ECS it runs as a one-off
// task before the new API version starts.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("migrate failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cmd := "up"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	// Same rules as the API: DATABASE_URL, or DB_HOST/DB_USER/DB_PASSWORD/DB_NAME.
	dbURL, err := config.DatabaseURL()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	sqlDB, err := sql.Open("pgx", dbURL)
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	if err := waitForDB(ctx, sqlDB); err != nil {
		return err
	}

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}

	switch cmd {
	case "up":
		return goose.UpContext(ctx, sqlDB, ".")
	case "down":
		return goose.DownContext(ctx, sqlDB, ".")
	case "status":
		return goose.StatusContext(ctx, sqlDB, ".")
	default:
		return fmt.Errorf("unknown command %q (use up, down or status)", cmd)
	}
}

func waitForDB(ctx context.Context, db *sql.DB) error {
	var err error
	for i := 0; i < 30; i++ {
		if err = db.PingContext(ctx); err == nil {
			return nil
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return fmt.Errorf("database not reachable: %w", err)
}
