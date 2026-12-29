package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
	"travelbuddy/api/internal/platform/i18n"

	"travelbuddy/api/internal/platform/db"
)

// User is an account as the identity module sees it.
type User struct {
	ID              string
	Status          string
	DisplayName     string
	Email           string // "" when absent
	EmailVerifiedAt *time.Time
	Phone           string // E.164, "" when absent
	PhoneVerifiedAt *time.Time
	PasswordHash    string // "" when the account has no password
	Roles           []string
	CreatedAt       time.Time
	Locale          string // en | hi | te: notifications and the assistant
}

const userColumns = `id, status, display_name, coalesce(email::text, ''), email_verified_at,
	coalesce(phone_e164, ''), phone_verified_at, coalesce(password_hash, ''),
	array_to_json(roles)::text, created_at, locale`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var ev, pv sql.NullTime
	var roles string
	err := row.Scan(&u.ID, &u.Status, &u.DisplayName, &u.Email, &ev, &u.Phone, &pv, &u.PasswordHash, &roles, &u.CreatedAt, &u.Locale)
	if err != nil {
		return User{}, err
	}
	if ev.Valid {
		u.EmailVerifiedAt = &ev.Time
	}
	if pv.Valid {
		u.PhoneVerifiedAt = &pv.Time
	}
	if err := json.Unmarshal([]byte(roles), &u.Roles); err != nil {
		return User{}, err
	}
	if u.Roles == nil {
		u.Roles = []string{}
	}
	return u, nil
}

// store holds every SQL statement of the identity module. Each function
// takes a db.Querier so it runs inside or outside a transaction.
type store struct{}

var errNotFound = errors.New("not found")

func (store) userByID(ctx context.Context, q db.Querier, id string, forUpdate bool) (User, error) {
	query := `SELECT ` + userColumns + ` FROM identity.users WHERE id = $1::uuid`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	u, err := scanUser(q.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, errNotFound
	}
	return u, err
}

func (store) userByEmail(ctx context.Context, q db.Querier, email string) (User, error) {
	u, err := scanUser(q.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM identity.users WHERE email = $1`, email))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, errNotFound
	}
	return u, err
}

func (store) userByVerifiedPhone(ctx context.Context, q db.Querier, phone string) (User, error) {
	u, err := scanUser(q.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM identity.users
		 WHERE phone_e164 = $1 AND phone_verified_at IS NOT NULL`, phone))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, errNotFound
	}
	return u, err
}

type newUser struct {
	DisplayName   string
	Email         string
	EmailVerified bool
	Phone         string
	PasswordHash  string
	Role          string
}

// errEmailTaken and errPhoneTaken report unique conflicts on insert/update.
var (
	errEmailTaken = errors.New("email already registered")
	errPhoneTaken = errors.New("phone already registered")
)

func (s store) createUser(ctx context.Context, q db.Querier, n newUser) (User, error) {
	row := q.QueryRowContext(ctx, `
		INSERT INTO identity.users (display_name, email, email_verified_at, phone_e164, password_hash, roles, locale)
		VALUES ($1, NULLIF($2, ''), CASE WHEN $3 THEN now() END, NULLIF($4, ''), NULLIF($5, ''), ARRAY[$6]::text[], $7)
		ON CONFLICT DO NOTHING
		RETURNING `+userColumns,
		n.DisplayName, n.Email, n.EmailVerified, n.Phone, n.PasswordHash, n.Role, i18n.From(ctx))
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		// A unique constraint fired. Report which one.
		if _, err := s.userByEmail(ctx, q, n.Email); err == nil {
			return User{}, errEmailTaken
		}
		return User{}, errPhoneTaken
	}
	return u, err
}

