package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // TOTP (RFC 6238) uses HMAC-SHA1, which authenticator apps expect
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"travelbuddy/api/internal/platform/db"
)

// Two-factor authentication with an authenticator app (TOTP, RFC 6238).
// Admins need it for admin routes; anyone may turn it on. A verified code
// marks the session family, and access tokens issued for that family carry
// amr "mfa" for MFAWindow.

// MFAWindow is how long one verification lasts for a session.
const MFAWindow = 12 * time.Hour

const (
	totpStep   = 30 // seconds
	totpDigits = 6
	totpSkew   = 1 // steps either side, for phone clock drift
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func totpAt(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", code%1_000_000)
}

// totpMatch returns the matching step, or -1.
func totpMatch(secret []byte, code string, now time.Time) int64 {
	step := now.Unix() / totpStep
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		if subtle.ConstantTimeCompare([]byte(totpAt(secret, step+d)), []byte(code)) == 1 {
			return step + d
		}
	}
	return -1
}

// mfaKey derives the key that encrypts TOTP secrets at rest from
// OTP_SECRET (rotating OTP_SECRET means everyone re-enrols).
func (s *Service) mfaKey() []byte {
	k := sha256.Sum256(append([]byte("travelbuddy totp secrets v1:"), s.cfg.OTPSecret...))
	return k[:]
}

func (s *Service) seal(plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.mfaKey())
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

func (s *Service) open(sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.mfaKey())
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("totp secret too short")
	}
	return gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
}

// MFASetup is what the authenticator app needs.
type MFASetup struct {
	Secret     string `json:"secret"`     // base32, for typing in
	OTPAuthURL string `json:"otpauthUrl"` // for a QR code
}

// MFAStatus says whether two-factor is on and verified for this session.
type MFAStatus struct {
	Enabled            bool       `json:"enabled"`
	VerifiedForSession bool       `json:"verifiedForSession"`
	VerifiedUntil      *time.Time `json:"verifiedUntil"`
	RecoveryCodesLeft  int        `json:"recoveryCodesLeft"`
}

var (
	errMFANotEnabled = &Error{Status: 409, Code: "mfa-not-enabled", Detail: "two-factor authentication is not set up"}
	errMFABadCode    = &Error{Status: 422, Code: "invalid-code", Field: "code", Detail: "the code is wrong or has expired"}
	errMFAEnabled    = &Error{Status: 409, Code: "mfa-already-enabled", Detail: "two-factor authentication is already on"}
)

// MFAStatus returns the user's two-factor state for the session family.
func (s *Service) MFAStatus(ctx context.Context, userID, family string) (MFAStatus, error) {
	var st MFAStatus
	var confirmed sql.NullTime
	err := s.pool.QueryRowContext(ctx, `SELECT confirmed_at FROM identity.mfa_totp WHERE user_id = $1::uuid`, userID).Scan(&confirmed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return st, err
	}
	st.Enabled = confirmed.Valid
	if until, ok, err := s.familyMFA(ctx, s.pool, family); err != nil {
		return st, err
	} else if ok {
		st.VerifiedForSession, st.VerifiedUntil = true, &until
	}
	err = s.pool.QueryRowContext(ctx, `SELECT count(*) FROM identity.mfa_recovery_codes WHERE user_id = $1::uuid AND used_at IS NULL`,
		userID).Scan(&st.RecoveryCodesLeft)
	return st, err
}

// familyMFA reports whether the session family passed a second factor
// within MFAWindow, and until when it counts.
func (s *Service) familyMFA(ctx context.Context, q db.Querier, family string) (time.Time, bool, error) {
	if family == "" {
		return time.Time{}, false, nil
	}
	var at time.Time
	err := q.QueryRowContext(ctx, `SELECT verified_at FROM identity.session_mfa WHERE family_id = $1::uuid`, family).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	until := at.Add(MFAWindow)
	return until, s.now().Before(until), nil
}

