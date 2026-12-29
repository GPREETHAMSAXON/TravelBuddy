// Package auth issues and verifies access tokens and provides the middleware
// every module uses to identify the caller.
//
// Access tokens are JWTs signed with Ed25519 ("EdDSA"). Only this one
// algorithm is accepted, which rules out the classic JWT algorithm-confusion
// attacks. Tokens are short-lived (15 minutes); long-lived sign-in is held by
// rotating refresh tokens in the identity module.
package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Claims are the fields carried in an access token.
type Claims struct {
	Issuer    string   `json:"iss"`
	Subject   string   `json:"sub"` // user ID
	Audience  string   `json:"aud"`
	IssuedAt  int64    `json:"iat"`
	ExpiresAt int64    `json:"exp"`
	ID        string   `json:"jti"`
	Roles     []string `json:"roles"`
	SessionID string   `json:"sid"` // refresh-token family, for audit and revocation
	// AMR lists how the user authenticated (RFC 8176); "mfa" after a
	// second factor in this session.
	AMR []string `json:"amr,omitempty"`
}

// HasMFA reports whether the token was issued after a second factor.
func (c Claims) HasMFA() bool { return slices.Contains(c.AMR, "mfa") }

// ErrInvalidToken is returned for any token that must be rejected. The
// reason is wrapped for logs; clients only ever see "invalid token".
var ErrInvalidToken = errors.New("invalid token")

var b64 = base64.RawURLEncoding

type header struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	Kid string `json:"kid"`
}

// Signer issues access tokens.
type Signer struct {
	kid      string
	key      ed25519.PrivateKey
	issuer   string
	audience string
	ttl      time.Duration
	now      func() time.Time
}

// NewSigner returns a Signer. kid names the key so verifiers can pick it
// during key rotation.
func NewSigner(kid string, key ed25519.PrivateKey, issuer, audience string, ttl time.Duration) *Signer {
	return &Signer{kid: kid, key: key, issuer: issuer, audience: audience, ttl: ttl, now: time.Now}
}

// TTL is the access-token lifetime.
func (s *Signer) TTL() time.Duration { return s.ttl }

// Sign issues a token for the user. It returns the token and its expiry.
func (s *Signer) Sign(userID, sessionID string, roles []string, amr ...string) (string, time.Time, error) {
	now := s.now()
	exp := now.Add(s.ttl)
	var jti [16]byte
	if _, err := rand.Read(jti[:]); err != nil {
		return "", time.Time{}, err
	}
	if roles == nil {
		roles = []string{}
	}
	h, err := json.Marshal(header{Alg: "EdDSA", Typ: "JWT", Kid: s.kid})
	if err != nil {
		return "", time.Time{}, err
	}
	c, err := json.Marshal(Claims{
		Issuer: s.issuer, Subject: userID, Audience: s.audience,
		IssuedAt: now.Unix(), ExpiresAt: exp.Unix(), ID: hex.EncodeToString(jti[:]),
		Roles: roles, SessionID: sessionID, AMR: amr,
	})
	if err != nil {
		return "", time.Time{}, err
	}
	signingInput := b64.EncodeToString(h) + "." + b64.EncodeToString(c)
	sig := ed25519.Sign(s.key, []byte(signingInput))
	return signingInput + "." + b64.EncodeToString(sig), exp, nil
}

// Verifier checks access tokens against one or more public keys.
type Verifier struct {
	// AdminMFA makes admin routes require a token issued after a second
	// factor (RequireRole(RoleAdmin) answers 403 mfa-required otherwise).
	AdminMFA bool
	keys     map[string]ed25519.PublicKey
	issuer   string
	audience string
	leeway   time.Duration
	now      func() time.Time
}

// NewVerifier returns a Verifier that accepts tokens signed by any of keys
// (keyed by kid). Keep the previous key here during rotation.
func NewVerifier(keys map[string]ed25519.PublicKey, issuer, audience string) *Verifier {
	return &Verifier{keys: keys, issuer: issuer, audience: audience, leeway: 30 * time.Second, now: time.Now}
}

// Verify parses and validates a token.
func (v *Verifier) Verify(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 4096 {
		return Claims{}, fmt.Errorf("%w: malformed", ErrInvalidToken)
	}
	hb, err := b64.DecodeString(parts[0])
	if err != nil {
		return Claims{}, fmt.Errorf("%w: header encoding", ErrInvalidToken)
	}
	var h header
	if err := json.Unmarshal(hb, &h); err != nil {
		return Claims{}, fmt.Errorf("%w: header json", ErrInvalidToken)
	}
	if h.Alg != "EdDSA" {
		return Claims{}, fmt.Errorf("%w: alg %q not allowed", ErrInvalidToken, h.Alg)
	}
	key, ok := v.keys[h.Kid]
	if !ok {
		return Claims{}, fmt.Errorf("%w: unknown kid %q", ErrInvalidToken, h.Kid)
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), sig) {
		return Claims{}, fmt.Errorf("%w: bad signature", ErrInvalidToken)
	}
	cb, err := b64.DecodeString(parts[1])
	if err != nil {
		return Claims{}, fmt.Errorf("%w: claims encoding", ErrInvalidToken)
	}
	var c Claims
	if err := json.Unmarshal(cb, &c); err != nil {
		return Claims{}, fmt.Errorf("%w: claims json", ErrInvalidToken)
	}
	now := v.now()
	switch {
	case c.Issuer != v.issuer:
		return Claims{}, fmt.Errorf("%w: issuer", ErrInvalidToken)
	case c.Audience != v.audience:
		return Claims{}, fmt.Errorf("%w: audience", ErrInvalidToken)
	case c.Subject == "":
		return Claims{}, fmt.Errorf("%w: no subject", ErrInvalidToken)
	case now.After(time.Unix(c.ExpiresAt, 0).Add(v.leeway)):
		return Claims{}, fmt.Errorf("%w: expired", ErrInvalidToken)
	case time.Unix(c.IssuedAt, 0).After(now.Add(v.leeway)):
		return Claims{}, fmt.Errorf("%w: issued in the future", ErrInvalidToken)
	}
	return c, nil
}

// ParsePrivateKey decodes a standard-base64 Ed25519 seed (32 bytes) or full
// private key (64 bytes).
func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("signing key is not base64: %w", err)
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, fmt.Errorf("signing key must be 32 or 64 bytes, got %d", len(raw))
	}
}

// ParsePublicKey decodes a standard-base64 Ed25519 public key.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("public key must be 32 bytes of standard base64")
	}
	return ed25519.PublicKey(raw), nil
}