func (store) insertConsents(ctx context.Context, q db.Querier, userID, terms, privacy string, m Meta) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO identity.consents (user_id, document, version, ip, user_agent)
		VALUES ($1::uuid, 'terms', $2, NULLIF($4, '')::inet, $5),
		       ($1::uuid, 'privacy', $3, NULLIF($4, '')::inet, $5)`,
		userID, terms, privacy, m.IP, m.UserAgent)
	return err
}

func (store) touchLogin(ctx context.Context, q db.Querier, userID string) error {
	_, err := q.ExecContext(ctx, `UPDATE identity.users SET last_login_at = now() WHERE id = $1::uuid`, userID)
	return err
}

func (store) setPassword(ctx context.Context, q db.Querier, userID, hash string) error {
	_, err := q.ExecContext(ctx, `UPDATE identity.users SET password_hash = $2 WHERE id = $1::uuid`, userID, hash)
	return err
}

func (store) markEmailVerified(ctx context.Context, q db.Querier, userID string) error {
	_, err := q.ExecContext(ctx, `
		UPDATE identity.users SET email_verified_at = coalesce(email_verified_at, now())
		WHERE id = $1::uuid`, userID)
	return err
}

// setVerifiedPhone assigns a phone to the user, failing with errPhoneTaken
// if another account already holds it.
func (store) setVerifiedPhone(ctx context.Context, q db.Querier, userID, phone string) error {
	var holder string
	err := q.QueryRowContext(ctx, `SELECT id::text FROM identity.users WHERE phone_e164 = $1`, phone).Scan(&holder)
	switch {
	case err == nil && holder != userID:
		return errPhoneTaken
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return err
	}
	res, err := q.ExecContext(ctx, `
		UPDATE identity.users SET phone_e164 = $2, phone_verified_at = now()
		WHERE id = $1::uuid
		  AND NOT EXISTS (SELECT 1 FROM identity.users o WHERE o.phone_e164 = $2 AND o.id <> $1::uuid)`,
		userID, phone)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errPhoneTaken
	}
	return nil
}

// linkGoogle attaches a Google identity. If the account's email was never
// verified, someone else may have registered it first (account
// pre-hijacking), so the password is removed and existing sessions revoked:
// the Google sign-in proves ownership, the earlier password does not.
func (s store) linkGoogle(ctx context.Context, q db.Querier, u User, g GoogleIdentity) error {
	if u.EmailVerifiedAt == nil {
		if _, err := q.ExecContext(ctx, `
			UPDATE identity.users SET password_hash = NULL, email_verified_at = now()
			WHERE id = $1::uuid`, u.ID); err != nil {
			return err
		}
		if err := s.revokeUserSessions(ctx, q, u.ID, "google_link_unverified_email"); err != nil {
			return err
		}
	}
	return s.insertGoogleIdentity(ctx, q, u.ID, g)
}

func (store) insertGoogleIdentity(ctx context.Context, q db.Querier, userID string, g GoogleIdentity) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO identity.external_identities (provider, subject, user_id, email)
		VALUES ('google', $1, $2::uuid, NULLIF($3, ''))
		ON CONFLICT (provider, subject) DO NOTHING`, g.Subject, userID, g.Email)
	return err
}

func (store) userIDByGoogle(ctx context.Context, q db.Querier, subject string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx,
		`SELECT user_id::text FROM identity.external_identities WHERE provider = 'google' AND subject = $1`,
		subject).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errNotFound
	}
	return id, err
}

func (store) addRole(ctx context.Context, q db.Querier, userID, role string) error {
	_, err := q.ExecContext(ctx, `
		UPDATE identity.users SET roles = array_append(roles, $2)
		WHERE id = $1::uuid AND NOT ($2 = ANY (roles))`, userID, role)
	return err
}

// --- OTP challenges --------------------------------------------------------

type challenge struct {
	ID          string
	Purpose     string
	Channel     string
	Destination string
	UserID      string // "" when no account matched (decoy challenge)
	CodeHash    []byte
	Attempts    int
	MaxAttempts int
	ExpiresAt   time.Time
	ConsumedAt  *time.Time
}

// sendStats counts recent challenges to a destination, for send limits.
func (store) sendStats(ctx context.Context, q db.Querier, destination string, since time.Time) (count int, last time.Time, err error) {
	var lastN sql.NullTime
	err = q.QueryRowContext(ctx, `
		SELECT count(*), max(created_at) FROM identity.otp_challenges
		WHERE destination = $1 AND created_at > $2`, destination, since).Scan(&count, &lastN)
	return count, lastN.Time, err
}

