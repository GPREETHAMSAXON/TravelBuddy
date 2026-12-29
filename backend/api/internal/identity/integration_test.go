package identity

// End-to-end tests of the identity endpoints against a real, migrated
// PostgreSQL. They are skipped unless TEST_DATABASE_URL is set, e.g.
//
//	TEST_DATABASE_URL=postgres://travelbuddy:travelbuddy@localhost:5432/travelbuddy?sslmode=disable go test ./internal/identity/
//
// CI sets it in the "database" job. The tests truncate identity tables.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/config"
	"travelbuddy/api/internal/platform/db"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/server"
)

// outbox captures messages instead of sending them.
type outbox struct {
	mu   sync.Mutex
	msgs map[string][]string // destination -> messages
}

func (o *outbox) SendSMS(_ context.Context, to, msg string) error { o.add(to, msg); return nil }
func (o *outbox) SendEmail(_ context.Context, to, _, body string) error {
	o.add(to, body)
	return nil
}
func (o *outbox) add(to, msg string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.msgs[to] = append(o.msgs[to], msg)
}

var codeRe = regexp.MustCompile(`\b(\d{6})\b`)

func (o *outbox) lastCode(t *testing.T, to string) string {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	msgs := o.msgs[to]
	if len(msgs) == 0 {
		t.Fatalf("no message sent to %s", to)
	}
	return codeRe.FindString(msgs[len(msgs)-1])
}

func (o *outbox) count(to string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.msgs[to])
}

type harness struct {
	t      *testing.T
	srv    *httptest.Server
	svc    *Service
	pool   *sql.DB
	box    *outbox
	google *fakeGoogle
	clock  time.Time
}

const terms, privacy = "2026-12-01", "2026-12-01"

func newHarness(t *testing.T) *harness {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	pool, err := db.Connect(ctx, db.Options{URL: url, MaxConns: 10, MinConns: 1, ConnectWait: 5 * time.Second}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if _, err := pool.ExecContext(ctx, `TRUNCATE identity.users, identity.otp_challenges, platform.audit_log CASCADE`); err != nil {
		// audit_log blocks DELETE by trigger, but TRUNCATE is allowed for tests.
		t.Fatal(err)
	}

	pub, priv, _ := ed25519.GenerateKey(nil)
	signer := auth.NewSigner("k1", priv, "travelbuddy", "travelbuddy-api", 15*time.Minute)
	verifier := auth.NewVerifier(map[string]ed25519.PublicKey{"k1": pub}, "travelbuddy", "travelbuddy-api")
	fg := newFakeGoogle(t)
	box := &outbox{msgs: map[string][]string{}}

	svc := NewService(pool, Config{
		AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 30 * 24 * time.Hour, SessionMaxAge: 90 * 24 * time.Hour,
		OTPSecret: []byte("0123456789abcdef0123456789abcdef"), TermsVersion: terms, PrivacyVersion: privacy,
	}, signer, NewGoogleVerifier([]string{"android-client"}, fg.srv.URL), box, box, log)

	h := &harness{t: t, svc: svc, pool: pool, box: box, google: fg, clock: time.Now()}
	svc.now = func() time.Time { return h.clock }

	handler, _ := server.New(server.Deps{
		Config: config.Config{Env: config.EnvLocal, MaxBodyBytes: 1 << 20, RateLimitRPS: 1000, RateLimitBurst: 1000},
		Log:    log,
	}, NewModule(svc, verifier, httpx.NewMemoryLimiter(1000, 1000)))
	h.srv = httptest.NewServer(handler)
	t.Cleanup(h.srv.Close)
	return h
}

func (h *harness) advance(d time.Duration) { h.clock = h.clock.Add(d) }

// call sends a JSON request and decodes the JSON response into a map.
func (h *harness) call(method, path, token string, body any) (int, map[string]any) {
	h.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, r)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	raw, _ := io.ReadAll(res.Body)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			h.t.Fatalf("%s %s: non-JSON response %d: %s", method, path, res.StatusCode, raw)
		}
	}
	return res.StatusCode, out
}

func (h *harness) expect(wantStatus int, method, path, token string, body any) map[string]any {
	h.t.Helper()
	got, out := h.call(method, path, token, body)
	if got != wantStatus {
		h.t.Fatalf("%s %s: status %d, want %d: %v", method, path, got, wantStatus, out)
	}
	return out
}

