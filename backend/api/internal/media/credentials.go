package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"
)

// Credentials are AWS access keys, optionally temporary.
type Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	Expires         time.Time // zero for long-lived keys
}

// CredentialsProvider returns current credentials.
type CredentialsProvider interface {
	Retrieve(ctx context.Context) (Credentials, error)
}

// StaticCredentials always returns the same keys (local development).
type StaticCredentials Credentials

// Retrieve implements CredentialsProvider.
func (s StaticCredentials) Retrieve(context.Context) (Credentials, error) {
	if s.AccessKeyID == "" || s.SecretAccessKey == "" {
		return Credentials{}, errors.New("S3 access key and secret are empty")
	}
	return Credentials(s), nil
}

// ContainerCredentials fetches the ECS task role's temporary credentials
// from the container credentials endpoint and refreshes them before they
// expire. This is how the API gets S3 access in AWS with no stored keys.
type ContainerCredentials struct {
	URL       string // http://169.254.170.2$AWS_CONTAINER_CREDENTIALS_RELATIVE_URI
	AuthToken string // AWS_CONTAINER_AUTHORIZATION_TOKEN, when set
	HTTP      *http.Client
	now       func() time.Time

	mu     sync.Mutex
	cached Credentials
}

// Retrieve implements CredentialsProvider.
func (c *ContainerCredentials) Retrieve(ctx context.Context) (Credentials, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	if c.cached.AccessKeyID != "" && now().Before(c.cached.Expires.Add(-5*time.Minute)) {
		return c.cached, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return Credentials{}, err
	}
	if c.AuthToken != "" {
		req.Header.Set("Authorization", c.AuthToken)
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return Credentials{}, fmt.Errorf("container credentials: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Credentials{}, fmt.Errorf("container credentials: status %d", res.StatusCode)
	}
	var body struct {
		AccessKeyID     string    `json:"AccessKeyId"`
		SecretAccessKey string    `json:"SecretAccessKey"`
		Token           string    `json:"Token"`
		Expiration      time.Time `json:"Expiration"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return Credentials{}, fmt.Errorf("container credentials: %w", err)
	}
	if body.AccessKeyID == "" || body.SecretAccessKey == "" {
		return Credentials{}, errors.New("container credentials: empty keys")
	}
	c.cached = Credentials{body.AccessKeyID, body.SecretAccessKey, body.Token, body.Expiration}
	return c.cached, nil
}

// CredentialsFromEnv picks static keys when S3_ACCESS_KEY_ID is set
// (local), otherwise the ECS container endpoint (AWS).
func CredentialsFromEnv(accessKey, secret string) (CredentialsProvider, error) {
	if accessKey != "" {
		return StaticCredentials{AccessKeyID: accessKey, SecretAccessKey: secret}, nil
	}
	if rel := os.Getenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"); rel != "" {
		return &ContainerCredentials{URL: "http://169.254.170.2" + rel}, nil
	}
	if full := os.Getenv("AWS_CONTAINER_CREDENTIALS_FULL_URI"); full != "" {
		return &ContainerCredentials{URL: full, AuthToken: os.Getenv("AWS_CONTAINER_AUTHORIZATION_TOKEN")}, nil
	}
	return nil, errors.New("no S3 credentials: set S3_ACCESS_KEY_ID/S3_SECRET_ACCESS_KEY or run with an ECS task role")
}
