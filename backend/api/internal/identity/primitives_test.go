package identity

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashAndVerify(t *testing.T) {
	h := newHasher(2)
	ctx := context.Background()
	enc, err := h.Hash(ctx, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected encoding %q", enc)
	}
	ok, rehash, err := h.Verify(ctx, "correct horse battery", enc)
	if err != nil || !ok || rehash {
		t.Fatalf("verify good: ok=%v rehash=%v err=%v", ok, rehash, err)
	}
	ok, _, err = h.Verify(ctx, "wrong", enc)
	if err != nil || ok {
		t.Fatalf("verify bad: ok=%v err=%v", ok, err)
	}
	// Older, weaker parameters still verify and are flagged for upgrade.
	weak := strings.Replace(enc, "m=19456,t=2", "m=8192,t=1", 1)
	if _, rehash, err := h.Verify(ctx, "x", weak); err != nil || !rehash {
		t.Fatalf("weak hash: rehash=%v err=%v", rehash, err)
	}
	if _, _, err := h.Verify(ctx, "x", dummyHash); err != nil {
		t.Fatalf("dummy hash must parse: %v", err)
	}
	if _, _, err := h.Verify(ctx, "x", "$2a$10$bcrypt"); err == nil {
		t.Fatal("foreign hash accepted")
	}
}

func TestCheckPassword(t *testing.T) {
	cases := map[string]bool{
		"short":                  false,
		"password123":            false,
		"a@b.co":                 false,
		strings.Repeat("x", 129): false,
		"beach sunset 42":        true,
		"ఆరకు లోయ అందం":          true,
	}
	for pw, want := range cases {
		if got := checkPassword(pw, "a@b.co") == ""; got != want {
			t.Errorf("checkPassword(%q) ok=%v, want %v", pw, got, want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	cases := map[string]string{
		" Saxon@Example.COM ": "Saxon@example.com",
		"a.b+tag@mail.co.in":  "a.b+tag@mail.co.in",
		"no-at-sign":          "",
		"Name <a@b.com>":      "",
		"a@localhost":         "",
		"two@@b.com":          "",
		"spaces in@b.com":     "",
	}
	for in, want := range cases {
		if got := normalizeEmail(in); got != want {
			t.Errorf("normalizeEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"+91 98765 43210": "+919876543210",
		"+91-98765-43210": "+919876543210",
		"+915876543210":   "", // Indian mobiles start 6-9
		"+9198765432":     "", // too short for India
		"9876543210":      "", // no country code
		"+14155552671":    "+14155552671",
		"+0123456789":     "",
	}
	for in, want := range cases {
		if got := normalizePhone(in); got != want {
			t.Errorf("normalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMasking(t *testing.T) {
	if got := maskEmail("saxon@example.com"); got != "s***@example.com" {
		t.Errorf("maskEmail = %q", got)
	}
	if got := maskPhone("+919876543210"); got != "+91********10" {
		t.Errorf("maskPhone = %q", got)
	}
}

func TestOTPAndTokens(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c, err := newOTP()
		if err != nil || len(c) != 6 || strings.Trim(c, "0123456789") != "" {
			t.Fatalf("bad otp %q %v", c, err)
		}
		seen[c] = true
	}
	if len(seen) < 190 {
		t.Fatalf("otp codes not random enough: %d unique of 200", len(seen))
	}
	secret := []byte("s")
	if string(otpHash(secret, "c1", "123456")) == string(otpHash(secret, "c2", "123456")) {
		t.Fatal("otp hash must bind to the challenge")
	}
	tok, digest, err := newRefreshToken()
	if err != nil || len(tok) != 43 || string(hashRefreshToken(tok)) != string(digest) {
		t.Fatalf("refresh token: %q %v", tok, err)
	}
}

// --- Google ID token verification against a fake key server ---

type fakeGoogle struct {
	key *rsa.PrivateKey
	kid string
	srv *httptest.Server
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeGoogle{key: key, kid: "kid-1"}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": f.kid, "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGoogle) sign(t *testing.T, alg, kid string, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	c, _ := json.Marshal(claims)
	in := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	d := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, d[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestGoogleVerifier(t *testing.T) {
	f := newFakeGoogle(t)
	g := NewGoogleVerifier([]string{"android-client", "ios-client"}, f.srv.URL)
	now := time.Now().Unix()
	claims := func(over map[string]any) map[string]any {
		c := map[string]any{
			"iss": "https://accounts.google.com", "aud": "android-client", "sub": "1234567890",
			"email": "saxon@gmail.com", "email_verified": true, "name": "Saxon",
			"iat": now, "exp": now + 3600,
		}
		for k, v := range over {
			c[k] = v
		}
		return c
	}
	ctx := context.Background()

	id, err := g.Verify(ctx, f.sign(t, "RS256", f.kid, claims(nil)))
	if err != nil || id.Subject != "1234567890" || !id.EmailVerified || id.Email != "saxon@gmail.com" {
		t.Fatalf("valid token: %+v %v", id, err)
	}
	if id, err := g.Verify(ctx, f.sign(t, "RS256", f.kid, claims(map[string]any{"email_verified": "true", "aud": "ios-client"}))); err != nil || !id.EmailVerified {
		t.Fatalf("string email_verified: %+v %v", id, err)
	}

	bad := map[string]string{
		"wrong audience": f.sign(t, "RS256", f.kid, claims(map[string]any{"aud": "someone-else"})),
		"wrong issuer":   f.sign(t, "RS256", f.kid, claims(map[string]any{"iss": "https://evil.example"})),
		"expired":        f.sign(t, "RS256", f.kid, claims(map[string]any{"exp": now - 7200, "iat": now - 10800})),
		"unknown kid":    f.sign(t, "RS256", "kid-404", claims(nil)),
		"alg HS256":      f.sign(t, "HS256", f.kid, claims(nil)),
		"garbage":        "a.b.c",
	}
	for name, tok := range bad {
		t.Run(name, func(t *testing.T) {
			if _, err := g.Verify(ctx, tok); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}

	// Tampered payload keeps the original signature.
	good := f.sign(t, "RS256", f.kid, claims(nil))
	p := strings.Split(good, ".")
	forged, _ := json.Marshal(claims(map[string]any{"sub": "attacker"}))
	if _, err := g.Verify(ctx, p[0]+"."+base64.RawURLEncoding.EncodeToString(forged)+"."+p[2]); err == nil {
		t.Fatal("tampered token accepted")
	}
}

func TestCacheMaxAge(t *testing.T) {
	if d := cacheMaxAge("public, max-age=19000, must-revalidate"); d != 19000*time.Second {
		t.Fatalf("got %v", d)
	}
	if d := cacheMaxAge("max-age=1"); d != 5*time.Minute {
		t.Fatalf("lower clamp: %v", d)
	}
	if d := cacheMaxAge(""); d != time.Hour {
		t.Fatalf("default: %v", d)
	}
}
