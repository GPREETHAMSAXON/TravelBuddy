// Package privacy answers a person's request for their own data (DPDP Act
// 2023, right to access). It is the one place that reads across every
// module's schema, read-only, so it can't be built from module interfaces
// without each module growing an export method; keep this list in step when
// a module adds a table that holds personal data.
package privacy

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Secrets and capability tokens never leave, even to their owner: hashes,
// encrypted secrets, and tokens that grant access.
const strip = `- 'password_hash' - 'token_hash' - 'secret_enc' - 'code_hash' - 'code_digest' - 'share_token'
	- 'fingerprint' - 'id_hash' - 'state_hash' - 'fcm_token'`

// section is one part of the export. $1 is the user's ID.
type section struct{ name, query string }

func rows(table, where string) string {
	return `SELECT coalesce(jsonb_agg(to_jsonb(t) ` + strip + `), '[]'::jsonb) FROM ` + table + ` t WHERE ` + where
}

var sections = []section{
	{"account", `SELECT to_jsonb(t) ` + strip + ` FROM identity.users t WHERE id = $1::uuid`},
	{"consents", rows("identity.consents", "user_id = $1::uuid")},
	{"signInMethods", `SELECT coalesce(jsonb_agg(jsonb_build_object('provider', provider, 'email', email, 'createdAt', created_at)), '[]'::jsonb)
		FROM identity.external_identities WHERE user_id = $1::uuid`},
	{"sessions", `SELECT coalesce(jsonb_agg(jsonb_build_object('createdAt', created_at, 'userAgent', user_agent, 'ip', ip,
		'revokedAt', revoked_at, 'revokeReason', revoke_reason) ORDER BY created_at), '[]'::jsonb) FROM identity.sessions WHERE user_id = $1::uuid`},
	{"devices", rows("identity.devices", "user_id = $1::uuid")},
	{"twoFactor", `SELECT jsonb_build_object('enabled', EXISTS (SELECT 1 FROM identity.mfa_totp WHERE user_id = $1::uuid AND confirmed_at IS NOT NULL))`},
	{"travellerProfile", `SELECT to_jsonb(t) FROM profile.travellers t WHERE user_id = $1::uuid`},
	{"buddyProfile", `SELECT to_jsonb(t) FROM profile.buddies t WHERE user_id = $1::uuid`},
	{"availability", `SELECT jsonb_build_object(
		'weekly', (SELECT coalesce(jsonb_agg(to_jsonb(w)), '[]'::jsonb) FROM availability.weekly_slots w WHERE buddy_id = $1::uuid),
		'exceptions', (SELECT coalesce(jsonb_agg(to_jsonb(e)), '[]'::jsonb) FROM availability.exceptions e WHERE buddy_id = $1::uuid))`},
	{"identityVerification", rows("verification.cases", "user_id = $1::uuid")},
	{"badges", rows("verification.badges", "user_id = $1::uuid")},
	{"wishlist", rows("booking.wishlist_items", "user_id = $1::uuid")},
	{"tripCart", rows("booking.cart_items", "user_id = $1::uuid")},
	{"bookings", rows("booking.bookings", "traveller_id = $1::uuid OR buddy_id = $1::uuid")},
	{"messagesSent", rows("messaging.messages", "sender_id = $1::uuid")},
	{"payments", `SELECT coalesce(jsonb_agg(to_jsonb(p) ORDER BY p.created_at), '[]'::jsonb) FROM payment.payments p
		JOIN booking.bookings b ON b.id = p.booking_id WHERE b.traveller_id = $1::uuid`},
	{"refunds", `SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY r.created_at), '[]'::jsonb) FROM payment.refunds r
		JOIN booking.bookings b ON b.id = r.booking_id WHERE b.traveller_id = $1::uuid`},
	{"payoutAccount", `SELECT to_jsonb(t) FROM payment.payout_accounts t WHERE user_id = $1::uuid`},
	{"payouts", rows("payment.transfers", "buddy_id = $1::uuid")},
	{"reviewsWritten", rows("review.reviews", "author_id = $1::uuid")},
	{"reviewsAboutYou", `SELECT coalesce(jsonb_agg(jsonb_build_object('rating', rating, 'body', body, 'createdAt', created_at) ORDER BY created_at), '[]'::jsonb)
		FROM review.reviews WHERE subject_id = $1::uuid AND NOT hidden`},
	{"emergencyContacts", rows("safety.emergency_contacts", "user_id = $1::uuid")},
	{"sosIncidents", rows("safety.incidents", "user_id = $1::uuid")},
	{"sosLocations", `SELECT coalesce(jsonb_agg(jsonb_build_object('incidentId', p.incident_id, 'at', p.at,
		'lat', ST_Y(p.location::geometry), 'lng', ST_X(p.location::geometry), 'accuracyM', p.accuracy_m) ORDER BY p.at), '[]'::jsonb)
		FROM safety.location_pings p JOIN safety.incidents i ON i.id = p.incident_id WHERE i.user_id = $1::uuid`},
	{"emergencyCalls", rows("safety.emergency_calls", "user_id = $1::uuid")},
	{"assistantConversations", rows("assistant.sessions", "user_id = $1::uuid")},
	{"assistantMessages", rows("assistant.messages", "user_id = $1::uuid")},
	{"assistantFeedback", rows("assistant.feedback", "user_id = $1::uuid")},
	{"notifications", rows("platform.notifications", "user_id = $1::uuid")},
	{"uploads", rows("platform.uploads", "user_id = $1::uuid")},
	{"activityLog", `SELECT coalesce(jsonb_agg(jsonb_build_object('at', occurred_at, 'action', action, 'ip', ip) ORDER BY occurred_at DESC), '[]'::jsonb)
		FROM (SELECT occurred_at, action, ip FROM platform.audit_log WHERE actor_user_id = $1::uuid ORDER BY occurred_at DESC LIMIT 1000) a`},
}