func problemType(m map[string]any) string {
	s, _ := m["type"].(string)
	return s[len(httpx.ProblemTypeBase):]
}

func consents() map[string]string {
	return map[string]string{"termsVersion": terms, "privacyVersion": privacy}
}

func (h *harness) register(email, password, role string) map[string]any {
	h.t.Helper()
	return h.expect(201, "POST", "/v1/auth/register", "", map[string]any{
		"displayName": "Test User", "email": email, "password": password, "role": role, "consents": consents(),
	})
}

func tokens(m map[string]any) (access, refresh string) {
	return m["accessToken"].(string), m["refreshToken"].(string)
}

func TestRegisterLoginAndMe(t *testing.T) {
	h := newHarness(t)

	reg := h.register("Saxon@Example.com", "beach sunset 42", "traveller")
	access, _ := tokens(reg)
	user := reg["user"].(map[string]any)
	if user["email"] != "Saxon@example.com" || user["emailVerified"] != false || reg["newUser"] != true {
		t.Fatalf("user = %v", reg)
	}

	// Duplicate email, case-insensitively.
	dup := h.expect(409, "POST", "/v1/auth/register", "", map[string]any{
		"displayName": "X", "email": "saxon@EXAMPLE.com", "password": "another good one", "role": "buddy", "consents": consents(),
	})
	if problemType(dup) != "email-taken" {
		t.Fatalf("dup = %v", dup)
	}

	// Validation.
	for name, body := range map[string]map[string]any{
		"weak password": {"displayName": "X", "email": "a@b.co", "password": "password123", "role": "traveller", "consents": consents()},
		"bad role":      {"displayName": "X", "email": "a@b.co", "password": "good password 1", "role": "admin", "consents": consents()},
		"old terms":     {"displayName": "X", "email": "a@b.co", "password": "good password 1", "role": "traveller", "consents": map[string]string{"termsVersion": "2020-01-01", "privacyVersion": privacy}},
		"bad phone":     {"displayName": "X", "email": "a@b.co", "phone": "12345", "password": "good password 1", "role": "traveller", "consents": consents()},
	} {
		if status, out := h.call("POST", "/v1/auth/register", "", body); status != 422 {
			t.Errorf("%s: status %d %v", name, status, out)
		}
	}

	me := h.expect(200, "GET", "/v1/me", access, nil)
	if me["displayName"] != "Test User" || me["hasPassword"] != true {
		t.Fatalf("me = %v", me)
	}
	h.expect(401, "GET", "/v1/me", "", nil)
	h.expect(401, "GET", "/v1/me", "not-a-token", nil)

	h.expect(200, "POST", "/v1/auth/login", "", map[string]string{"email": "saxon@example.com", "password": "beach sunset 42"})
	for _, body := range []map[string]string{
		{"email": "saxon@example.com", "password": "wrong password"},
		{"email": "nobody@example.com", "password": "beach sunset 42"},
	} {
		out := h.expect(401, "POST", "/v1/auth/login", "", body)
		if problemType(out) != "invalid-credentials" {
			t.Fatalf("login failure = %v", out)
		}
	}

	// Consents were recorded.
	var n int
	_ = h.pool.QueryRow(`SELECT count(*) FROM identity.consents`).Scan(&n)
	if n != 2 {
		t.Fatalf("consents = %d, want 2", n)
	}
}

