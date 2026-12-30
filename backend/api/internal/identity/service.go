package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"travelbuddy/api/internal/platform/i18n"
	"unicode/utf8"

	"travelbuddy/api/internal/notification"
	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/db"
)

// Limits for one-time codes.
const (
	otpTTL           = 10 * time.Minute
	otpMaxAttempts   = 5
	otpCooldown      = 60 * time.Second
	otpMaxPerHour    = 5
	refreshRaceGrace = 10 * time.Second
)

// OTP purposes.
const (
	PurposeVerifyEmail   = "verify_email"
	PurposeVerifyPhone   = "verify_phone"
	PurposeLoginPhone    = "login_phone"
	PurposeResetPassword = "reset_password"
)

// Meta describes the client making a request, for sessions and audit.
type Meta struct {
	IP        string
	UserAgent string
	RequestID string
}

// Error is a failure the handler turns into a problem response.
type Error struct {
	Status int
	Code   string
	Detail string
	Field  string // set for validation errors
	// RetryAfter is set for rate-limit errors.
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

// HTTPProblem implements httpx.ClientError.
func (e *Error) HTTPProblem() (int, string, string, string) {
	return e.Status, e.Code, e.Detail, e.Field
}

func invalid(field, msg string) *Error {
	return &Error{Status: 422, Code: "validation-failed", Field: field, Detail: field + " " + msg}
}

var (
	errInvalidCredentials = &Error{Status: 401, Code: "invalid-credentials", Detail: "email or password is incorrect"}
	errInvalidCode        = &Error{Status: 400, Code: "invalid-code", Detail: "the code is wrong, expired or already used"}
	errInvalidRefresh     = &Error{Status: 401, Code: "invalid-refresh-token", Detail: "sign in again"}
	errRefreshRace        = &Error{Status: 409, Code: "refresh-in-progress", Detail: "this token was just rotated; use the newest refresh token"}
	errAccountUnavailable = &Error{Status: 403, Code: "account-unavailable", Detail: "this account is suspended or deleted"}
)

// Config configures the Service.
type Config struct {
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	SessionMaxAge   time.Duration
	OTPSecret       []byte
	TermsVersion    string
	PrivacyVersion  string
}

// Service implements sign-up, sign-in, verification and sessions.
type Service struct {
	pool     *sql.DB
	store    store
	cfg      Config
	hasher   *hasher
	signer   *auth.Signer
	google   *GoogleVerifier
	firebase *FirebaseVerifier
	sms      notification.SMS
	email    notification.Email
	log      *slog.Logger
	now      func() time.Time

	// Other modules' clean-up when an account is deleted (see OnAccountDeleted).
	eraseInTx  []func(ctx context.Context, tx *sql.Tx, userID string) error
	eraseLater []func(ctx context.Context, userID string) error
}

// OnAccountDeleted registers clean-up for account deletion. inTx runs in the
// deletion's transaction, so the account and its data go together or not at
// all; after runs once it has committed, for things outside the database
// (stored files), and its failure is logged, not returned. Either may be nil.
func (s *Service) OnAccountDeleted(inTx func(ctx context.Context, tx *sql.Tx, userID string) error, after func(ctx context.Context, userID string) error) {
	if inTx != nil {
		s.eraseInTx = append(s.eraseInTx, inTx)
	}
	if after != nil {
		s.eraseLater = append(s.eraseLater, after)
	}
}

// NewService wires the identity service.
func NewService(pool *sql.DB, cfg Config, signer *auth.Signer, google *GoogleVerifier,
	sms notification.SMS, email notification.Email, log *slog.Logger) *Service {
	return &Service{
		pool: pool, cfg: cfg, hasher: newHasher(8), signer: signer, google: google,
		sms: sms, email: email, log: log, now: time.Now,
	}
}

// AuthResult is returned by every successful sign-in.
type AuthResult struct {
	AccessToken           string
	AccessTokenExpiresAt  time.Time
	RefreshToken          string
	RefreshTokenExpiresAt time.Time
	User                  User
	NewUser               bool
}

// --- Registration and sign-in ----------------------------------------------

// RegisterInput is an email + password sign-up.
type RegisterInput struct {
	DisplayName    string
	Email          string
	Phone          string
	Password       string
	Role           string
	TermsVersion   string
	PrivacyVersion string
}

// Register creates an account and signs it in. Email and phone start
// unverified; the app verifies them with one-time codes.
func (s *Service) Register(ctx context.Context, in RegisterInput, m Meta) (AuthResult, error) {
	name := strings.TrimSpace(in.DisplayName)
	email := normalizeEmail(in.Email)
	phone := ""
	switch {
	case name == "" || utf8.RuneCountInString(name) > 100:
		return AuthResult{}, invalid("displayName", "must be 1 to 100 characters")
	case email == "":
		return AuthResult{}, invalid("email", "is not a valid email address")
	case in.Role != auth.RoleTraveller && in.Role != auth.RoleBuddy:
		return AuthResult{}, invalid("role", "must be traveller or buddy")
	}
	if in.Phone != "" {
		if phone = normalizePhone(in.Phone); phone == "" {
			return AuthResult{}, invalid("phone", "must be in international format, e.g. +919876543210")
		}
	}
	if msg := checkPassword(in.Password, email); msg != "" {
		return AuthResult{}, invalid("password", msg)
	}
	if err := s.checkConsents(in.TermsVersion, in.PrivacyVersion); err != nil {
		return AuthResult{}, err
	}
	hash, err := s.hasher.Hash(ctx, in.Password)
	if err != nil {
		return AuthResult{}, err
	}

	var res AuthResult
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		u, err := s.store.createUser(ctx, tx, newUser{
			DisplayName: name, Email: email, Phone: phone, PasswordHash: hash, Role: in.Role,
		})
		switch {
		case errors.Is(err, errEmailTaken):
			return &Error{Status: 409, Code: "email-taken", Detail: "an account with this email already exists; sign in instead"}
		case errors.Is(err, errPhoneTaken):
			return &Error{Status: 409, Code: "phone-taken", Detail: "an account with this phone number already exists"}
		case err != nil:
			return err
		}
		if err := s.store.insertConsents(ctx, tx, u.ID, in.TermsVersion, in.PrivacyVersion, m); err != nil {
			return err
		}
		if err := s.store.audit(ctx, tx, u.ID, "user.registered", u.ID, m, map[string]any{"method": "password", "role": in.Role}); err != nil {
			return err
		}
		res, err = s.startSession(ctx, tx, u, m)
		res.NewUser = true
		return err
	})
	return res, err
}