func (store) insertChallenge(ctx context.Context, q db.Querier, c challenge, ip string) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO identity.otp_challenges
			(id, purpose, channel, destination, user_id, code_hash, max_attempts, expires_at, ip)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8, NULLIF($9, '')::inet)`,
		c.ID, c.Purpose, c.Channel, c.Destination, c.UserID, c.CodeHash, c.MaxAttempts, c.ExpiresAt, ip)
	return err
}

func (store) challengeForUpdate(ctx context.Context, q db.Querier, id string) (challenge, error) {
	var c challenge
	var consumed sql.NullTime
	err := q.QueryRowContext(ctx, `
		SELECT id::text, purpose, channel, destination, coalesce(user_id::text, ''), code_hash,
		       attempts, max_attempts, expires_at, consumed_at
		FROM identity.otp_challenges WHERE id = $1::uuid FOR UPDATE`, id).
		Scan(&c.ID, &c.Purpose, &c.Channel, &c.Destination, &c.UserID, &c.CodeHash,
			&c.Attempts, &c.MaxAttempts, &c.ExpiresAt, &consumed)
	if errors.Is(err, sql.ErrNoRows) {
		return challenge{}, errNotFound
	}
	if consumed.Valid {
		c.ConsumedAt = &consumed.Time
	}
	return c, err
}

func (store) recordAttempt(ctx context.Context, q db.Querier, id string, consumed bool) error {
	_, err := q.ExecContext(ctx, `
		UPDATE identity.otp_challenges
		SET attempts = attempts + 1, consumed_at = CASE WHEN $2 THEN now() ELSE consumed_at END
		WHERE id = $1::uuid`, id, consumed)
	return err
}

// --- Sessions --------------------------------------------------------------

type session struct {
	ID              string
	FamilyID        string
	UserID          string
	FamilyExpiresAt time.Time
	ExpiresAt       time.Time
	RotatedAt       *time.Time
	RevokedAt       *time.Time
}

func (store) insertSession(ctx context.Context, q db.Querier, s session, tokenHash []byte, m Meta) error {
	_, err := q.ExecContext(ctx, `
		INSERT INTO identity.sessions (family_id, user_id, token_hash, family_expires_at, expires_at, user_agent, ip)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, NULLIF($7, '')::inet)`,
		s.FamilyID, s.UserID, tokenHash, s.FamilyExpiresAt, s.ExpiresAt, m.UserAgent, m.IP)
	return err
}

func (store) sessionByTokenForUpdate(ctx context.Context, q db.Querier, tokenHash []byte) (session, error) {
	var s session
	var rotated, revoked sql.NullTime
	err := q.QueryRowContext(ctx, `
		SELECT id::text, family_id::text, user_id::text, family_expires_at, expires_at, rotated_at, revoked_at
		FROM identity.sessions WHERE token_hash = $1 FOR UPDATE`, tokenHash).
		Scan(&s.ID, &s.FamilyID, &s.UserID, &s.FamilyExpiresAt, &s.ExpiresAt, &rotated, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return session{}, errNotFound
	}
	if rotated.Valid {
		s.RotatedAt = &rotated.Time
	}
	if revoked.Valid {
		s.RevokedAt = &revoked.Time
	}
	return s, err
}

func (store) markRotated(ctx context.Context, q db.Querier, id string) error {
	_, err := q.ExecContext(ctx, `UPDATE identity.sessions SET rotated_at = now() WHERE id = $1::uuid`, id)
	return err
}

func (store) revokeFamily(ctx context.Context, q db.Querier, familyID, reason string) error {
	_, err := q.ExecContext(ctx, `
		UPDATE identity.sessions SET revoked_at = now(), revoke_reason = $2
		WHERE family_id = $1::uuid AND revoked_at IS NULL`, familyID, reason)
	return err
}

func (store) revokeUserSessions(ctx context.Context, q db.Querier, userID, reason string) error {
	_, err := q.ExecContext(ctx, `
		UPDATE identity.sessions SET revoked_at = now(), revoke_reason = $2
		WHERE user_id = $1::uuid AND revoked_at IS NULL`, userID, reason)
	return err
}

// --- Devices ---------------------------------------------------------------

// Device is a phone or browser registered for push notifications.
type Device struct {
	ID         string
	Platform   string
	AppVersion string
	LastSeenAt time.Time
}

// upsertDevice registers an FCM token. A token belongs to one install, so if
// it was registered to another account (sign-out, sign-in as someone else)
// it moves to this one.
func (store) upsertDevice(ctx context.Context, q db.Querier, userID, platform, token, version string) (Device, error) {
	var d Device
	err := q.QueryRowContext(ctx, `
		INSERT INTO identity.devices (user_id, platform, fcm_token, app_version)
		VALUES ($1::uuid, $2, $3, $4)
		ON CONFLICT (fcm_token) DO UPDATE
		SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform,
		    app_version = EXCLUDED.app_version, last_seen_at = now()
		RETURNING id::text, platform, app_version, last_seen_at`,
		userID, platform, token, version).Scan(&d.ID, &d.Platform, &d.AppVersion, &d.LastSeenAt)
	return d, err
}

func (store) deleteDevice(ctx context.Context, q db.Querier, userID, deviceID string) (bool, error) {
	res, err := q.ExecContext(ctx,
		`DELETE FROM identity.devices WHERE id = $1::uuid AND user_id = $2::uuid`, deviceID, userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// --- Account deletion ------------------------------------------------------

// anonymize removes personal data from the account while keeping the row,
// so bookings and payments that reference it stay consistent. Consent
// records are kept as the legal record of what was agreed.
func (s store) anonymize(ctx context.Context, q db.Querier, userID string) error {
	if _, err := q.ExecContext(ctx, `
		UPDATE identity.users
		SET status = 'deleted', display_name = 'Deleted user', email = NULL, email_verified_at = NULL,
		    phone_e164 = NULL, phone_verified_at = NULL, password_hash = NULL, deleted_at = now()
		WHERE id = $1::uuid`, userID); err != nil {
		return err
	}
	for _, stmt := range []string{
		`DELETE FROM identity.external_identities WHERE user_id = $1::uuid`,
		`DELETE FROM identity.devices WHERE user_id = $1::uuid`,
		`DELETE FROM identity.otp_challenges WHERE user_id = $1::uuid`,
	} {
		if _, err := q.ExecContext(ctx, stmt, userID); err != nil {
			return err
		}
	}
	return s.revokeUserSessions(ctx, q, userID, "account_deleted")
}

// audit appends to platform.audit_log.
func (store) audit(ctx context.Context, q db.Querier, actorUserID, action, targetID string, m Meta, meta map[string]any) error {
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `
		INSERT INTO platform.audit_log (actor_user_id, actor_role, action, target_type, target_id, request_id, ip, metadata)
		VALUES (NULLIF($1, '')::uuid, CASE WHEN $1 = '' THEN 'system' ELSE 'user' END, $2, 'user', $3,
		        NULLIF($4, ''), NULLIF($5, '')::inet, $6::jsonb)`,
		actorUserID, action, targetID, m.RequestID, m.IP, string(b))
	return err
}