func TestEmailAndPhoneVerification(t *testing.T) {
	h := newHarness(t)
	access, _ := tokens(h.register("v@example.com", "verify me please", "buddy"))

	// Email.
	sent := h.expect(202, "POST", "/v1/auth/otp/send", access, map[string]string{"purpose": "verify_email"})
	if sent["sentTo"] != "v***@example.com" {
		t.Fatalf("sent = %v", sent)
	}
	code := h.box.lastCode(t, "v@example.com")
	out := h.expect(200, "POST", "/v1/auth/otp/verify", access, map[string]string{"challengeId": sent["challengeId"].(string), "code": code})
	if out["user"].(map[string]any)["emailVerified"] != true {
		t.Fatalf("verify email = %v", out)
	}
	// A used code cannot be reused.
	h.expect(400, "POST", "/v1/auth/otp/verify", access, map[string]string{"challengeId": sent["challengeId"].(string), "code": code})
	// Already verified.
	h.expect(409, "POST", "/v1/auth/otp/send", access, map[string]string{"purpose": "verify_email"})
	// Needs sign-in.
	h.expect(401, "POST", "/v1/auth/otp/send", "", map[string]string{"purpose": "verify_email"})

	// Phone.
	phone := "+919876543210"
	sent = h.expect(202, "POST", "/v1/auth/otp/send", access, map[string]string{"purpose": "verify_phone", "destination": "+91 98765 43210"})
	out = h.expect(200, "POST", "/v1/auth/otp/verify", access, map[string]string{"challengeId": sent["challengeId"].(string), "code": h.box.lastCode(t, phone)})
	if u := out["user"].(map[string]any); u["phone"] != phone || u["phoneVerified"] != true {
		t.Fatalf("verify phone = %v", out)
	}

	// Another account cannot take the verified number.
	other, _ := tokens(h.register("other@example.com", "another good one", "traveller"))
	h.advance(2 * time.Minute)
	if got := problemType(h.expect(409, "POST", "/v1/auth/otp/send", other, map[string]string{"purpose": "verify_phone", "destination": phone})); got != "phone-taken" {
		t.Fatalf("got %s", got)
	}
}

func TestWrongCodesExhaustTheChallenge(t *testing.T) {
	h := newHarness(t)
	access, _ := tokens(h.register("w@example.com", "wrong codes test", "traveller"))
	sent := h.expect(202, "POST", "/v1/auth/otp/send", access, map[string]string{"purpose": "verify_email"})
	id := sent["challengeId"].(string)
	right := h.box.lastCode(t, "w@example.com")
	wrong := "000000"
	if right == wrong {
		wrong = "111111"
	}
	for range otpMaxAttempts {
		h.expect(400, "POST", "/v1/auth/otp/verify", access, map[string]string{"challengeId": id, "code": wrong})
	}
	// Attempts were committed despite the failures, so the right code is now useless.
	h.expect(400, "POST", "/v1/auth/otp/verify", access, map[string]string{"challengeId": id, "code": right})
}

func TestCodeExpiry(t *testing.T) {
	h := newHarness(t)
	access, _ := tokens(h.register("e@example.com", "expiry test pw", "traveller"))
	sent := h.expect(202, "POST", "/v1/auth/otp/send", access, map[string]string{"purpose": "verify_email"})
	h.advance(otpTTL + time.Second)
	h.expect(400, "POST", "/v1/auth/otp/verify", access, map[string]string{
		"challengeId": sent["challengeId"].(string), "code": h.box.lastCode(t, "e@example.com"),
	})
}