func (s *Service) checkConsents(terms, privacy string) error {
	if terms != s.cfg.TermsVersion || privacy != s.cfg.PrivacyVersion {
		return &Error{Status: 422, Code: "consent-required", Field: "consents",
			Detail: fmt.Sprintf("accept the current terms (%s) and privacy policy (%s)", s.cfg.TermsVersion, s.cfg.PrivacyVersion)}
	}
	return nil
}

// Login signs in with email and password.
func (s *Service) Login(ctx context.Context, email, password string, m Meta) (AuthResult, error) {
	email = normalizeEmail(email)
	var u User
	var err error
	if email != "" {
		u, err = s.store.userByEmail(ctx, s.pool, email)
		if err != nil && !errors.Is(err, errNotFound) {
			return AuthResult{}, err
		}
	}
	hash := u.PasswordHash
	if hash == "" {
		hash = dummyHash // same work whether or not the account exists
	}
	ok, rehash, err := s.hasher.Verify(ctx, password, hash)
	if err != nil {
		return AuthResult{}, err
	}
	if !ok || u.ID == "" || u.PasswordHash == "" {
		return AuthResult{}, errInvalidCredentials
	}
	if u.Status != "active" {
		return AuthResult{}, errAccountUnavailable
	}
	if rehash {
		if h, err := s.hasher.Hash(ctx, password); err == nil {
			_ = s.store.setPassword(ctx, s.pool, u.ID, h)
		}
	}
	var res AuthResult
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		var err error
		res, err = s.startSession(ctx, tx, u, m)
		return err
	})
	return res, err
}

// GoogleInput is a Google Sign-In. Role and consents are needed only when
// the Google account is new to TravelBuddy.
type GoogleInput struct {
	IDToken        string
	Role           string
	TermsVersion   string
	PrivacyVersion string
}

