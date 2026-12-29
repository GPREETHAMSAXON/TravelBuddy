package privacy

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"travelbuddy/api/internal/platform/metrics"
)

// A Rule deletes rows that have served their purpose (DPDP: personal data is
// kept only as long as needed). Each rule's delete must be safe to repeat and
// must only match rows older than its period.
//
// No period is under one year: DPDP Rules 2025 (Rule 6, in force from May
// 2027) require personal data, traffic data and logs of processing to be kept
// for at least a year for breach investigation.
type Rule struct {
	Name   string
	Keep   string // human-readable period, for the audit log and docs
	Delete string // DELETE ... WHERE ctid IN (SELECT ctid ... LIMIT $1)
}

// Rules is the retention schedule enforced by code. Other data has its own
// job (identity-document images: verification.PurgeFiles, 30 days after the
// decision; SOS locations: safety.PurgePings, 90 days) or is kept on purpose
// (bookings, payments and the ledger: tax and RBI record-keeping; the audit
// log). docs/compliance/dpdp-checklist.md lists the whole schedule.
var Rules = []Rule{
	{"otp_challenges", "1 year after expiry", `
		DELETE FROM identity.otp_challenges WHERE ctid IN (
		    SELECT ctid FROM identity.otp_challenges WHERE expires_at < now() - interval '1 year' LIMIT $1)`},
	{"sessions", "1 year after a sign-in ends", `
		DELETE FROM identity.sessions WHERE ctid IN (
		    SELECT ctid FROM identity.sessions
		    WHERE family_expires_at < now() - interval '1 year'
		       OR (revoked_at IS NOT NULL AND revoked_at < now() - interval '1 year')
		    LIMIT $1)`},
	{"session_mfa", "with its sign-in", `
		DELETE FROM identity.session_mfa m WHERE ctid IN (
		    SELECT m2.ctid FROM identity.session_mfa m2
		    WHERE m2.verified_at < now() - interval '1 year'
		      AND NOT EXISTS (SELECT 1 FROM identity.sessions s WHERE s.family_id = m2.family_id)
		    LIMIT $1)`},
	{"outbox", "1 year after publishing", `
		DELETE FROM platform.outbox WHERE ctid IN (
		    SELECT ctid FROM platform.outbox WHERE published_at < now() - interval '1 year' LIMIT $1)`},
	{"notifications", "1 year", `
		DELETE FROM platform.notifications WHERE ctid IN (
		    SELECT ctid FROM platform.notifications WHERE created_at < now() - interval '1 year' LIMIT $1)`},
	{"assistant_sessions", "1 year after the last message", `
		DELETE FROM assistant.sessions WHERE ctid IN (
		    SELECT ctid FROM assistant.sessions WHERE last_message_at < now() - interval '1 year' LIMIT $1)`},
	{"assistant_usage", "400 days", `
		DELETE FROM assistant.usage_daily WHERE ctid IN (
		    SELECT ctid FROM assistant.usage_daily WHERE day < current_date - 400 LIMIT $1)`},
	{"partner_clicks", "400 days (commission disputes settle within a year)", `
		DELETE FROM partner.clicks WHERE ctid IN (
		    SELECT ctid FROM partner.clicks WHERE created_at < now() - interval '400 days' LIMIT $1)`},
}

const retentionBatch = 5000

// Retention runs the rules in small batches, so no delete holds locks for
// long, and records one audit entry per run that removed anything.
type Retention struct {
	pool  *sql.DB
	log   *slog.Logger
	rules []Rule
}

// NewRetention uses Rules.
func NewRetention(pool *sql.DB, log *slog.Logger) *Retention {
	return &Retention{pool: pool, log: log, rules: Rules}
}

// Run applies every rule once and returns rows deleted per rule.
func (r *Retention) Run(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for _, rule := range r.rules {
		for {
			res, err := r.pool.ExecContext(ctx, rule.Delete, retentionBatch)
			if err != nil {
				return out, fmt.Errorf("retention %s: %w", rule.Name, err)
			}
			n, _ := res.RowsAffected()
			out[rule.Name] += n
			if n < retentionBatch {
				break
			}
		}
	}
	var total int64
	for name, n := range out {
		total += n
		if n == 0 {
			delete(out, name)
		}
	}
	if total > 0 {
		metrics.Count("RetentionDeleted", float64(total))
		meta, _ := json.Marshal(map[string]any{"deleted": out})
		if _, err := r.pool.ExecContext(ctx, `
			INSERT INTO platform.audit_log (actor_role, action, target_type, target_id, metadata)
			VALUES ('system', 'privacy.retention', 'database', 'retention', $1::jsonb)`, string(meta)); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Loop runs the rules soon after start and then every interval.
func (r *Retention) Loop(ctx context.Context, interval time.Duration) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = interval
		if n, err := r.Run(ctx); err != nil && ctx.Err() == nil {
			r.log.Error("retention run failed", "error", err)
		} else if len(n) > 0 {
			r.log.Info("retention removed old data", "deleted", n)
		}
	}
}
