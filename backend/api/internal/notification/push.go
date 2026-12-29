package notification

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// PushMessage is a phone notification.
type PushMessage struct {
	Title string
	Body  string
	Data  map[string]string // read by the app when tapped, e.g. bookingId
}

// Push sends notifications to device tokens. It returns the tokens the
// push service says are dead (app uninstalled), so they can be forgotten.
type Push interface {
	Send(ctx context.Context, tokens []string, m PushMessage) (dead []string, err error)
}

// LogPush writes pushes to the log (local development).
type LogPush struct{ Log *slog.Logger }

// Send implements Push.
func (l LogPush) Send(_ context.Context, tokens []string, m PushMessage) ([]string, error) {
	l.Log.Info("DEV PUSH", "devices", len(tokens), "title", m.Title, "body", m.Body, "data", m.Data)
	return nil, nil
}

// FCM sends through Firebase Cloud Messaging's HTTP v1 API with a service
// account.
type FCM struct {
	projectID   string
	clientEmail string
	key         *rsa.PrivateKey
	tokenURL    string
	sendBase    string // https://fcm.googleapis.com
	client      *http.Client

	mu      sync.Mutex
	access  string
	expires time.Time
}

// NewFCM reads a Firebase service-account JSON key.
func NewFCM(credentialsJSON string) (*FCM, error) {
	var c struct {
		ProjectID   string `json:"project_id"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(credentialsJSON), &c); err != nil || c.ProjectID == "" || c.ClientEmail == "" || c.PrivateKey == "" {
		return nil, errors.New("push: FCM_CREDENTIALS_JSON must be a Firebase service-account key (project_id, client_email, private_key)")
	}
	block, _ := pem.Decode([]byte(c.PrivateKey))
	if block == nil {
		return nil, errors.New("push: service-account private_key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("push: service-account key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("push: service-account key is not RSA")
	}
	if c.TokenURI == "" {
		c.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return &FCM{projectID: c.ProjectID, clientEmail: c.ClientEmail, key: key, tokenURL: c.TokenURI,
		sendBase: "https://fcm.googleapis.com", client: &http.Client{Timeout: 10 * time.Second}}, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// accessToken trades a signed JWT for an OAuth token, cached until near
// expiry.
func (f *FCM) accessToken(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.access != "" && time.Now().Before(f.expires.Add(-5*time.Minute)) {
		return f.access, nil
	}
	now := time.Now()
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{
		"iss": f.clientEmail, "scope": "https://www.googleapis.com/auth/firebase.messaging",
		"aud": f.tokenURL, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	})
	unsigned := b64(hdr) + "." + b64(claims)
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(nil, f.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {unsigned + "." + b64(sig)}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, f.tokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var t struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&t) != nil || t.AccessToken == "" {
		return "", fmt.Errorf("push: Google token exchange failed (%s)", res.Status)
	}
	f.access, f.expires = t.AccessToken, now.Add(time.Duration(t.ExpiresIn)*time.Second)
	return f.access, nil
}

// Send implements Push: one request per device (FCM v1 has no multicast).
func (f *FCM) Send(ctx context.Context, tokens []string, m PushMessage) ([]string, error) {
	if len(tokens) == 0 {
		return nil, nil
	}
	tok, err := f.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	var dead []string
	var firstErr error
	for _, device := range tokens {
		body, _ := json.Marshal(map[string]any{"message": map[string]any{
			"token":        device,
			"notification": map[string]string{"title": m.Title, "body": m.Body},
			"data":         m.Data,
			"android":      map[string]any{"priority": "high"},
			"apns":         map[string]any{"payload": map[string]any{"aps": map[string]any{"sound": "default"}}},
		}})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
			f.sendBase+"/v1/projects/"+url.PathEscape(f.projectID)+"/messages:send", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		res, err := f.client.Do(req)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusOK:
		case res.StatusCode == http.StatusNotFound || bytes.Contains(raw, []byte("UNREGISTERED")) ||
			(res.StatusCode == http.StatusBadRequest && bytes.Contains(raw, []byte("registration token"))):
			dead = append(dead, device)
		default:
			if firstErr == nil {
				firstErr = fmt.Errorf("push: FCM answered %s", res.Status)
			}
		}
	}
	return dead, firstErr
}