// Google signs in, links, or signs up with a Google ID token.
func (s *Service) Google(ctx context.Context, in GoogleInput, m Meta) (AuthResult, error) {
	if !s.google.Enabled() {
		return AuthResult{}, &Error{Status: 501, Code: "google-not-configured", Detail: "Google sign-in is not configured on this server"}
	}
	g, err := s.google.Verify(ctx, in.IDToken)
	if err != nil {
		s.log.InfoContext(ctx, "google token rejected", "error", err)
		return AuthResult{}, &Error{Status: 401, Code: "invalid-google-token", Detail: "Google sign-in failed; try again"}
	}

	var res AuthResult
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		// 1. Known Google account.
		if id, err := s.store.userIDByGoogle(ctx, tx, g.Subject); err == nil {
			u, err := s.store.userByID(ctx, tx, id, false)
			if err != nil {
				return err
			}
			if u.Status != "active" {
				return errAccountUnavailable
			}
			res, err = s.startSession(ctx, tx, u, m)
			return err
		} else if !errors.Is(err, errNotFound) {
			return err
		}

		email := normalizeEmail(g.Email)
		// 2. Existing account with the same email: link, only if Google says
		// the email is verified.
		if email != "" && g.EmailVerified {
			u, err := s.store.userByEmail(ctx, tx, email)
			if err == nil {
				if u.Status != "active" {
					return errAccountUnavailable
				}
				if err := s.store.linkGoogle(ctx, tx, u, g); err != nil {
					return err
				}
				if err := s.store.audit(ctx, tx, u.ID, "user.google_linked", u.ID, m, nil); err != nil {
					return err
				}
				u, err = s.store.userByID(ctx, tx, u.ID, false)
				if err != nil {
					return err
				}
				res, err = s.startSession(ctx, tx, u, m)
				return err
			} else if !errors.Is(err, errNotFound) {
				return err
			}
		}

		// 3. New account.
		if in.Role == "" {
			return &Error{Status: 422, Code: "registration-required", Field: "role",
				Detail: "this Google account is new to TravelBuddy; choose traveller or buddy and accept the terms"}
		}
		if in.Role != auth.RoleTraveller && in.Role != auth.RoleBuddy {
			return invalid("role", "must be traveller or buddy")
		}
		if err := s.checkConsents(in.TermsVersion, in.PrivacyVersion); err != nil {
			return err
		}
		if email == "" || !g.EmailVerified {
			return &Error{Status: 422, Code: "google-email-unverified", Detail: "your Google account has no verified email"}
		}
		name := strings.TrimSpace(g.Name)
		if name == "" {
			name = strings.SplitN(email, "@", 2)[0]
		}
		if utf8.RuneCountInString(name) > 100 {
			name = string([]rune(name)[:100])
		}
		u, err := s.store.createUser(ctx, tx, newUser{DisplayName: name, Email: email, EmailVerified: true, Role: in.Role})
		if err != nil {
			return err
		}
		if err := s.store.insertGoogleIdentity(ctx, tx, u.ID, g); err != nil {
			return err
		}
		if err := s.store.insertConsents(ctx, tx, u.ID, in.TermsVersion, in.PrivacyVersion, m); err != nil {
			return err
		}
		if err := s.store.audit(ctx, tx, u.ID, "user.registered", u.ID, m, map[string]any{"method": "google", "role": in.Role}); err != nil {
			return err
		}
		res, err = s.startSession(ctx, tx, u, m)
		res.NewUser = true
		return err
	})
	return res, err
}

// --- One-time codes ----------------------------------------------------------

// ChallengeInfo is returned when a code is sent.
type ChallengeInfo struct {
	ChallengeID        string
	Channel            string
	SentTo             string // masked destination
	ExpiresAt          time.Time
	ResendAfterSeconds int
}

// SendCode sends a one-time code. verify_email and verify_phone need a
// signed-in caller; login_phone does not. For login_phone the response is the
// same whether or not the number is registered, so the endpoint cannot be
// used to discover who has an account.
func (s *Service) SendCode(ctx context.Context, caller *auth.Principal, purpose, destination string, m Meta) (ChallengeInfo, error) {
	switch purpose {
	case PurposeVerifyEmail:
		if caller == nil {
			return ChallengeInfo{}, &Error{Status: 401, Code: "unauthorized", Detail: "sign in to verify your email"}
		}
		u, err := s.store.userByID(ctx, s.pool, caller.UserID, false)
		if err != nil {
			return ChallengeInfo{}, err
		}
		if u.Email == "" {
			return ChallengeInfo{}, &Error{Status: 409, Code: "no-email", Detail: "this account has no email address"}
		}
		if u.EmailVerifiedAt != nil {
			return ChallengeInfo{}, &Error{Status: 409, Code: "already-verified", Detail: "this email is already verified"}
		}
		return s.issue(ctx, purpose, "email", u.Email, u.ID, m)

	case PurposeVerifyPhone:
		if caller == nil {
			return ChallengeInfo{}, &Error{Status: 401, Code: "unauthorized", Detail: "sign in to verify your phone"}
		}
		phone := normalizePhone(destination)
		if phone == "" {
			return ChallengeInfo{}, invalid("destination", "must be a phone number in international format, e.g. +919876543210")
		}
		if other, err := s.store.userByVerifiedPhone(ctx, s.pool, phone); err == nil && other.ID != caller.UserID {
			return ChallengeInfo{}, &Error{Status: 409, Code: "phone-taken", Detail: "this number is already used by another account"}
		} else if err != nil && !errors.Is(err, errNotFound) {
			return ChallengeInfo{}, err
		}
		return s.issue(ctx, purpose, "sms", phone, caller.UserID, m)

	case PurposeLoginPhone:
		phone := normalizePhone(destination)
		if phone == "" {
			return ChallengeInfo{}, invalid("destination", "must be a phone number in international format, e.g. +919876543210")
		}
		userID := ""
		if u, err := s.store.userByVerifiedPhone(ctx, s.pool, phone); err == nil && u.Status == "active" {
			userID = u.ID
		} else if err != nil && !errors.Is(err, errNotFound) {
			return ChallengeInfo{}, err
		}
		return s.issue(ctx, purpose, "sms", phone, userID, m)

	default:
		return ChallengeInfo{}, invalid("purpose", "must be verify_email, verify_phone or login_phone")
	}
}