// StartMFA creates (or replaces an unconfirmed) authenticator secret.
func (s *Service) StartMFA(ctx context.Context, userID string, m Meta) (MFASetup, error) {
	var email, phone sql.NullString
	var confirmed sql.NullTime
	err := s.pool.QueryRowContext(ctx, `
		SELECT u.email::text, u.phone_e164, t.confirmed_at FROM identity.users u
		LEFT JOIN identity.mfa_totp t ON t.user_id = u.id WHERE u.id = $1::uuid`, userID).Scan(&email, &phone, &confirmed)
	if err != nil {
		return MFASetup{}, err
	}
	if confirmed.Valid {
		return MFASetup{}, errMFAEnabled
	}
	secret := make([]byte, 20)
	if _, err := rand.Read(secret); err != nil {
		return MFASetup{}, err
	}
	sealed, err := s.seal(secret)
	if err != nil {
		return MFASetup{}, err
	}
	if _, err := s.pool.ExecContext(ctx, `
		INSERT INTO identity.mfa_totp (user_id, secret_enc) VALUES ($1::uuid, $2)
		ON CONFLICT (user_id) DO UPDATE SET secret_enc = EXCLUDED.secret_enc, created_at = now(), last_step = NULL`,
		userID, sealed); err != nil {
		return MFASetup{}, err
	}
	label := email.String
	if label == "" {
		label = phone.String
	}
	enc := b32.EncodeToString(secret)
	u := url.URL{Scheme: "otpauth", Host: "totp", Path: "/TravelBuddy:" + label}
	q := url.Values{"secret": {enc}, "issuer": {"TravelBuddy"}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	u.RawQuery = q.Encode()
	return MFASetup{Secret: enc, OTPAuthURL: u.String()}, nil
}

// checkCode verifies a TOTP code (or a recovery code) under the row lock,
// refusing a code that was already used.
func (s *Service) checkCode(ctx context.Context, tx *sql.Tx, userID, code string, allowRecovery bool) (bool, error) {
	var sealed []byte
	var last sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT secret_enc, last_step FROM identity.mfa_totp WHERE user_id = $1::uuid FOR UPDATE`, userID).
		Scan(&sealed, &last)
	if err != nil {
		return false, err
	}
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) == totpDigits {
		secret, err := s.open(sealed)
		if err != nil {
			return false, err
		}
		step := totpMatch(secret, code, s.now())
		if step < 0 || (last.Valid && step <= last.Int64) {
			return false, nil
		}
		_, err = tx.ExecContext(ctx, `UPDATE identity.mfa_totp SET last_step = $2 WHERE user_id = $1::uuid`, userID, step)
		return err == nil, err
	}
	if !allowRecovery {
		return false, nil
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE identity.mfa_recovery_codes SET used_at = now()
		WHERE user_id = $1::uuid AND code_hash = $2 AND used_at IS NULL`, userID, recoveryHash(code))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func recoveryHash(code string) []byte {
	h := sha256.Sum256([]byte(strings.ToLower(strings.ReplaceAll(code, "-", ""))))
	return h[:]
}

// ConfirmMFA turns two-factor on with the first code from the app, marks
// this session verified, and returns ten one-time recovery codes.
func (s *Service) ConfirmMFA(ctx context.Context, userID, family, code string, m Meta) ([]string, error) {
	var codes []string
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var confirmed sql.NullTime
		err := tx.QueryRowContext(ctx, `SELECT confirmed_at FROM identity.mfa_totp WHERE user_id = $1::uuid`, userID).Scan(&confirmed)
		if errors.Is(err, sql.ErrNoRows) {
			return errMFANotEnabled
		}
		if err != nil {
			return err
		}
		if confirmed.Valid {
			return errMFAEnabled
		}
		ok, err := s.checkCode(ctx, tx, userID, code, false)
		if err != nil {
			return err
		}
		if !ok {
			return errMFABadCode
		}
		if _, err := tx.ExecContext(ctx, `UPDATE identity.mfa_totp SET confirmed_at = $2 WHERE user_id = $1::uuid`, userID, s.now()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM identity.mfa_recovery_codes WHERE user_id = $1::uuid`, userID); err != nil {
			return err
		}
		for i := 0; i < 10; i++ {
			b := make([]byte, 5)
			if _, err := rand.Read(b); err != nil {
				return err
			}
			c := hex.EncodeToString(b)
			c = c[:5] + "-" + c[5:]
			codes = append(codes, c)
			if _, err := tx.ExecContext(ctx, `INSERT INTO identity.mfa_recovery_codes (user_id, code_hash) VALUES ($1::uuid, $2)`,
				userID, recoveryHash(c)); err != nil {
				return err
			}
		}
		if err := s.markFamily(ctx, tx, userID, family); err != nil {
			return err
		}
		return s.store.audit(ctx, tx, userID, "mfa.enabled", userID, m, nil)
	})
	return codes, err
}

func (s *Service) markFamily(ctx context.Context, tx *sql.Tx, userID, family string) error {
	if family == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO identity.session_mfa (family_id, user_id, verified_at) VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (family_id) DO UPDATE SET verified_at = EXCLUDED.verified_at`, family, userID, s.now())
	return err
}

// VerifyMFA checks a code (or a recovery code) and marks this session
// verified. The next refresh returns an access token with amr "mfa".
func (s *Service) VerifyMFA(ctx context.Context, userID, family, code string, m Meta) (MFAStatus, error) {
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var confirmed sql.NullTime
		err := tx.QueryRowContext(ctx, `SELECT confirmed_at FROM identity.mfa_totp WHERE user_id = $1::uuid`, userID).Scan(&confirmed)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !confirmed.Valid) {
			return errMFANotEnabled
		}
		if err != nil {
			return err
		}
		ok, err := s.checkCode(ctx, tx, userID, code, true)
		if err != nil {
			return err
		}
		if !ok {
			_ = s.store.audit(ctx, s.pool, userID, "mfa.failed", userID, m, nil)
			return errMFABadCode
		}
		if err := s.markFamily(ctx, tx, userID, family); err != nil {
			return err
		}
		return s.store.audit(ctx, tx, userID, "mfa.verified", userID, m, nil)
	})
	if err != nil {
		return MFAStatus{}, err
	}
	return s.MFAStatus(ctx, userID, family)
}

// DisableMFA turns two-factor off after a valid code. Admins then lose
// admin access until they enrol again.
func (s *Service) DisableMFA(ctx context.Context, userID, code string, m Meta) error {
	return db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var confirmed sql.NullTime
		err := tx.QueryRowContext(ctx, `SELECT confirmed_at FROM identity.mfa_totp WHERE user_id = $1::uuid`, userID).Scan(&confirmed)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !confirmed.Valid) {
			return errMFANotEnabled
		}
		if err != nil {
			return err
		}
		ok, err := s.checkCode(ctx, tx, userID, code, true)
		if err != nil {
			return err
		}
		if !ok {
			return errMFABadCode
		}
		for _, q := range []string{
			`DELETE FROM identity.mfa_totp WHERE user_id = $1::uuid`,
			`DELETE FROM identity.mfa_recovery_codes WHERE user_id = $1::uuid`,
			`DELETE FROM identity.session_mfa WHERE user_id = $1::uuid`,
		} {
			if _, err := tx.ExecContext(ctx, q, userID); err != nil {
				return err
			}
		}
		return s.store.audit(ctx, tx, userID, "mfa.disabled", userID, m, nil)
	})
}