func TestPhoneLoginAndSendLimits(t *testing.T) {
	h := newHarness(t)
	access, _ := tokens(h.register("p@example.com", "phone login test", "traveller"))
	phone := "+919812345678"
	sent := h.expect(202, "POST", "/v1/auth/otp/send", access, map[string]string{"purpose": "verify_phone", "destination": phone})
	h.expect(200, "POST", "/v1/auth/otp/verify", access, map[string]string{"challengeId": sent["challengeId"].(string), "code": h.box.lastCode(t, phone)})

	// Cooldown applies to the same number.
	h.expect(429, "POST", "/v1/auth/otp/send", "", map[string]string{"purpose": "login_phone", "destination": phone})
	h.advance(otpCooldown + time.Second)

	sent = h.expect(202, "POST", "/v1/auth/otp/send", "", map[string]string{"purpose": "login_phone", "destination": phone})
	out := h.expect(200, "POST", "/v1/auth/otp/verify", "", map[string]string{"challengeId": sent["challengeId"].(string), "code": h.box.lastCode(t, phone)})
	if out["auth"].(map[string]any)["user"].(map[string]any)["email"] != "p@example.com" {
		t.Fatalf("phone login = %v", out)
	}

	// Unknown number: same response shape, nothing sent.
	unknown := "+919000000001"
	sent = h.expect(202, "POST", "/v1/auth/otp/send", "", map[string]string{"purpose": "login_phone", "destination": unknown})
	if sent["challengeId"] == "" || h.box.count(unknown) != 0 {
		t.Fatalf("decoy = %v, sent %d", sent, h.box.count(unknown))
	}
	h.expect(400, "POST", "/v1/auth/otp/verify", "", map[string]string{"challengeId": sent["challengeId"].(string), "code": "123456"})

	// Hourly cap: 5 sends per destination per hour.
	for i := 1; i < otpMaxPerHour; i++ {
		h.advance(otpCooldown + time.Second)
		h.expect(202, "POST", "/v1/auth/otp/send", "", map[string]string{"purpose": "login_phone", "destination": unknown})
	}
	h.advance(otpCooldown + time.Second)
	status, _ := h.call("POST", "/v1/auth/otp/send", "", map[string]string{"purpose": "login_phone", "destination": unknown})
	if status != 429 {
		t.Fatalf("hourly cap: status %d", status)
	}
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	h := newHarness(t)
	_, r1 := tokens(h.register("r@example.com", "refresh test pw", "traveller"))

	out := h.expect(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r1})
	_, r2 := tokens(out)
	if r2 == r1 {
		t.Fatal("token not rotated")
	}

	// Within the race window: rejected, family intact.
	if got := problemType(h.expect(409, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r1})); got != "refresh-in-progress" {
		t.Fatalf("got %s", got)
	}
	_, r3 := tokens(h.expect(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r2}))

	// Later reuse of an old token: theft. The whole family dies, r3 included.
	h.advance(time.Minute)
	h.expect(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r1})
	h.expect(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r3})

	var n int
	_ = h.pool.QueryRow(`SELECT count(*) FROM platform.audit_log WHERE action = 'session.reuse_detected'`).Scan(&n)
	if n != 1 {
		t.Fatalf("reuse audits = %d", n)
	}
}

func TestRefreshExpiry(t *testing.T) {
	h := newHarness(t)
	_, r := tokens(h.register("x@example.com", "expiry refresh pw", "traveller"))
	h.advance(31 * 24 * time.Hour)
	h.expect(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r})
}

func TestLogoutAndLogoutAll(t *testing.T) {
	h := newHarness(t)
	reg := h.register("l@example.com", "logout test pw", "traveller")
	access, r1 := tokens(reg)
	_, r2 := tokens(h.expect(200, "POST", "/v1/auth/login", "", map[string]string{"email": "l@example.com", "password": "logout test pw"}))

	h.expect(204, "POST", "/v1/auth/logout", "", map[string]string{"refreshToken": r1})
	h.expect(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r1})
	h.expect(204, "POST", "/v1/auth/logout", "", map[string]string{"refreshToken": "unknown"}) // idempotent

	h.expect(204, "POST", "/v1/auth/logout-all", access, nil)
	h.expect(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r2})
}