// issue creates a challenge and sends the code. With userID == "" it creates
// a decoy: the row is stored (so send limits behave identically) but nothing
// is sent.
func (s *Service) issue(ctx context.Context, purpose, channel, destination, userID string, m Meta) (ChallengeInfo, error) {
	now := s.now()
	// Limits are keyed case-insensitively for email, so changing letter
	// case cannot get around them.
	key := destination
	if channel == "email" {
		key = strings.ToLower(destination)
	}
	count, last, err := s.store.sendStats(ctx, s.pool, key, now.Add(-time.Hour))
	if err != nil {
		return ChallengeInfo{}, err
	}
	if wait := otpCooldown - now.Sub(last); count > 0 && wait > 0 {
		return ChallengeInfo{}, &Error{Status: 429, Code: "rate-limited", Detail: "wait before requesting another code", RetryAfter: wait}
	}
	if count >= otpMaxPerHour {
		return ChallengeInfo{}, &Error{Status: 429, Code: "rate-limited", Detail: "too many codes requested; try again later", RetryAfter: time.Hour}
	}

	code, err := newOTP()
	if err != nil {
		return ChallengeInfo{}, err
	}
	id, err := newUUID()
	if err != nil {
		return ChallengeInfo{}, err
	}
	c := challenge{
		ID: id, Purpose: purpose, Channel: channel, Destination: key, UserID: userID,
		CodeHash: otpHash(s.cfg.OTPSecret, id, code), MaxAttempts: otpMaxAttempts, ExpiresAt: now.Add(otpTTL),
	}
	if err := s.store.insertChallenge(ctx, s.pool, c, m.IP); err != nil {
		return ChallengeInfo{}, err
	}
	if userID != "" {
		if err := s.deliver(ctx, channel, destination, purpose, code); err != nil {
			if errors.Is(err, ErrSMSCodesInApp) {
				return ChallengeInfo{}, errUpdateAppForPhone
			}
			s.log.ErrorContext(ctx, "code delivery failed", "channel", channel, "error", err)
			return ChallengeInfo{}, &Error{Status: 502, Code: "delivery-failed", Detail: "we could not send the code; try again shortly"}
		}
	}
	masked := maskPhone(destination)
	if channel == "email" {
		masked = maskEmail(destination)
	}
	return ChallengeInfo{
		ChallengeID: id, Channel: channel, SentTo: masked, ExpiresAt: c.ExpiresAt,
		ResendAfterSeconds: int(otpCooldown.Seconds()),
	}, nil
}

// ErrSMSCodesInApp is returned by the SMS sender when phones are verified
// in the app (Firebase) and the API sends no SMS codes itself.
var ErrSMSCodesInApp = errors.New("phone codes are sent by the app (Firebase)")

var errUpdateAppForPhone = &Error{Status: 409, Code: "update-app",
	Detail: "Phone codes now come from the app itself. Update TravelBuddy to the latest version and try again."}

func (s *Service) deliver(ctx context.Context, channel, destination, purpose, code string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	what := map[string]string{
		PurposeVerifyEmail:   "verify your email",
		PurposeVerifyPhone:   "verify your phone number",
		PurposeLoginPhone:    "sign in",
		PurposeResetPassword: "reset your password",
	}[purpose]
	text := fmt.Sprintf("%s is your TravelBuddy code to %s. It expires in %d minutes. Never share it with anyone.",
		code, what, int(otpTTL.Minutes()))
	if channel == "email" {
		return s.email.SendEmail(ctx, destination, "Your TravelBuddy code: "+code, text+"\n\nIf you did not request this, you can ignore this email.")
	}
	return s.sms.SendSMS(ctx, destination, text)
}

// consume checks a code inside tx. Every attempt counts, right or wrong.
func (s *Service) consume(ctx context.Context, tx *sql.Tx, challengeID, code, wantPurpose string) (challenge, error) {
	if _, err := newUUIDFrom(challengeID); err != nil || len(code) != 6 {
		return challenge{}, errInvalidCode
	}
	c, err := s.store.challengeForUpdate(ctx, tx, challengeID)
	if errors.Is(err, errNotFound) {
		return challenge{}, errInvalidCode
	}
	if err != nil {
		return challenge{}, err
	}
	if c.Purpose != wantPurpose || c.ConsumedAt != nil || s.now().After(c.ExpiresAt) || c.Attempts >= c.MaxAttempts {
		return challenge{}, errInvalidCode
	}
	match := subtle.ConstantTimeCompare(otpHash(s.cfg.OTPSecret, c.ID, code), c.CodeHash) == 1 && c.UserID != ""
	if err := s.store.recordAttempt(ctx, tx, c.ID, match); err != nil {
		return challenge{}, err
	}
	if !match {
		return challenge{}, errCommitThenFail
	}
	return c, nil
}

// errCommitThenFail marks a wrong code: the attempt counter must be
// committed even though the request fails.
var errCommitThenFail = errors.New("wrong code")

