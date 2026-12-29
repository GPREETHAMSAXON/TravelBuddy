package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestSignAndVerify(t *testing.T) {
	pub, priv := keys(t)
	s := NewSigner("k1", priv, "travelbuddy", "travelbuddy-api", 15*time.Minute)
	v := NewVerifier(map[string]ed25519.PublicKey{"k1": pub}, "travelbuddy", "travelbuddy-api")

	tok, exp, err := s.Sign("user-1", "fam-1", []string{"traveller"})
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 14*time.Minute {
		t.Fatalf("expiry too soon: %v", exp)
	}
	c, err := v.Verify(tok)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if c.Subject != "user-1" || c.SessionID != "fam-1" || len(c.Roles) != 1 || c.Roles[0] != "traveller" {
		t.Fatalf("claims = %+v", c)
	}
}

func TestVerifyRejects(t *testing.T) {
	pub, priv := keys(t)
	otherPub, otherPriv := keys(t)
	_ = otherPub
	good := NewSigner("k1", priv, "travelbuddy", "travelbuddy-api", time.Minute)
	v := NewVerifier(map[string]ed25519.PublicKey{"k1": pub}, "travelbuddy", "travelbuddy-api")

	tok, _, _ := good.Sign("u", "s", nil)
	parts := strings.Split(tok, ".")

	forge := func(h map[string]string) string {
		hb, _ := json.Marshal(h)
		return b64.EncodeToString(hb) + "." + parts[1] + "." + parts[2]
	}
	expired := NewSigner("k1", priv, "travelbuddy", "travelbuddy-api", time.Minute)
	expired.now = func() time.Time { return time.Now().Add(-time.Hour) }
	expTok, _, _ := expired.Sign("u", "s", nil)
	wrongKey, _, _ := NewSigner("k1", otherPriv, "travelbuddy", "travelbuddy-api", time.Minute).Sign("u", "s", nil)
	wrongAud, _, _ := NewSigner("k1", priv, "travelbuddy", "someone-else", time.Minute).Sign("u", "s", nil)
	wrongIss, _, _ := NewSigner("k1", priv, "evil", "travelbuddy-api", time.Minute).Sign("u", "s", nil)
	unknownKid, _, _ := NewSigner("k9", priv, "travelbuddy", "travelbuddy-api", time.Minute).Sign("u", "s", nil)

	cases := map[string]string{
		"garbage":          "not-a-token",
		"alg none":         forge(map[string]string{"alg": "none", "typ": "JWT", "kid": "k1"}),
		"alg HS256":        forge(map[string]string{"alg": "HS256", "typ": "JWT", "kid": "k1"}),
		"tampered payload": parts[0] + "." + b64.EncodeToString([]byte(`{"sub":"admin"}`)) + "." + parts[2],
		"no signature":     parts[0] + "." + parts[1] + ".",
		"expired":          expTok,
		"other key":        wrongKey,
		"wrong audience":   wrongAud,
		"wrong issuer":     wrongIss,
		"unknown kid":      unknownKid,
	}
	for name, tok := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := v.Verify(tok); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

func TestKeyRotation(t *testing.T) {
	oldPub, oldPriv := keys(t)
	newPub, newPriv := keys(t)
	v := NewVerifier(map[string]ed25519.PublicKey{"old": oldPub, "new": newPub}, "i", "a")
	for kid, priv := range map[string]ed25519.PrivateKey{"old": oldPriv, "new": newPriv} {
		tok, _, _ := NewSigner(kid, priv, "i", "a", time.Minute).Sign("u", "s", nil)
		if _, err := v.Verify(tok); err != nil {
			t.Fatalf("%s key rejected: %v", kid, err)
		}
	}
}

func TestParseKeys(t *testing.T) {
	pub, priv := keys(t)
	seed := base64.StdEncoding.EncodeToString(priv.Seed())
	got, err := ParsePrivateKey(seed)
	if err != nil || !got.Equal(priv) {
		t.Fatalf("seed: %v", err)
	}
	if _, err := ParsePrivateKey(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("short key accepted")
	}
	gotPub, err := ParsePublicKey(base64.StdEncoding.EncodeToString(pub))
	if err != nil || !gotPub.Equal(pub) {
		t.Fatalf("pub: %v", err)
	}
}

func TestMiddleware(t *testing.T) {
	pub, priv := keys(t)
	s := NewSigner("k1", priv, "i", "a", time.Minute)
	v := NewVerifier(map[string]ed25519.PublicKey{"k1": pub}, "i", "a")

	var seen Principal
	h := RequireAuth(v)(RequireRole(RoleBuddy)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = MustPrincipal(r.Context())
	})))

	do := func(authz string) int {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	buddy, _, _ := s.Sign("u1", "s1", []string{RoleTraveller, RoleBuddy})
	traveller, _, _ := s.Sign("u2", "s2", []string{RoleTraveller})

	if c := do(""); c != 401 {
		t.Fatalf("no token: %d", c)
	}
	if c := do("Bearer nope"); c != 401 {
		t.Fatalf("bad token: %d", c)
	}
	if c := do("Bearer " + traveller); c != 403 {
		t.Fatalf("missing role: %d", c)
	}
	if c := do("bearer " + buddy); c != 200 || seen.UserID != "u1" {
		t.Fatalf("buddy: %d %+v", c, seen)
	}
}