// Export collects everything TravelBuddy holds about the user.
func Export(ctx context.Context, pool *sql.DB, userID string) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	tx, err := pool.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, s := range sections {
		var raw sql.NullString
		if err := tx.QueryRowContext(ctx, s.query, userID).Scan(&raw); err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if raw.Valid {
			out[s.name] = json.RawMessage(raw.String)
		} else {
			out[s.name] = json.RawMessage("null")
		}
	}
	return out, nil
}

// Module serves GET /v1/me/export.
type Module struct {
	pool     *sql.DB
	verifier *auth.Verifier
	limiter  httpx.Limiter
}

// NewModule returns the privacy module.
func NewModule(pool *sql.DB, v *auth.Verifier, l httpx.Limiter) *Module {
	return &Module{pool: pool, verifier: v, limiter: l}
}

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	rt.Handle(http.MethodGet, "/v1/me/export", httpx.RateLimit(m.limiter, nil)(auth.RequireAuth(m.verifier)(http.HandlerFunc(m.export))))
}

func (m *Module) export(w http.ResponseWriter, r *http.Request) {
	user := auth.MustPrincipal(r.Context()).UserID
	data, err := Export(r.Context(), m.pool, user)
	if err != nil {
		httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
		return
	}
	if _, err := m.pool.ExecContext(r.Context(), `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, ip)
		VALUES ($1::uuid, 'user', 'privacy.exported', 'user', $1, NULLIF($2, '')::inet)`, user, httpx.ClientIPFrom(r.Context())); err != nil {
		httpx.Fail(w, r, err, logging.FromContext(r.Context()).Error)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="travelbuddy-data-`+time.Now().UTC().Format("2006-01-02")+`.json"`)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"exportedAt": time.Now().UTC(),
		"note": "Everything TravelBuddy holds about you, from every part of the service. Amounts are in paise. " +
			"Identity document images are not included: they are deleted 30 days after the decision.",
		"data": data,
	})
}