// withCode runs fn after a successful code check. A wrong code still
// commits the attempt increment, then returns errInvalidCode.
func (s *Service) withCode(ctx context.Context, challengeID, code, purpose string, fn func(tx *sql.Tx, c challenge) error) error {
	wrong := false
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		c, err := s.consume(ctx, tx, challengeID, code, purpose)
		if errors.Is(err, errCommitThenFail) {
			wrong = true
			return nil
		}
		if err != nil {
			return err
		}
		return fn(tx, c)
	})
	if err == nil && wrong {
		return errInvalidCode
	}
	return err
}

// VerifyResult is returned by VerifyCode: a user for verify_*, a session for
// login_phone.
type VerifyResult struct {
	User *User
	Auth *AuthResult
}

// VerifyCode checks a code for verify_email, verify_phone or login_phone.
func (s *Service) VerifyCode(ctx context.Context, caller *auth.Principal, challengeID, code string, m Meta) (VerifyResult, error) {
	var out VerifyResult
	// The purpose decides the rules; read it first without locking.
	purpose, err := s.challengePurpose(ctx, challengeID)
	if err != nil {
		return out, err
	}
	switch purpose {
	case PurposeVerifyEmail, PurposeVerifyPhone:
		if caller == nil {
			return out, &Error{Status: 401, Code: "unauthorized", Detail: "sign in to verify"}
		}
		err = s.withCode(ctx, challengeID, code, purpose, func(tx *sql.Tx, c challenge) error {
			if c.UserID != caller.UserID {
				return errInvalidCode
			}
			var err error
			if purpose == PurposeVerifyEmail {
				err = s.store.markEmailVerified(ctx, tx, c.UserID)
			} else {
				err = s.store.setVerifiedPhone(ctx, tx, c.UserID, c.Destination)
				if errors.Is(err, errPhoneTaken) {
					return &Error{Status: 409, Code: "phone-taken", Detail: "this number is already used by another account"}
				}
			}
			if err != nil {
				return err
			}
			if err := s.store.audit(ctx, tx, c.UserID, "user."+purpose, c.UserID, m, nil); err != nil {
				return err
			}
			u, err := s.store.userByID(ctx, tx, c.UserID, false)
			out.User = &u
			return err
		})
	case PurposeLoginPhone:
		err = s.withCode(ctx, challengeID, code, purpose, func(tx *sql.Tx, c challenge) error {
			u, err := s.store.userByID(ctx, tx, c.UserID, false)
			if err != nil {
				return err
			}
			if u.Status != "active" {
				return errAccountUnavailable
			}
			res, err := s.startSession(ctx, tx, u, m)
			out.Auth = &res
			return err
		})
	default:
		return out, errInvalidCode
	}
	return out, err
}

// UseFirebase turns on phone verification with Firebase Authentication:
// Google sends the SMS and the app sends back the ID token it got.
func (s *Service) UseFirebase(f *FirebaseVerifier) { s.firebase = f }

// FirebaseEnabled reports whether phone codes go through Firebase.
func (s *Service) FirebaseEnabled() bool { return s.firebase.Enabled() }

// FirebasePhone verifies a phone (purpose verify_phone, signed in) or signs
// in with one (purpose login_phone) using a Firebase phone ID token.
func (s *Service) FirebasePhone(ctx context.Context, caller *auth.Principal, purpose, idToken string, m Meta) (VerifyResult, error) {
	var out VerifyResult
	if !s.firebase.Enabled() {
		return out, &Error{Status: 501, Code: "firebase-not-configured", Detail: "phone sign-in through Firebase is not configured on this server"}
	}
	phone, err := s.firebase.VerifyPhone(ctx, idToken)
	if err != nil {
		s.log.InfoContext(ctx, "firebase token rejected", "error", err)
		return out, &Error{Status: 401, Code: "invalid-firebase-token", Detail: "phone verification failed; request a new code"}
	}
	switch purpose {
	case PurposeVerifyPhone:
		if caller == nil {
			return out, &Error{Status: 401, Code: "unauthorized", Detail: "sign in to verify"}
		}
		err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
			if err := s.store.setVerifiedPhone(ctx, tx, caller.UserID, phone); err != nil {
				if errors.Is(err, errPhoneTaken) {
					return &Error{Status: 409, Code: "phone-taken", Detail: "this number is already used by another account"}
				}
				return err
			}
			if err := s.store.audit(ctx, tx, caller.UserID, "user."+purpose, caller.UserID, m, map[string]any{"via": "firebase"}); err != nil {
				return err
			}
			u, err := s.store.userByID(ctx, tx, caller.UserID, false)
			out.User = &u
			return err
		})
	case PurposeLoginPhone:
		err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
			u, err := s.store.userByVerifiedPhone(ctx, tx, phone)
			if errors.Is(err, errNotFound) {
				return &Error{Status: 404, Code: "no-account", Detail: "no account uses this number yet; sign up first"}
			}
			if err != nil {
				return err
			}
			if u.Status != "active" {
				return errAccountUnavailable
			}
			res, err := s.startSession(ctx, tx, u, m)
			out.Auth = &res
			return err
		})
	default:
		return out, invalid("purpose", "must be verify_phone or login_phone")
	}
	return out, err
}

