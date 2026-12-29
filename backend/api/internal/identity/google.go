package identity

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// GoogleCertsURL publishes Google's current ID-token signing keys.
const GoogleCertsURL = "https://www.googleapis.com/oauth2/v3/certs"

// GoogleIdentity is what TravelBuddy uses from a verified Google ID token.
type GoogleIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// GoogleVerifier checks ID tokens from Google Sign-In on the device.
// It verifies the RS256 signature against Google's published keys (cached
// per the response's Cache-Control), the issuer, the audience (our client
// IDs), and expiry.
type GoogleVerifier struct {
	clientIDs []string
	certsURL  string
	client    *http.Client
	now       func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	expires time.Time
}

// NewGoogleVerifier accepts tokens issued to any of clientIDs (Android, iOS
// and web client IDs from Google Cloud Console).
func NewGoogleVerifier(clientIDs []string, certsURL string) *GoogleVerifier {
	return &GoogleVerifier{
		clientIDs: clientIDs,
		certsURL:  certsURL,
		client:    &http.Client{Timeout: 5 * time.Second},
		now:       time.Now,
	}
}

// Enabled reports whether any client ID is configured.
func (g *GoogleVerifier) Enabled() bool { return len(g.clientIDs) > 0 }

var errGoogleToken = errors.New("invalid Google ID token")

// Verify validates token and returns the identity it asserts.
func (g *GoogleVerifier) Verify(ctx context.Context, token string) (GoogleIdentity, error) {
	parts, err := g.checkSignature(ctx, token, errGoogleToken)
	if err != nil {
		return GoogleIdentity{}, err
	}

	var c struct {
		Iss           string          `json:"iss"`
		Aud           string          `json:"aud"`
		Sub           string          `json:"sub"`
		Exp           int64           `json:"exp"`
		Iat           int64           `json:"iat"`
		Email         string          `json:"email"`
		EmailVerified json.RawMessage `json:"email_verified"` // Google has sent both true and "true"
		Name          string          `json:"name"`
	}
	if err := decodeSegment(parts[1], &c); err != nil {
		return GoogleIdentity{}, fmt.Errorf("%w: claims", errGoogleToken)
	}
	now := g.now()
	switch {
	case c.Iss != "accounts.google.com" && c.Iss != "https://accounts.google.com":
		return GoogleIdentity{}, fmt.Errorf("%w: issuer", errGoogleToken)
	case !slices.Contains(g.clientIDs, c.Aud):
		return GoogleIdentity{}, fmt.Errorf("%w: audience", errGoogleToken)
	case c.Sub == "":
		return GoogleIdentity{}, fmt.Errorf("%w: subject", errGoogleToken)
	case now.After(time.Unix(c.Exp, 0).Add(time.Minute)):
		return GoogleIdentity{}, fmt.Errorf("%w: expired", errGoogleToken)
	case time.Unix(c.Iat, 0).After(now.Add(5 * time.Minute)):
		return GoogleIdentity{}, fmt.Errorf("%w: issued in the future", errGoogleToken)
	}
	verified := string(c.EmailVerified) == "true" || string(c.EmailVerified) == `"true"`
	return GoogleIdentity{Subject: c.Sub, Email: c.Email, EmailVerified: verified, Name: c.Name}, nil
}

// checkSignature verifies an RS256 JWT against the cached key set and
// returns its three segments.
func (g *GoogleVerifier) checkSignature(ctx context.Context, token string, base error) ([]string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 8192 {
		return nil, fmt.Errorf("%w: malformed", base)
	}
	var h struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := decodeSegment(parts[0], &h); err != nil || h.Alg != "RS256" {
		return nil, fmt.Errorf("%w: header", base)
	}
	key, err := g.key(ctx, h.Kid)
	if err != nil {
		return nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: signature encoding", base)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return nil, fmt.Errorf("%w: signature", base)
	}
	return parts, nil
}

func decodeSegment(seg string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (g *GoogleVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if k, ok := g.keys[kid]; ok && g.now().Before(g.expires) {
		return k, nil
	}
	// Unknown kid or stale cache: Google may have rotated keys. Refetch.
	if err := g.refresh(ctx); err != nil {
		return nil, err
	}
	k, ok := g.keys[kid]
	if !ok {
		return nil, fmt.Errorf("%w: unknown key id", errGoogleToken)
	}
	return k, nil
}

func (g *GoogleVerifier) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.certsURL, nil)
	if err != nil {
		return err
	}
	res, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch Google keys: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch Google keys: status %d", res.StatusCode)
	}
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&set); err != nil {
		return fmt.Errorf("decode Google keys: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		nb, err1 := base64.RawURLEncoding.DecodeString(k.N)
		eb, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(eb) > 4 {
			continue
		}
		e := 0
		for _, b := range eb {
			e = e<<8 | int(b)
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
	}
	if len(keys) == 0 {
		return errors.New("Google key set is empty")
	}
	g.keys = keys
	g.expires = g.now().Add(cacheMaxAge(res.Header.Get("Cache-Control")))
	return nil
}

// cacheMaxAge reads max-age, clamped to [5 min, 24 h]; default 1 h.
func cacheMaxAge(cc string) time.Duration {
	d := time.Hour
	for _, part := range strings.Split(cc, ",") {
		var secs int
		if _, err := fmt.Sscanf(strings.TrimSpace(part), "max-age=%d", &secs); err == nil {
			d = time.Duration(secs) * time.Second
		}
	}
	return min(max(d, 5*time.Minute), 24*time.Hour)
}
