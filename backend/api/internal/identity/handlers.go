package identity

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/logging"
)

// Module registers the identity endpoints.
type Module struct {
	svc      *Service
	verifier *auth.Verifier
	// authLimiter is a stricter per-IP limit for endpoints that check
	// passwords or send codes.
	authLimiter httpx.Limiter
}

// NewModule returns the identity HTTP module.
func NewModule(svc *Service, verifier *auth.Verifier, authLimiter httpx.Limiter) *Module {
	return &Module{svc: svc, verifier: verifier, authLimiter: authLimiter}
}

// Register implements server.Module.
func (m *Module) Register(rt *httpx.Router) {
	strict := httpx.RateLimit(m.authLimiter, nil)
	required := auth.RequireAuth(m.verifier)
	optional := auth.OptionalAuth(m.verifier)

	rt.Handle(http.MethodPost, "/v1/auth/register", strict(http.HandlerFunc(m.register)))
	rt.Handle(http.MethodPost, "/v1/auth/login", strict(http.HandlerFunc(m.login)))
	rt.Handle(http.MethodPost, "/v1/auth/google", strict(http.HandlerFunc(m.googleSignIn)))
	rt.Handle(http.MethodPost, "/v1/auth/otp/send", strict(optional(http.HandlerFunc(m.sendCode))))
	rt.Handle(http.MethodPost, "/v1/auth/otp/verify", strict(optional(http.HandlerFunc(m.verifyCode))))
	rt.Handle(http.MethodPost, "/v1/auth/phone/firebase", strict(optional(http.HandlerFunc(m.firebasePhone))))
	rt.Handle(http.MethodPost, "/v1/auth/password/forgot", strict(http.HandlerFunc(m.forgotPassword)))
	rt.Handle(http.MethodPost, "/v1/auth/password/reset", strict(http.HandlerFunc(m.resetPassword)))
	rt.Handle(http.MethodPost, "/v1/auth/refresh", http.HandlerFunc(m.refresh))
	rt.Handle(http.MethodPost, "/v1/auth/logout", http.HandlerFunc(m.logout))
	rt.Handle(http.MethodPost, "/v1/auth/logout-all", required(http.HandlerFunc(m.logoutAll)))

	rt.Handle(http.MethodGet, "/v1/me", required(http.HandlerFunc(m.me)))
	rt.Handle(http.MethodPatch, "/v1/me", required(http.HandlerFunc(m.updateMe)))
	rt.Handle(http.MethodDelete, "/v1/me", strict(required(http.HandlerFunc(m.deleteAccount))))
	rt.Handle(http.MethodPost, "/v1/me/roles", required(http.HandlerFunc(m.addRole)))
	rt.Handle(http.MethodPost, "/v1/me/devices", required(http.HandlerFunc(m.registerDevice)))
	rt.Handle(http.MethodDelete, "/v1/me/devices/{deviceId}", required(http.HandlerFunc(m.deleteDevice)))

	rt.Handle(http.MethodGet, "/v1/me/mfa", required(http.HandlerFunc(m.mfaStatus)))
	rt.Handle(http.MethodPost, "/v1/me/mfa/totp", strict(required(http.HandlerFunc(m.mfaStart))))
	rt.Handle(http.MethodPost, "/v1/me/mfa/totp/confirm", strict(required(http.HandlerFunc(m.mfaConfirm))))
	rt.Handle(http.MethodPost, "/v1/me/mfa/totp/disable", strict(required(http.HandlerFunc(m.mfaDisable))))
	rt.Handle(http.MethodPost, "/v1/auth/mfa/verify", strict(required(http.HandlerFunc(m.mfaVerify))))

	admin := func(h http.HandlerFunc) http.Handler { return required(auth.RequireRole(auth.RoleAdmin)(h)) }
	rt.Handle(http.MethodGet, "/v1/admin/users", admin(m.searchUsers))
	rt.Handle(http.MethodPost, "/v1/admin/users/{userId}/suspend", admin(m.suspend))
	rt.Handle(http.MethodPost, "/v1/admin/users/{userId}/reinstate", admin(m.reinstate))
}

type codeBody struct {
	Code string `json:"code"`
}