func (s *Service) challengePurpose(ctx context.Context, id string) (string, error) {
	if _, err := newUUIDFrom(id); err != nil {
		return "", errInvalidCode
	}
	var purpose string
	err := s.pool.QueryRowContext(ctx, `SELECT purpose FROM identity.otp_challenges WHERE id = $1::uuid`, id).Scan(&purpose)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errInvalidCode
	}
	return purpose, err
}

// --- Password reset ----------------------------------------------------------

// ForgotPassword sends a reset code to an email or phone. The response never
// reveals whether an account exists.
func (s *Service) ForgotPassword(ctx context.Context, identifier string, m Meta) (ChallengeInfo, error) {
	if email := normalizeEmail(identifier); email != "" {
		userID := ""
		if u, err := s.store.userByEmail(ctx, s.pool, email); err == nil && u.Status == "active" {
			// Send to the address on the account, not the caller's spelling.
			userID, email = u.ID, u.Email
		} else if err != nil && !errors.Is(err, errNotFound) {
			return ChallengeInfo{}, err
		}
		return s.issue(ctx, PurposeResetPassword, "email", email, userID, m)
	}
	if phone := normalizePhone(identifier); phone != "" {
		userID := ""
		if u, err := s.store.userByVerifiedPhone(ctx, s.pool, phone); err == nil && u.Status == "active" {
			userID = u.ID
		} else if err != nil && !errors.Is(err, errNotFound) {
			return ChallengeInfo{}, err
		}
		return s.issue(ctx, PurposeResetPassword, "sms", phone, userID, m)
	}
	return ChallengeInfo{}, invalid("identifier", "must be an email address or a phone number in international format")
}

// ResetPassword sets a new password with a reset code and signs out
// everywhere.
func (s *Service) ResetPassword(ctx context.Context, challengeID, code, newPassword string, m Meta) error {
	// Validate the password before spending a code attempt on it.
	if msg := checkPassword(newPassword, ""); msg != "" {
		return invalid("newPassword", msg)
	}
	hash, err := s.hasher.Hash(ctx, newPassword)
	if err != nil {
		return err
	}
	return s.withCode(ctx, challengeID, code, PurposeResetPassword, func(tx *sql.Tx, c challenge) error {
		u, err := s.store.userByID(ctx, tx, c.UserID, true)
		if err != nil {
			return err
		}
		if c.Channel == "email" && strings.EqualFold(newPassword, u.Email) {
			return invalid("newPassword", "must not be your email address")
		}
		if err := s.store.setPassword(ctx, tx, u.ID, hash); err != nil {
			return err
		}
		// The code proved control of this destination.
		if c.Channel == "email" {
			if err := s.store.markEmailVerified(ctx, tx, u.ID); err != nil {
				return err
			}
		}
		if err := s.store.revokeUserSessions(ctx, tx, u.ID, "password_reset"); err != nil {
			return err
		}
		return s.store.audit(ctx, tx, u.ID, "user.password_reset", u.ID, m, map[string]any{"channel": c.Channel})
	})
}

// --- Sessions -----------------------------------------------------------------

func (s *Service) startSession(ctx context.Context, tx *sql.Tx, u User, m Meta) (AuthResult, error) {
	family, err := newUUID()
	if err != nil {
		return AuthResult{}, err
	}
	now := s.now()
	if err := s.store.touchLogin(ctx, tx, u.ID); err != nil {
		return AuthResult{}, err
	}
	return s.issueTokens(ctx, tx, u, family, now.Add(s.cfg.SessionMaxAge), m)
}

func (s *Service) issueTokens(ctx context.Context, tx *sql.Tx, u User, family string, familyExpires time.Time, m Meta) (AuthResult, error) {
	refresh, digest, err := newRefreshToken()
	if err != nil {
		return AuthResult{}, err
	}
	expires := s.now().Add(s.cfg.RefreshTokenTTL)
	if expires.After(familyExpires) {
		expires = familyExpires
	}
	if err := s.store.insertSession(ctx, tx, session{
		FamilyID: family, UserID: u.ID, FamilyExpiresAt: familyExpires, ExpiresAt: expires,
	}, digest, m); err != nil {
		return AuthResult{}, err
	}
	var amr []string
	if _, ok, err := s.familyMFA(ctx, tx, family); err != nil {
		return AuthResult{}, err
	} else if ok {
		amr = []string{"pwd", "mfa"}
	}
	access, accessExp, err := s.signer.Sign(u.ID, family, u.Roles, amr...)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{
		AccessToken: access, AccessTokenExpiresAt: accessExp,
		RefreshToken: refresh, RefreshTokenExpiresAt: expires, User: u,
	}, nil
}

