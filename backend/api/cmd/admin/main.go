// Command admin runs operator tasks against the database.
//
//	admin grant-admin  <email>   give an account the reviewer (admin) role
//	admin revoke-admin <email>   take it away and sign the account out
//	admin purge-kyc              delete identity-document images past retention
//	admin db-check               read-only summary of the data (restore drill)
//	admin import-city <file> [--dry-run]
//	                             load or update a city pack (cities/README.md)
//	admin eval-recs [k]          offline evaluation of the recommender on today's data
//	admin retrain-recs           train the recommendation model now (also runs nightly)
//	admin check-config           check the settings as the API would load them
//	admin breach-notice --to all|<ids-or-emails-file> --subject <text> --body <file> [--send]
//	                             email affected people after a data breach (dry run
//	                             unless --send); writes a CSV record next to the body
//
// It reads the same settings as the API. In AWS run it as a one-off ECS
// task; purge-kyc runs daily on a schedule. Roles travel in access tokens,
// so a change takes effect at the next token refresh (at most 15 minutes).
// revoke-admin also ends the account's sessions, so no new token is issued.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"travelbuddy/api/internal/app"
	"travelbuddy/api/internal/catalog"
	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/internal/platform/logging"
	"travelbuddy/api/internal/privacy"
	"travelbuddy/api/internal/recommend"
)

const usage = "usage: admin grant-admin <email> | revoke-admin <email> | purge-kyc | db-check | import-city <file.json> [--dry-run] | eval-recs [k] | retrain-recs | check-config | breach-notice --to all|<file> --subject <text> --body <file> [--send]"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "admin:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()

	switch args[0] {
	case "grant-admin", "revoke-admin":
		if len(args) != 2 || !strings.Contains(args[1], "@") {
			return errors.New(usage)
		}
		dbURL, err := config.DatabaseURL()
		if err != nil {
			return err
		}
		pool, err := sql.Open("pgx", dbURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		return setAdmin(ctx, pool, strings.ToLower(strings.TrimSpace(args[1])), args[0] == "grant-admin")
	case "db-check":
		dbURL, err := config.DatabaseURL()
		if err != nil {
			return err
		}
		pool, err := sql.Open("pgx", dbURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		return dbCheck(ctx, pool, os.Stdout)
	case "import-city":
		if len(args) < 2 || len(args) > 3 || (len(args) == 3 && args[2] != "--dry-run") {
			return errors.New(usage)
		}
		return importCity(ctx, args[1], len(args) == 3)
	case "eval-recs", "retrain-recs":
		k := recommend.EvalK
		if args[0] == "eval-recs" && len(args) == 2 {
			n, err := fmt.Sscan(args[1], &k)
			if n != 1 || err != nil || k < 1 || k > 100 {
				return errors.New(usage)
			}
		} else if len(args) != 1 {
			return errors.New(usage)
		}
		dbURL, err := config.DatabaseURL()
		if err != nil {
			return err
		}
		pool, err := sql.Open("pgx", dbURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		svc := recommend.NewService(pool, catalog.NewService(pool, nil, nil), slog.New(slog.NewTextHandler(os.Stderr, nil)))
		var out any
		if args[0] == "eval-recs" {
			out, err = svc.Evaluate(ctx, k)
		} else {
			out, err = svc.Retrain(ctx)
		}
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	case "breach-notice":
		return breachNotice(ctx, args[1:])
	case "check-config":
		if _, err := config.Load(); err != nil {
			for _, line := range strings.Split(err.Error(), "\n") {
				fmt.Println("✗", line)
			}
			return errors.New("settings would not start the API")
		}
		fmt.Println("✓ settings OK")
		return nil
	case "purge-kyc":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		log := logging.New(os.Stderr, cfg.LogFormat, cfg.LogLevel, string(cfg.Env))
		pool, err := sql.Open("pgx", cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		svc, err := app.Purger(cfg, pool, log)
		if err != nil {
			return err
		}
		total := 0
		for {
			n, err := svc.PurgeFiles(ctx)
			total += n
			if err != nil {
				return fmt.Errorf("purged %d cases before failing: %w", total, err)
			}
			if n == 0 {
				break
			}
		}
		slog.Info("kyc purge finished", "cases", total)
		return nil
	}
	return errors.New(usage)
}

func setAdmin(ctx context.Context, pool *sql.DB, email string, grant bool) error {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var userID string
	err = tx.QueryRowContext(ctx, `
		SELECT id::text FROM identity.users WHERE lower(email) = $1 AND status = 'active'`, email).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("no active account with email %s", email)
	}
	if err != nil {
		return err
	}
	action := "admin.granted"
	if grant {
		_, err = tx.ExecContext(ctx, `
			UPDATE identity.users SET roles = array_append(roles, 'admin')
			WHERE id = $1::uuid AND NOT ('admin' = ANY (roles))`, userID)
	} else {
		action = "admin.revoked"
		if _, err = tx.ExecContext(ctx, `UPDATE identity.users SET roles = array_remove(roles, 'admin') WHERE id = $1::uuid`, userID); err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE identity.sessions SET revoked_at = now(), revoke_reason = 'admin_role_revoked' WHERE user_id = $1::uuid AND revoked_at IS NULL`, userID)
		}
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO platform.audit_log (actor_role, action, target_type, target_id, metadata)
		VALUES ('system', $1, 'user', $2, jsonb_build_object('via', 'cmd/admin'))`, action, userID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Printf("%s: %s (%s)\n", action, email, userID)
	return nil
}

// dbCheck prints what a restored database holds: the schema version, row
// counts of the tables that matter, the newest write (the effective recovery
// point) and whether the ledger still balances. Read-only, so it is safe
// against production too.
func dbCheck(ctx context.Context, pool *sql.DB, w io.Writer) error {
	tx, err := pool.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hasGoose bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('public.goose_db_version') IS NOT NULL`).Scan(&hasGoose); err != nil {
		return err
	}
	if hasGoose {
		var version int64
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(version_id), 0) FROM public.goose_db_version WHERE is_applied`).Scan(&version); err != nil {
			return fmt.Errorf("schema version: %w", err)
		}
		fmt.Fprintf(w, "schema version     %d\n", version)
	} else {
		fmt.Fprintln(w, "schema version     unknown (no goose_db_version table)")
	}
	for _, t := range []string{
		"identity.users", "booking.bookings", "messaging.messages", "payment.payments",
		"payment.postings", "safety.incidents", "verification.cases", "platform.audit_log",
	} {
		var n int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+t).Scan(&n); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
		fmt.Fprintf(w, "%-18s %d\n", t, n)
	}
	var newest sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT greatest(
		(SELECT max(occurred_at) FROM platform.audit_log),
		(SELECT max(created_at) FROM messaging.messages),
		(SELECT max(updated_at) FROM booking.bookings))`).Scan(&newest); err != nil {
		return err
	}
	if newest.Valid {
		fmt.Fprintf(w, "newest write       %s\n", newest.Time.UTC().Format(time.RFC3339))
	}
	var debit, credit int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(debit_paise), 0), coalesce(sum(credit_paise), 0) FROM payment.postings`).Scan(&debit, &credit); err != nil {
		return err
	}
	fmt.Fprintf(w, "ledger             debits %d, credits %d\n", debit, credit)
	if debit != credit {
		return fmt.Errorf("ledger does not balance: debits %d, credits %d", debit, credit)
	}
	fmt.Fprintln(w, "ok")
	return nil
}

