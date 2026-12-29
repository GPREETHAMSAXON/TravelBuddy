// Package media stores files in S3-compatible object storage: presigned
// uploads from the app, server-side reads and writes, and image processing.
//
// The S3 client implements AWS Signature Version 4 with the standard library
// (checked against AWS's published test vectors), so it works with Amazon S3
// and with S3-compatible servers used locally, without the AWS SDK.
package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	amzDateFormat   = "20060102T150405Z"
	unsignedPayload = "UNSIGNED-PAYLOAD"
	emptySHA256     = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// S3 is a minimal S3 client for one bucket.
type S3 struct {
	// Endpoint is the base URL the API itself uses, e.g.
	// https://s3.ap-south-1.amazonaws.com or http://seaweedfs:8333.
	Endpoint string
	// PublicEndpoint is the base URL put in presigned URLs for the app. It
	// differs from Endpoint locally (the app reaches localhost, the API
	// reaches the compose hostname). Empty means Endpoint.
	PublicEndpoint string
	Region         string
	Bucket         string
	// PathStyle puts the bucket in the path (/bucket/key) instead of the
	// host name. Needed by most S3-compatible servers.
	PathStyle   bool
	Credentials CredentialsProvider
	HTTP        *http.Client
	now         func() time.Time
}

func (c *S3) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *S3) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// objectURL builds the URL of key under base.
func (c *S3) objectURL(base, key string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid S3 endpoint %q", base)
	}
	if c.PathStyle {
		u.Path = "/" + c.Bucket
		if key != "" {
			u.Path += "/" + key
		}
	} else {
		u.Host = c.Bucket + "." + u.Host
		u.Path = "/" + key
	}
	return u, nil
}

// PresignedRequest is what the app needs to upload or download directly.
type PresignedRequest struct {
	Method    string
	URL       string
	Headers   map[string]string // headers the app must send exactly
	ExpiresAt time.Time
}

// PresignPut returns a URL the app can PUT exactly size bytes of
// contentType to. Content-Length and Content-Type are signed, so a larger
// file or another type is rejected by S3.
func (c *S3) PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (PresignedRequest, error) {
	headers := map[string]string{"Content-Type": contentType, "Content-Length": strconv.FormatInt(size, 10)}
	return c.presign(ctx, http.MethodPut, key, headers, ttl)
}

// PresignGet returns a URL that downloads key until it expires.
func (c *S3) PresignGet(ctx context.Context, key string, ttl time.Duration) (PresignedRequest, error) {
	return c.presign(ctx, http.MethodGet, key, nil, ttl)
}

func (c *S3) presign(ctx context.Context, method, key string, headers map[string]string, ttl time.Duration) (PresignedRequest, error) {
	if ttl <= 0 || ttl > 7*24*time.Hour {
		return PresignedRequest{}, errors.New("presign ttl must be between 0 and 7 days")
	}
	creds, err := c.Credentials.Retrieve(ctx)
	if err != nil {
		return PresignedRequest{}, err
	}
	base := c.PublicEndpoint
	if base == "" {
		base = c.Endpoint
	}
	u, err := c.objectURL(base, key)
	if err != nil {
		return PresignedRequest{}, err
	}
	now := c.clock().UTC()
	s := signer{creds: creds, region: c.Region, service: "s3", now: now}

	signed := map[string]string{"host": u.Host}
	for k, v := range headers {
		signed[strings.ToLower(k)] = v
	}
	q := url.Values{}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", creds.AccessKeyID+"/"+s.scope())
	q.Set("X-Amz-Date", now.Format(amzDateFormat))
	q.Set("X-Amz-Expires", strconv.Itoa(int(ttl.Seconds())))
	q.Set("X-Amz-SignedHeaders", signedHeaderList(signed))
	if creds.SessionToken != "" {
		q.Set("X-Amz-Security-Token", creds.SessionToken)
	}
	sig := s.signature(method, u.EscapedPath(), q, signed, unsignedPayload)
	u.RawQuery = canonicalQuery(q) + "&X-Amz-Signature=" + sig
	return PresignedRequest{Method: method, URL: u.String(), Headers: headers, ExpiresAt: now.Add(ttl)}, nil
}

// ErrNotFound means the object does not exist.
var ErrNotFound = errors.New("object not found")

// ErrTooLarge means the object exceeds the caller's limit.
var ErrTooLarge = errors.New("object too large")

// Get downloads key, refusing objects over maxBytes.
func (c *S3) Get(ctx context.Context, key string, maxBytes int64) ([]byte, string, error) {
	res, err := c.do(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, "", ErrNotFound
	}
	if res.StatusCode != http.StatusOK {
		return nil, "", s3Error(res)
	}
	if res.ContentLength > maxBytes {
		return nil, "", ErrTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(b)) > maxBytes {
		return nil, "", ErrTooLarge
	}
	return b, res.Header.Get("Content-Type"), nil
}