func (m *Module) mfaStatus(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r.Context())
	st, err := m.svc.MFAStatus(r.Context(), p.UserID, p.SessionID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (m *Module) mfaStart(w http.ResponseWriter, r *http.Request) {
	setup, err := m.svc.StartMFA(r.Context(), auth.MustPrincipal(r.Context()).UserID, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusOK, setup)
}

func (m *Module) mfaConfirm(w http.ResponseWriter, r *http.Request) {
	var b codeBody
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	p := auth.MustPrincipal(r.Context())
	codes, err := m.svc.ConfirmMFA(r.Context(), p.UserID, p.SessionID, b.Code, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes,
		"next": "Store the recovery codes safely, then refresh the access token to use admin routes."})
}

func (m *Module) mfaVerify(w http.ResponseWriter, r *http.Request) {
	var b codeBody
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	p := auth.MustPrincipal(r.Context())
	st, err := m.svc.VerifyMFA(r.Context(), p.UserID, p.SessionID, b.Code, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (m *Module) mfaDisable(w http.ResponseWriter, r *http.Request) {
	var b codeBody
	if p := httpx.DecodeJSON(r, &b); p != nil {
		httpx.WriteProblem(w, r, *p)
		return
	}
	if err := m.svc.DisableMFA(r.Context(), auth.MustPrincipal(r.Context()).UserID, b.Code, meta(r)); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- request and response bodies (match openapi/travelbuddy.yaml) -------------

type consentsBody struct {
	TermsVersion   string `json:"termsVersion"`
	PrivacyVersion string `json:"privacyVersion"`
}

type registerBody struct {
	DisplayName string       `json:"displayName"`
	Email       string       `json:"email"`
	Phone       string       `json:"phone"`
	Password    string       `json:"password"`
	Role        string       `json:"role"`
	Consents    consentsBody `json:"consents"`
}

type loginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type googleBody struct {
	IDToken  string        `json:"idToken"`
	Role     string        `json:"role"`
	Consents *consentsBody `json:"consents"`
}

type sendCodeBody struct {
	Purpose     string `json:"purpose"`
	Destination string `json:"destination"`
}

type firebasePhoneBody struct {
	Purpose string `json:"purpose"`
	IDToken string `json:"idToken"`
}

type verifyCodeBody struct {
	ChallengeID string `json:"challengeId"`
	Code        string `json:"code"`
}

type forgotBody struct {
	Identifier string `json:"identifier"`
}

type resetBody struct {
	ChallengeID string `json:"challengeId"`
	Code        string `json:"code"`
	NewPassword string `json:"newPassword"`
}

type refreshBody struct {
	RefreshToken string `json:"refreshToken"`
}

type roleBody struct {
	Role string `json:"role"`
}

type deviceBody struct {
	Platform   string `json:"platform"`
	FCMToken   string `json:"fcmToken"`
	AppVersion string `json:"appVersion"`
}

type deleteAccountBody struct {
	Password string `json:"password"`
}

type userJSON struct {
	ID            string    `json:"id"`
	DisplayName   string    `json:"displayName"`
	Email         *string   `json:"email"`
	EmailVerified bool      `json:"emailVerified"`
	Phone         *string   `json:"phone"`
	PhoneVerified bool      `json:"phoneVerified"`
	HasPassword   bool      `json:"hasPassword"`
	Roles         []string  `json:"roles"`
	CreatedAt     time.Time `json:"createdAt"`
	Locale        string    `json:"locale"`
}

func toUserJSON(u User) userJSON {
	j := userJSON{
		ID: u.ID, DisplayName: u.DisplayName, Roles: u.Roles, CreatedAt: u.CreatedAt.UTC(),
		EmailVerified: u.EmailVerifiedAt != nil, PhoneVerified: u.PhoneVerifiedAt != nil,
		HasPassword: u.PasswordHash != "", Locale: u.Locale,
	}
	if u.Email != "" {
		j.Email = &u.Email
	}
	if u.Phone != "" {
		j.Phone = &u.Phone
	}
	return j
}

type authJSON struct {
	AccessToken           string    `json:"accessToken"`
	AccessTokenExpiresAt  time.Time `json:"accessTokenExpiresAt"`
	RefreshToken          string    `json:"refreshToken"`
	RefreshTokenExpiresAt time.Time `json:"refreshTokenExpiresAt"`
	TokenType             string    `json:"tokenType"`
	User                  userJSON  `json:"user"`
	NewUser               bool      `json:"newUser"`
}

func toAuthJSON(a AuthResult) authJSON {
	return authJSON{
		AccessToken: a.AccessToken, AccessTokenExpiresAt: a.AccessTokenExpiresAt.UTC(),
		RefreshToken: a.RefreshToken, RefreshTokenExpiresAt: a.RefreshTokenExpiresAt.UTC(),
		TokenType: "Bearer", User: toUserJSON(a.User), NewUser: a.NewUser,
	}
}

type challengeJSON struct {
	ChallengeID        string    `json:"challengeId"`
	Channel            string    `json:"channel"`
	SentTo             string    `json:"sentTo"`
	ExpiresAt          time.Time `json:"expiresAt"`
	ResendAfterSeconds int       `json:"resendAfterSeconds"`
}

func toChallengeJSON(c ChallengeInfo) challengeJSON {
	return challengeJSON{c.ChallengeID, c.Channel, c.SentTo, c.ExpiresAt.UTC(), c.ResendAfterSeconds}
}

type deviceJSON struct {
	ID         string    `json:"id"`
	Platform   string    `json:"platform"`
	AppVersion string    `json:"appVersion"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

// --- handlers -------------------------------------------------------------------

func meta(r *http.Request) Meta {
	ua := r.UserAgent()
	if len(ua) > 256 {
		ua = ua[:256]
	}
	return Meta{IP: httpx.ClientIPFrom(r.Context()), UserAgent: ua, RequestID: httpx.RequestIDFrom(r.Context())}
}

func caller(r *http.Request) *auth.Principal {
	if p, ok := auth.PrincipalFrom(r.Context()); ok {
		return &p
	}
	return nil
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if p := httpx.DecodeJSON(r, dst); p != nil {
		httpx.WriteProblem(w, r, *p)
		return false
	}
	return true
}

func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if errors.As(err, &e) {
		p := httpx.NewProblem(e.Status, e.Code, e.Detail)
		if e.Field != "" {
			p.Errors = []httpx.FieldError{{Field: e.Field, Message: e.Detail}}
		}
		if e.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(e.RetryAfter.Seconds()))))
		}
		httpx.WriteProblem(w, r, p)
		return
	}
	logging.FromContext(r.Context()).Error("identity request failed", "error", err)
	httpx.Error(w, r, http.StatusInternalServerError, httpx.CodeInternal, "an unexpected error occurred")
}

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

func (m *Module) register(w http.ResponseWriter, r *http.Request) {
	var b registerBody
	if !decode(w, r, &b) {
		return
	}
	res, err := m.svc.Register(r.Context(), RegisterInput{
		DisplayName: b.DisplayName, Email: b.Email, Phone: b.Phone, Password: b.Password, Role: b.Role,
		TermsVersion: b.Consents.TermsVersion, PrivacyVersion: b.Consents.PrivacyVersion,
	}, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusCreated, toAuthJSON(res))
}

func (m *Module) login(w http.ResponseWriter, r *http.Request) {
	var b loginBody
	if !decode(w, r, &b) {
		return
	}
	res, err := m.svc.Login(r.Context(), b.Email, b.Password, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusOK, toAuthJSON(res))
}

func (m *Module) googleSignIn(w http.ResponseWriter, r *http.Request) {
	var b googleBody
	if !decode(w, r, &b) {
		return
	}
	in := GoogleInput{IDToken: b.IDToken, Role: b.Role}
	if b.Consents != nil {
		in.TermsVersion, in.PrivacyVersion = b.Consents.TermsVersion, b.Consents.PrivacyVersion
	}
	res, err := m.svc.Google(r.Context(), in, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if res.NewUser {
		status = http.StatusCreated
	}
	noStore(w)
	httpx.WriteJSON(w, status, toAuthJSON(res))
}

func (m *Module) sendCode(w http.ResponseWriter, r *http.Request) {
	var b sendCodeBody
	if !decode(w, r, &b) {
		return
	}
	c, err := m.svc.SendCode(r.Context(), caller(r), b.Purpose, b.Destination, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, toChallengeJSON(c))
}

func (m *Module) verifyCode(w http.ResponseWriter, r *http.Request) {
	var b verifyCodeBody
	if !decode(w, r, &b) {
		return
	}
	res, err := m.svc.VerifyCode(r.Context(), caller(r), b.ChallengeID, b.Code, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	if res.Auth != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"auth": toAuthJSON(*res.Auth)})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": toUserJSON(*res.User)})
}

func (m *Module) firebasePhone(w http.ResponseWriter, r *http.Request) {
	var b firebasePhoneBody
	if !decode(w, r, &b) {
		return
	}
	res, err := m.svc.FirebasePhone(r.Context(), caller(r), b.Purpose, b.IDToken, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	if res.Auth != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"auth": toAuthJSON(*res.Auth)})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user": toUserJSON(*res.User)})
}

func (m *Module) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var b forgotBody
	if !decode(w, r, &b) {
		return
	}
	c, err := m.svc.ForgotPassword(r.Context(), b.Identifier, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, toChallengeJSON(c))
}

func (m *Module) resetPassword(w http.ResponseWriter, r *http.Request) {
	var b resetBody
	if !decode(w, r, &b) {
		return
	}
	if err := m.svc.ResetPassword(r.Context(), b.ChallengeID, b.Code, b.NewPassword, meta(r)); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) refresh(w http.ResponseWriter, r *http.Request) {
	var b refreshBody
	if !decode(w, r, &b) {
		return
	}
	res, err := m.svc.Refresh(r.Context(), b.RefreshToken, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusOK, toAuthJSON(res))
}

func (m *Module) logout(w http.ResponseWriter, r *http.Request) {
	var b refreshBody
	if !decode(w, r, &b) {
		return
	}
	if err := m.svc.Logout(r.Context(), b.RefreshToken); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) logoutAll(w http.ResponseWriter, r *http.Request) {
	if err := m.svc.LogoutAll(r.Context(), auth.MustPrincipal(r.Context()).UserID, meta(r)); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) me(w http.ResponseWriter, r *http.Request) {
	u, err := m.svc.Me(r.Context(), auth.MustPrincipal(r.Context()).UserID)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, http.StatusOK, toUserJSON(u))
}

func (m *Module) updateMe(w http.ResponseWriter, r *http.Request) {
	var b struct {
		DisplayName *string `json:"displayName"`
		Locale      *string `json:"locale"`
	}
	if !decode(w, r, &b) {
		return
	}
	u, err := m.svc.UpdateMe(r.Context(), auth.MustPrincipal(r.Context()).UserID, b.DisplayName, b.Locale)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toUserJSON(u))
}

func (m *Module) deleteAccount(w http.ResponseWriter, r *http.Request) {
	var b deleteAccountBody
	if !decode(w, r, &b) {
		return
	}
	if err := m.svc.DeleteAccount(r.Context(), auth.MustPrincipal(r.Context()).UserID, b.Password, meta(r)); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) addRole(w http.ResponseWriter, r *http.Request) {
	var b roleBody
	if !decode(w, r, &b) {
		return
	}
	u, err := m.svc.AddRole(r.Context(), auth.MustPrincipal(r.Context()).UserID, b.Role, meta(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toUserJSON(u))
}

func (m *Module) registerDevice(w http.ResponseWriter, r *http.Request) {
	var b deviceBody
	if !decode(w, r, &b) {
		return
	}
	d, err := m.svc.RegisterDevice(r.Context(), auth.MustPrincipal(r.Context()).UserID, b.Platform, b.FCMToken, b.AppVersion)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, deviceJSON{d.ID, d.Platform, d.AppVersion, d.LastSeenAt.UTC()})
}

func (m *Module) deleteDevice(w http.ResponseWriter, r *http.Request) {
	if err := m.svc.DeleteDevice(r.Context(), auth.MustPrincipal(r.Context()).UserID, r.PathValue("deviceId")); err != nil {
		m.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MetaOf is meta for callers in other modules (the admin panel).
func MetaOf(r *http.Request) Meta { return meta(r) }
