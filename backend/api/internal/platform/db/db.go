// Package db opens the PostgreSQL connection pool shared by all modules.
//
// Modules use the standard database/sql API with the pgx driver underneath.
// database/sql keeps repository code plain and testable, and pgx gives the
// best PostgreSQL wire support.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
)

// Options configures the pool.
type Options struct {
	URL      string
	MaxConns int32
	MinConns int32
	// ConnectWait is how long Connect keeps retrying while the database
	// starts (useful with Docker Compose and during RDS failover).
	ConnectWait time.Duration
}

// Connect opens a pool and waits until the database answers a ping.
func Connect(ctx context.Context, opts Options, log *slog.Logger) (*sql.DB, error) {
	pool, err := sql.Open("pgx", opts.URL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	pool.SetMaxOpenConns(int(opts.MaxConns))
	pool.SetMaxIdleConns(int(max(opts.MinConns, 2)))
	pool.SetConnMaxLifetime(time.Hour)
	pool.SetConnMaxIdleTime(15 * time.Minute)

	deadline := time.Now().Add(opts.ConnectWait)
	backoff := 250 * time.Millisecond
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = pool.PingContext(pingCtx)
		cancel()
		if err == nil {
			return pool, nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			_ = pool.Close()
			return nil, fmt.Errorf("database not reachable after %s: %w", opts.ConnectWait, err)
		}
		log.Info("waiting for database", "retry_in", backoff.String(), "error", err)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			_ = pool.Close()
			return nil, ctx.Err()
		}
		backoff = min(backoff*2, 4*time.Second)
	}
}

// Querier is satisfied by *sql.DB and *sql.Tx, so repository functions can
// run inside or outside a transaction.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// InTx runs fn in a transaction, committing on success and rolling back on
// error or panic.
func InTx(ctx context.Context, pool *sql.DB, fn func(tx *sql.Tx) error) (err error) {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
				err = errors.Join(err, rbErr)
			}
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
