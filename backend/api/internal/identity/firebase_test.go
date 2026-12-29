package identity

import (
	"context"
	"testing"
	"time"
)

func TestFirebaseVerifier(t *testing.T) {
	f := newFakeGoogle(t)
	v := NewFirebaseVerifier("travelbuddy-test", f.srv.URL)
	if !v.Enabled() || NewFirebaseVerifier("", f.srv.URL).Enabled() {
		t.Fatal("Enabled should follow the project ID")
	}
	now := time.Now().Unix()
	claims := func(over map[string]any) map[string]any {
		c := map[string]any{
			"iss": "https://securetoken.google.com/travelbuddy-test", "aud": "travelbuddy-test",
			"sub": "firebase-uid-1", "iat": now, "exp": now + 3600, "auth_time": now - 30,
			"phone_number": "+919876543210",
			"firebase":     map[string]any{"sign_in_provider": "phone"},
		}
		for k, val := range over {
			c[k] = val
		}
		return c
	}
	ctx := context.Background()

	phone, err := v.VerifyPhone(ctx, f.sign(t, "RS256", f.kid, claims(nil)))
	if err != nil || phone != "+919876543210" {
		t.Fatalf("valid token: %q %v", phone, err)
	}

	bad := map[string]string{
		"wrong audience": f.sign(t, "RS256", f.kid, claims(map[string]any{"aud": "other-project"})),
		"wrong issuer":   f.sign(t, "RS256", f.kid, claims(map[string]any{"iss": "https://securetoken.google.com/other-project"})),
		"expired":        f.sign(t, "RS256", f.kid, claims(map[string]any{"exp": now - 7200, "iat": now - 10800})),
		"old sign-in":    f.sign(t, "RS256", f.kid, claims(map[string]any{"auth_time": now - 3600})),
		"not phone":      f.sign(t, "RS256", f.kid, claims(map[string]any{"firebase": map[string]any{"sign_in_provider": "password"}})),
		"no phone":       f.sign(t, "RS256", f.kid, claims(map[string]any{"phone_number": ""})),
		"bad phone":      f.sign(t, "RS256", f.kid, claims(map[string]any{"phone_number": "12345"})),
		"unknown kid":    f.sign(t, "RS256", "kid-404", claims(nil)),
		"wrong alg":      f.sign(t, "HS256", f.kid, claims(nil)),
		"malformed":      "not.a.jwt.at.all",
	}
	for name, tok := range bad {
		if _, err := v.VerifyPhone(ctx, tok); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Tampering with the claims breaks the signature.
	good := f.sign(t, "RS256", f.kid, claims(nil))
	other := f.sign(t, "RS256", f.kid, claims(map[string]any{"phone_number": "+919999999999"}))
	if _, err := v.VerifyPhone(ctx, good[:len(good)-10]+other[len(other)-10:]); err == nil {
		t.Error("tampered signature accepted")
	}
}
