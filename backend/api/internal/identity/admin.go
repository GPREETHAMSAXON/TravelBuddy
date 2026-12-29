package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/httpx"
)

var (
	errUserNotFound   = &Error{Status: 404, Code: "not-found", Detail: "user not found"}
	errSuspendSelf    = &Error{Status: 409, Code: "cannot-suspend-self", Detail: "you cannot suspend your own account"}
	errReasonRequired = &Error{Status: 422, Code: "validation-failed", Field: "reason", Detail: "reason must be 10 to 1000 characters"}
)

// AccountStatus is what an admin sees after suspending or reinstating.
type AccountStatus struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// SetSuspended suspends an account (no sign-in, no refresh, hidden from
// search and booking; every session ends at once, so access tokens stop
// working within 15 minutes) or reinstates it. Deleted accounts can't be
// changed. Each change is audited with the admin and the reason.
func (s *Service) SetSuspended(ctx context.Context, adminID, userID string, suspend bool, reason string, m Meta) (AccountStatus, error) {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 10 || n > 1000 {
		return AccountStatus{}, errReasonRequired
	}
	if suspend && adminID == userID {
		return AccountStatus{}, errSuspendSelf
	}
	from, to, action := "active", "suspended", "user.suspended"
	if !suspend {
		from, to, action = "suspended", "active", "user.reinstated"
	}
	out := AccountStatus{ID: userID}
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRowContext(ctx, `SELECT status FROM identity.users WHERE id = $1::uuid FOR UPDATE`, userID).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) || status == "deleted" {
			return errUserNotFound
		}
		if err != nil {
			return err
		}
		out.Status = to
		if status != from { // already in the wanted state: nothing to do
			out.Status = status
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE identity.users SET status = $2, updated_at = now() WHERE id = $1::uuid`, userID, to); err != nil {
			return err
		}
		if suspend {
			if err := s.store.revokeUserSessions(ctx, tx, userID, "suspended"); err != nil {
				return err
			}
		}
		return s.store.audit(ctx, tx, adminID, action, userID, m, map[string]any{"reason": reason})
	})
	return out, err
}

func (m *Module) suspend(w http.ResponseWriter, r *http.Request)   { m.setSuspended(w, r, true) }
func (m *Module) reinstate(w http.ResponseWriter, r *http.Request) { m.setSuspended(w, r, false) }

func (m *Module) setSuspended(w http.ResponseWriter, r *http.Request, suspend bool) {
	userID := r.PathValue("userId")
	if !httpx.ValidUUID(userID) {
		httpx.Error(w, r, http.StatusNotFound, "not-found", "user not found")
		return
	}
	var b struct {
		Reason string `json:"reason"`
	}
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	st, err := m.svc.SetSuspended(r.Context(), auth.MustPrincipal(r.Context()).UserID, userID, suspend, b.Reason, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

// AdminUser is an account as the admin console lists it.
type AdminUser struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"displayName"`
	Email       *string   `json:"email"`
	Phone       *string   `json:"phone"`
	Roles       []string  `json:"roles"`
	Status      string    `json:"status"`
	Badges      []string  `json:"badges"`
	CreatedAt   time.Time `json:"createdAt"`
}

// SearchUsers finds accounts by exact ID, email, phone, or part of the name
// (at most 50). Every search is audited: it reveals contact details.
func (s *Service) SearchUsers(ctx context.Context, adminID, q string, m Meta) ([]AdminUser, error) {
	q = strings.TrimSpace(q)
	if n := utf8.RuneCountInString(q); n < 3 || n > 100 {
		return nil, &Error{Status: 422, Code: "validation-failed", Field: "q", Detail: "q must be 3 to 100 characters"}
	}
	rows, err := s.pool.QueryContext(ctx, `
		SELECT u.id::text, u.display_name, u.email::text, u.phone_e164, array_to_json(u.roles)::text, u.status, u.created_at,
		       coalesce((SELECT json_agg(b.badge ORDER BY b.badge) FROM verification.badges b
		                 WHERE b.user_id = u.id AND b.revoked_at IS NULL), '[]')::text
		FROM identity.users u
		WHERE u.id = platform.as_uuid(lower($1)) OR u.email = $1::citext OR u.phone_e164 = $1
		   OR (length($1) >= 3 AND u.display_name ILIKE '%' || replace(replace($1, '%', ''), '_', '') || '%')
		ORDER BY u.created_at DESC
		LIMIT 50`, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminUser{}
	for rows.Next() {
		var u AdminUser
		var email, phone sql.NullString
		var roles, badges string
		if err := rows.Scan(&u.ID, &u.DisplayName, &email, &phone, &roles, &u.Status, &u.CreatedAt, &badges); err != nil {
			return nil, err
		}
		if email.Valid {
			u.Email = &email.String
		}
		if phone.Valid {
			u.Phone = &phone.String
		}
		_ = json.Unmarshal([]byte(roles), &u.Roles)
		_ = json.Unmarshal([]byte(badges), &u.Badges)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.store.audit(ctx, s.pool, adminID, "user.searched", "", m, map[string]any{"q": q, "results": len(out)})
}

func (m *Module) searchUsers(w http.ResponseWriter, r *http.Request) {
	users, err := m.svc.SearchUsers(r.Context(), auth.MustPrincipal(r.Context()).UserID, r.URL.Query().Get("q"), meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": users})
}