func TestForgotAndResetPassword(t *testing.T) {
	h := newHarness(t)
	_, r := tokens(h.register("f@example.com", "old password here", "traveller"))

	sent := h.expect(202, "POST", "/v1/auth/password/forgot", "", map[string]string{"identifier": "F@example.com"})
	code := h.box.lastCode(t, "f@example.com")
	// Weak new password is refused before the code is spent.
	h.expect(422, "POST", "/v1/auth/password/reset", "", map[string]string{"challengeId": sent["challengeId"].(string), "code": code, "newPassword": "12345678"})
	h.expect(204, "POST", "/v1/auth/password/reset", "", map[string]string{"challengeId": sent["challengeId"].(string), "code": code, "newPassword": "brand new secret"})

	h.expect(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": r}) // signed out everywhere
	h.expect(401, "POST", "/v1/auth/login", "", map[string]string{"email": "f@example.com", "password": "old password here"})
	out := h.expect(200, "POST", "/v1/auth/login", "", map[string]string{"email": "f@example.com", "password": "brand new secret"})
	if out["user"].(map[string]any)["emailVerified"] != true {
		t.Fatal("reset by email code should verify the email")
	}

	// Changing letter case does not get around the per-address limit.
	h.expect(429, "POST", "/v1/auth/password/forgot", "", map[string]string{"identifier": "f@EXAMPLE.com"})
	h.expect(429, "POST", "/v1/auth/password/forgot", "", map[string]string{"identifier": "F@example.com"})

	// Unknown account: same response, nothing sent.
	h.expect(202, "POST", "/v1/auth/password/forgot", "", map[string]string{"identifier": "ghost@example.com"})
	if h.box.count("ghost@example.com") != 0 {
		t.Fatal("sent a reset code to an unknown account")
	}
}

func TestGoogleSignIn(t *testing.T) {
	h := newHarness(t)
	now := time.Now().Unix()
	idToken := func(sub, email string) string {
		return h.google.sign(t, "RS256", h.google.kid, map[string]any{
			"iss": "https://accounts.google.com", "aud": "android-client", "sub": sub,
			"email": email, "email_verified": true, "name": "Google User", "iat": now, "exp": now + 3600,
		})
	}

	// New Google account: needs role and consent first.
	out := h.expect(422, "POST", "/v1/auth/google", "", map[string]any{"idToken": idToken("g-1", "g1@gmail.com")})
	if problemType(out) != "registration-required" {
		t.Fatalf("got %v", out)
	}
	out = h.expect(201, "POST", "/v1/auth/google", "", map[string]any{"idToken": idToken("g-1", "g1@gmail.com"), "role": "buddy", "consents": consents()})
	u := out["user"].(map[string]any)
	if u["emailVerified"] != true || u["hasPassword"] != false {
		t.Fatalf("google user = %v", u)
	}
	again := h.expect(200, "POST", "/v1/auth/google", "", map[string]any{"idToken": idToken("g-1", "g1@gmail.com")})
	if again["user"].(map[string]any)["id"] != u["id"] {
		t.Fatal("second sign-in created a new account")
	}

	// Pre-hijacking defence: someone registered victim@gmail.com with a
	// password but never verified it. The real owner signs in with Google.
	_, attackerRefresh := tokens(h.register("victim@gmail.com", "attacker password", "traveller"))
	h.expect(200, "POST", "/v1/auth/google", "", map[string]any{"idToken": idToken("g-victim", "victim@gmail.com")})
	h.expect(401, "POST", "/v1/auth/login", "", map[string]string{"email": "victim@gmail.com", "password": "attacker password"})
	h.expect(401, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": attackerRefresh})

	// Bad token.
	h.expect(401, "POST", "/v1/auth/google", "", map[string]any{"idToken": "a.b.c"})
}

func TestRolesDevicesAndDeletion(t *testing.T) {
	h := newHarness(t)
	access, refresh := tokens(h.register("d@example.com", "devices test pw", "traveller"))

	u := h.expect(200, "POST", "/v1/me/roles", access, map[string]string{"role": "buddy"})
	if roles := u["roles"].([]any); len(roles) != 2 {
		t.Fatalf("roles = %v", roles)
	}
	h.expect(200, "POST", "/v1/me/roles", access, map[string]string{"role": "buddy"}) // idempotent
	h.expect(422, "POST", "/v1/me/roles", access, map[string]string{"role": "admin"})
	// New role appears in the token after refresh.
	re := h.expect(200, "POST", "/v1/auth/refresh", "", map[string]string{"refreshToken": refresh})
	access, _ = tokens(re)

	fcm := "fcm-token-abcdefghijklmnopqrstuvwxyz"
	dev := h.expect(200, "POST", "/v1/me/devices", access, map[string]string{"platform": "android", "fcmToken": fcm, "appVersion": "1.0.0"})
	// The same install signs in as someone else: the token moves accounts.
	other, _ := tokens(h.register("o@example.com", "other user pw", "traveller"))
	moved := h.expect(200, "POST", "/v1/me/devices", other, map[string]string{"platform": "android", "fcmToken": fcm})
	if moved["id"] != dev["id"] {
		t.Fatal("device should be re-assigned, not duplicated")
	}
	h.expect(404, "DELETE", "/v1/me/devices/"+dev["id"].(string), access, nil) // no longer ours
	h.expect(204, "DELETE", "/v1/me/devices/"+dev["id"].(string), other, nil)

	// Deletion needs the password.
	h.expect(403, "DELETE", "/v1/me", access, map[string]string{"password": "wrong"})
	h.expect(204, "DELETE", "/v1/me", access, map[string]string{"password": "devices test pw"})
	h.expect(403, "GET", "/v1/me", access, nil)
	h.expect(401, "POST", "/v1/auth/login", "", map[string]string{"email": "d@example.com", "password": "devices test pw"})
	// The email is free again.
	h.register("d@example.com", "a fresh account", "traveller")
}