// importCity loads a city pack. The catalog service needs no media or
// matching here: packs carry no photos.
func importCity(ctx context.Context, path string, dryRun bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	pack, err := catalog.ReadPack(f)
	if err != nil {
		return err
	}
	dbURL, err := config.DatabaseURL()
	if err != nil {
		return err
	}
	pool, err := sql.Open("pgx", dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	rep, err := catalog.NewService(pool, nil, nil).ImportPack(ctx, pack, dryRun)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(out))
	return nil
}

// breachNotice: see privacy.SendBreachNotices. Without --send it only
// counts recipients and prints the first notice, so the text can be
// checked before anything goes out.
func breachNotice(ctx context.Context, args []string) error {
	var to, subject, bodyPath string
	send := false
	for i := 0; i < len(args); i++ {
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch args[i] {
		case "--to":
			to = next()
		case "--subject":
			subject = next()
		case "--body":
			bodyPath = next()
		case "--send":
			send = true
		default:
			return fmt.Errorf("breach-notice: unknown argument %q", args[i])
		}
	}
	if to == "" || subject == "" || bodyPath == "" {
		return errors.New("breach-notice needs --to, --subject and --body")
	}
	body, err := os.ReadFile(bodyPath)
	if err != nil {
		return err
	}
	notice := privacy.BreachNotice{Subject: subject, Body: string(body)}
	if err := notice.Validate(); err != nil {
		return err
	}
	var ids []string
	all := to == "all"
	if !all {
		raw, err := os.ReadFile(to)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if v := strings.TrimSpace(strings.Split(line, ",")[0]); v != "" && !strings.HasPrefix(v, "#") {
				ids = append(ids, v)
			}
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logging.New(os.Stderr, cfg.LogFormat, cfg.LogLevel, string(cfg.Env))
	pool, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	rs, noEmail, err := privacy.BreachRecipients(ctx, pool, all, ids)
	if err != nil {
		return err
	}
	fmt.Printf("%d people to email, %d without an email\n", len(rs), len(noEmail))
	if !send {
		if len(rs) > 0 {
			fmt.Printf("\n--- First notice (to %s) ---\nSubject: %s\n\n%s\n---\n", rs[0].Email, subject, strings.ReplaceAll(notice.Body, "{name}", rs[0].Name))
		}
		fmt.Println("Dry run: nothing was sent. Add --send to send.")
		return nil
	}
	if cfg.Auth.EmailProvider != "smtp" {
		return errors.New("email is not set up on this server (run ./set-email.sh first)")
	}
	recPath := strings.TrimSuffix(bodyPath, ".txt") + "-sent-" + time.Now().UTC().Format("20060102-150405") + ".csv"
	rec, err := os.Create(recPath)
	if err != nil {
		return err
	}
	defer rec.Close()
	// Gmail: about 20 a minute keeps well inside its sending limits.
	sent, failed, err := privacy.SendBreachNotices(ctx, app.Mailer(cfg, log), rs, notice, 3*time.Second, rec)
	fmt.Println(privacy.Summary(sent, failed, len(noEmail)))
	fmt.Println("Record for the Board report:", recPath)
	return err
}