// Refresh rotates a refresh token. Reusing a token that was already rotated
// (outside a short race window) is treated as theft: the whole family is
// revoked and every device in it must sign in again.
func (s *Service) Refresh(ctx context.Context, token string, m Meta) (AuthResult, error) {
	if len(token) != 43 {
		return AuthResult{}, errInvalidRefresh
	}
	var res AuthResult
	var reuse bool
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		sess, err := s.store.sessionByTokenForUpdate(ctx, tx, hashRefreshToken(token))
		if errors.Is(err, errNotFound) {
			return errInvalidRefresh
		}
		if err != nil {
			return err
		}
		now := s.now()
		switch {
		case sess.RevokedAt != nil:
			return errInvalidRefresh
		case sess.RotatedAt != nil && now.Sub(*sess.RotatedAt) < refreshRaceGrace:
			return errRefreshRace
		case sess.RotatedAt != nil:
			reuse = true
			if err := s.store.revokeFamily(ctx, tx, sess.FamilyID, "refresh_token_reuse"); err != nil {
				return err
			}
			return s.store.audit(ctx, tx, sess.UserID, "session.reuse_detected", sess.UserID, m, map[string]any{"family": sess.FamilyID})
		case now.After(sess.ExpiresAt) || now.After(sess.FamilyExpiresAt):
			return errInvalidRefresh
		}
		u, err := s.store.userByID(ctx, tx, sess.UserID, false)
		if err != nil {
			return err
		}
		if u.Status != "active" {
			return errInvalidRefresh
		}
		if err := s.store.markRotated(ctx, tx, sess.ID); err != nil {
			return err
		}
		res, err = s.issueTokens(ctx, tx, u, sess.FamilyID, sess.FamilyExpiresAt, m)
		return err
	})
	if err == nil && reuse {
		s.log.WarnContext(ctx, "refresh token reuse detected; session family revoked")
		return AuthResult{}, errInvalidRefresh
	}
	return res, err
}

// Logout ends the session the refresh token belongs to. It always succeeds,
// so a client can call it without knowing whether the token is still valid.
func (s *Service) Logout(ctx context.Context, token string) error {
	if len(token) != 43 {
		return nil
	}
	return db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		sess, err := s.store.sessionByTokenForUpdate(ctx, tx, hashRefreshToken(token))
		if errors.Is(err, errNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return s.store.revokeFamily(ctx, tx, sess.FamilyID, "logout")
	})
}

// LogoutAll ends every session of the user. Access tokens already issued
// stay valid until they expire (at most the access-token TTL).
func (s *Service) LogoutAll(ctx context.Context, userID string, m Meta) error {
	return db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		if err := s.store.revokeUserSessions(ctx, tx, userID, "logout_all"); err != nil {
			return err
		}
		return s.store.audit(ctx, tx, userID, "session.logout_all", userID, m, nil)
	})
}

// --- Account -----------------------------------------------------------------

// Me returns the caller's account.
func (s *Service) Me(ctx context.Context, userID string) (User, error) {
	u, err := s.store.userByID(ctx, s.pool, userID, false)
	if errors.Is(err, errNotFound) || (err == nil && u.Status != "active") {
		return User{}, errAccountUnavailable
	}
	return u, err
}

// UpdateMe changes the name shown to other users and the account language
// (notifications and the assistant).
func (s *Service) UpdateMe(ctx context.Context, userID string, name, locale *string) (User, error) {
	if name == nil && locale == nil {
		return User{}, invalid("displayName", "send displayName, locale or both")
	}
	if name != nil {
		*name = strings.Join(strings.Fields(*name), " ")
		if *name == "" || utf8.RuneCountInString(*name) > 100 {
			return User{}, invalid("displayName", "must be 1 to 100 characters")
		}
	}
	if locale != nil && !i18n.Valid(*locale) {
		return User{}, invalid("locale", "must be en, hi or te")
	}
	if _, err := s.Me(ctx, userID); err != nil {
		return User{}, err
	}
	if _, err := s.pool.ExecContext(ctx, `
		UPDATE identity.users SET display_name = coalesce($2, display_name), locale = coalesce($3, locale)
		WHERE id = $1::uuid`, userID, name, locale); err != nil {
		return User{}, err
	}
	return s.Me(ctx, userID)
}

// AddRole lets a traveller also become a buddy, or the reverse. The client
// refreshes its tokens afterwards to receive the new role.
func (s *Service) AddRole(ctx context.Context, userID, role string, m Meta) (User, error) {
	if role != auth.RoleTraveller && role != auth.RoleBuddy {
		return User{}, invalid("role", "must be traveller or buddy")
	}
	var u User
	err := db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		if err := s.store.addRole(ctx, tx, userID, role); err != nil {
			return err
		}
		if err := s.store.audit(ctx, tx, userID, "user.role_added", userID, m, map[string]any{"role": role}); err != nil {
			return err
		}
		var err error
		u, err = s.store.userByID(ctx, tx, userID, false)
		return err
	})
	return u, err
}