// GetPrefix downloads the first n bytes of key (a Range request), for
// checking what kind of file was uploaded without fetching all of it.
func (c *S3) GetPrefix(ctx context.Context, key string, n int) ([]byte, error) {
	res, err := c.do(ctx, http.MethodGet, key, nil, map[string]string{"Range": "bytes=0-" + strconv.Itoa(n-1)})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		return nil, s3Error(res)
	}
	return io.ReadAll(io.LimitReader(res.Body, int64(n)))
}

// Put uploads body to key.
func (c *S3) Put(ctx context.Context, key string, body []byte, contentType, cacheControl string) error {
	h := map[string]string{"Content-Type": contentType}
	if cacheControl != "" {
		h["Cache-Control"] = cacheControl
	}
	res, err := c.do(ctx, http.MethodPut, key, body, h)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return s3Error(res)
	}
	return nil
}

// Delete removes key. Deleting a missing key succeeds.
func (c *S3) Delete(ctx context.Context, key string) error {
	res, err := c.do(ctx, http.MethodDelete, key, nil, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent && res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotFound {
		return s3Error(res)
	}
	return nil
}

// EnsureBucket creates the bucket if it does not exist. Used only for local
// development; in AWS the bucket is created by Terraform.
func (c *S3) EnsureBucket(ctx context.Context) error {
	res, err := c.do(ctx, http.MethodPut, "", nil, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusConflict {
		return nil // created, or already ours
	}
	return s3Error(res)
}

func (c *S3) do(ctx context.Context, method, key string, body []byte, headers map[string]string) (*http.Response, error) {
	creds, err := c.Credentials.Retrieve(ctx)
	if err != nil {
		return nil, err
	}
	u, err := c.objectURL(c.Endpoint, key)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	payloadHash := emptySHA256
	if len(body) > 0 {
		sum := sha256.Sum256(body)
		payloadHash = hex.EncodeToString(sum[:])
	}
	now := c.clock().UTC()
	signed := map[string]string{
		"host":                 u.Host,
		"x-amz-date":           now.Format(amzDateFormat),
		"x-amz-content-sha256": payloadHash,
	}
	if creds.SessionToken != "" {
		signed["x-amz-security-token"] = creds.SessionToken
	}
	for k, v := range headers {
		signed[strings.ToLower(k)] = v
	}
	s := signer{creds: creds, region: c.Region, service: "s3", now: now}
	sig := s.signature(method, u.EscapedPath(), url.Values{}, signed, payloadHash)
	for k, v := range signed {
		if k != "host" {
			req.Header.Set(k, v)
		}
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		creds.AccessKeyID, s.scope(), signedHeaderList(signed), sig))
	return c.client().Do(req)
}

func s3Error(res *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
	return fmt.Errorf("s3 %s: status %d: %s", res.Request.Method, res.StatusCode, strings.TrimSpace(string(b)))
}

// --- Signature Version 4 ------------------------------------------------------

type signer struct {
	creds   Credentials
	region  string
	service string
	now     time.Time
}

func (s signer) scope() string {
	return s.now.Format("20060102") + "/" + s.region + "/" + s.service + "/aws4_request"
}

// signature computes the SigV4 signature for a request.
func (s signer) signature(method, escapedPath string, query url.Values, headers map[string]string, payloadHash string) string {
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	var ch strings.Builder
	for _, k := range names {
		ch.WriteString(k + ":" + strings.Join(strings.Fields(headers[k]), " ") + "\n")
	}
	canonical := strings.Join([]string{
		method,
		canonicalPath(escapedPath),
		canonicalQuery(query),
		ch.String(),
		strings.Join(names, ";"),
		payloadHash,
	}, "\n")
	h := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + s.now.Format(amzDateFormat) + "\n" + s.scope() + "\n" + hex.EncodeToString(h[:])

	k := hmacSHA256([]byte("AWS4"+s.creds.SecretAccessKey), s.now.Format("20060102"))
	k = hmacSHA256(k, s.region)
	k = hmacSHA256(k, s.service)
	k = hmacSHA256(k, "aws4_request")
	return hex.EncodeToString(hmacSHA256(k, toSign))
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

func signedHeaderList(h map[string]string) string {
	names := make([]string, 0, len(h))
	for k := range h {
		names = append(names, k)
	}
	sort.Strings(names)
	return strings.Join(names, ";")
}

// canonicalPath re-encodes a path with SigV4 rules: every byte except
// unreserved characters and "/" is percent-encoded, exactly once.
func canonicalPath(escaped string) string {
	raw, err := url.PathUnescape(escaped)
	if err != nil {
		raw = escaped
	}
	if raw == "" {
		return "/"
	}
	return uriEncode(raw, false)
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, uriEncode(k, true)+"="+uriEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}

func uriEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