// RegisterDevice records an FCM token for push notifications.
func (s *Service) RegisterDevice(ctx context.Context, userID, platform, fcmToken, appVersion string) (Device, error) {
	if platform != "android" && platform != "ios" && platform != "web" {
		return Device{}, invalid("platform", "must be android, ios or web")
	}
	fcmToken = strings.TrimSpace(fcmToken)
	if len(fcmToken) < 20 || len(fcmToken) > 4096 {
		return Device{}, invalid("fcmToken", "is not a valid FCM registration token")
	}
	if len(appVersion) > 32 {
		return Device{}, invalid("appVersion", "must be at most 32 characters")
	}
	return s.store.upsertDevice(ctx, s.pool, userID, platform, fcmToken, appVersion)
}

// DeleteDevice removes a registration (for example on sign-out).
func (s *Service) DeleteDevice(ctx context.Context, userID, deviceID string) error {
	if _, err := newUUIDFrom(deviceID); err != nil {
		return &Error{Status: 404, Code: "not-found", Detail: "no such device"}
	}
	ok, err := s.store.deleteDevice(ctx, s.pool, userID, deviceID)
	if err != nil {
		return err
	}
	if !ok {
		return &Error{Status: 404, Code: "not-found", Detail: "no such device"}
	}
	return nil
}

// DeleteAccount anonymises the account. Accounts with a password must
// confirm it.
func (s *Service) DeleteAccount(ctx context.Context, userID, password string, m Meta) error {
	u, err := s.Me(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash != "" {
		ok, _, err := s.hasher.Verify(ctx, password, u.PasswordHash)
		if err != nil {
			return err
		}
		if !ok {
			return &Error{Status: 403, Code: "password-required", Detail: "confirm your password to delete the account"}
		}
	}
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		if err := s.store.anonymize(ctx, tx, userID); err != nil {
			return err
		}
		for _, erase := range s.eraseInTx {
			if err := erase(ctx, tx, userID); err != nil {
				return err
			}
		}
		return s.store.audit(ctx, tx, userID, "user.deleted", userID, m, nil)
	})
	if err != nil {
		return err
	}
	for _, erase := range s.eraseLater {
		if err := erase(context.WithoutCancel(ctx), userID); err != nil {
			s.log.Error("account deleted, but clean-up failed", "user_id", userID, "error", err)
		}
	}
	return nil
}

// AdminDeleteAccount deletes an account for support (a user's written
// request, or a fake account), with the same erasure as the user deleting
// it themselves. It refuses accounts with trips still open, which must be
// cancelled or finished first, and other admins.
func (s *Service) AdminDeleteAccount(ctx context.Context, adminID, userID, reason string, m Meta) error {
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 10 || n > 1000 {
		return errReasonRequired
	}
	if adminID == userID {
		return &Error{Status: 409, Code: "cannot-delete-self", Detail: "you cannot delete your own account here"}
	}
	var admin bool
	var status string
	var open int
	err := s.pool.QueryRowContext(ctx, `
		SELECT u.status, 'admin' = ANY(u.roles),
		       (SELECT count(*) FROM booking.bookings b
		        WHERE (b.traveller_id = u.id OR b.buddy_id = u.id)
		          AND b.status IN ('requested', 'accepted', 'confirmed', 'in_progress', 'disputed'))
		FROM identity.users u WHERE u.id = $1::uuid`, userID).Scan(&status, &admin, &open)
	if errors.Is(err, sql.ErrNoRows) || status == "deleted" {
		return errUserNotFound
	}
	if err != nil {
		return err
	}
	if admin {
		return &Error{Status: 409, Code: "cannot-delete-admin", Detail: "remove the admin role first (admin revoke-admin on the server)"}
	}
	if open > 0 {
		return &Error{Status: 409, Code: "open-trips", Detail: fmt.Sprintf("this person has %d trip(s) still open; cancel or finish them first", open)}
	}
	err = db.InTx(ctx, s.pool, func(tx *sql.Tx) error {
		if err := s.store.anonymize(ctx, tx, userID); err != nil {
			return err
		}
		for _, erase := range s.eraseInTx {
			if err := erase(ctx, tx, userID); err != nil {
				return err
			}
		}
		return s.store.audit(ctx, tx, adminID, "user.deleted_by_admin", userID, m, map[string]any{"reason": reason})
	})
	if err != nil {
		return err
	}
	for _, erase := range s.eraseLater {
		if err := erase(context.WithoutCancel(ctx), userID); err != nil {
			s.log.Error("account deleted, but clean-up failed", "user_id", userID, "error", err)
		}
	}
	return nil
}

// --- helpers -------------------------------------------------------------------

// newUUID returns a random (version 4) UUID string. Database rows get
// UUIDv7 defaults; this is for IDs the service needs before inserting.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], nil
}

// newUUIDFrom validates the textual form of a UUID.
func newUUIDFrom(s string) (string, error) {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return "", errors.New("not a uuid")
	}
	if _, err := hex.DecodeString(strings.ReplaceAll(s, "-", "")); err != nil {
		return "", errors.New("not a uuid")
	}
	return strings.ToLower(s), nil
}
