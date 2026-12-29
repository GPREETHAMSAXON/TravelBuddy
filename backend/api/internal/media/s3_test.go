package media

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Test vectors from the Amazon S3 documentation, "Signature Version 4:
// examples" (examplebucket, 24 May 2013, us-east-1).
var exampleCreds = Credentials{
	AccessKeyID:     "AKIAIOSFODNN7EXAMPLE",
	SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
}

var exampleTime = time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)

func TestSigV4HeaderSigningMatchesAWSExample(t *testing.T) {
	s := signer{creds: exampleCreds, region: "us-east-1", service: "s3", now: exampleTime}
	sig := s.signature("GET", "/test.txt", url.Values{}, map[string]string{
		"host":                 "examplebucket.s3.amazonaws.com",
		"range":                "bytes=0-9",
		"x-amz-content-sha256": emptySHA256,
		"x-amz-date":           "20130524T000000Z",
	}, emptySHA256)
	if want := "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"; sig != want {
		t.Fatalf("signature = %s, want %s", sig, want)
	}
}

func TestSigV4PresignMatchesAWSExample(t *testing.T) {
	c := &S3{
		Endpoint: "https://s3.amazonaws.com", Region: "us-east-1", Bucket: "examplebucket",
		Credentials: StaticCredentials(exampleCreds), now: func() time.Time { return exampleTime },
	}
	p, err := c.PresignGet(context.Background(), "test.txt", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want := "https://examplebucket.s3.amazonaws.com/test.txt?X-Amz-Algorithm=AWS4-HMAC-SHA256" +
		"&X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request" +
		"&X-Amz-Date=20130524T000000Z&X-Amz-Expires=86400&X-Amz-SignedHeaders=host" +
		"&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if p.URL != want {
		t.Fatalf("presigned URL\n got  %s\n want %s", p.URL, want)
	}
}

func TestPresignPutSignsLengthAndType(t *testing.T) {
	c := &S3{
		Endpoint: "http://seaweedfs:8333", PublicEndpoint: "http://localhost:8333", PathStyle: true,
		Region: "ap-south-1", Bucket: "media", Credentials: StaticCredentials(exampleCreds),
	}
	p, err := c.PresignPut(context.Background(), "uploads/u1/abc", "image/jpeg", 12345, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(p.URL)
	if u.Host != "localhost:8333" || u.Path != "/media/uploads/u1/abc" {
		t.Fatalf("url = %s", p.URL)
	}
	if got := u.Query().Get("X-Amz-SignedHeaders"); got != "content-length;content-type;host" {
		t.Fatalf("signed headers = %s", got)
	}
	if p.Headers["Content-Length"] != "12345" || p.Headers["Content-Type"] != "image/jpeg" {
		t.Fatalf("headers = %v", p.Headers)
	}
	if _, err := c.PresignGet(context.Background(), "k", 8*24*time.Hour); err == nil {
		t.Fatal("ttl over 7 days accepted")
	}
}

func TestURIEncoding(t *testing.T) {
	if got := uriEncode("a b/c~d+e", false); got != "a%20b/c~d%2Be" {
		t.Fatalf("got %s", got)
	}
	if got := uriEncode("a/b", true); got != "a%2Fb" {
		t.Fatalf("got %s", got)
	}
	if got := canonicalPath("/photos/my%20cat.jpg"); got != "/photos/my%20cat.jpg" {
		t.Fatalf("got %s", got)
	}
}

func TestContainerCredentialsCacheAndRefresh(t *testing.T) {
	calls := 0
	expiry := time.Now().Add(time.Hour)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"AccessKeyId": "ASIA" + strings.Repeat("X", calls), "SecretAccessKey": "s", "Token": "t", "Expiration": expiry,
		})
	}))
	defer srv.Close()

	now := time.Now()
	c := &ContainerCredentials{URL: srv.URL, AuthToken: "tok", now: func() time.Time { return now }}
	a, err := c.Retrieve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := c.Retrieve(context.Background())
	if calls != 1 || a.AccessKeyID != b.AccessKeyID || a.SessionToken != "t" {
		t.Fatalf("cache not used: calls=%d", calls)
	}
	now = expiry.Add(-time.Minute) // inside the 5-minute refresh window
	if c2, _ := c.Retrieve(context.Background()); calls != 2 || c2.AccessKeyID == a.AccessKeyID {
		t.Fatalf("not refreshed: calls=%d", calls)
	}
}

func TestBucketURL(t *testing.T) {
	c := &S3{Endpoint: "http://seaweedfs:8333", PathStyle: true, Bucket: "media"}
	u, _ := c.objectURL(c.Endpoint, "")
	if u.String() != "http://seaweedfs:8333/media" {
		t.Fatalf("got %s", u)
	}
	c.PathStyle = false
	c.Endpoint = "https://s3.ap-south-1.amazonaws.com"
	u, _ = c.objectURL(c.Endpoint, "a/b.jpg")
	if u.String() != "https://media.s3.ap-south-1.amazonaws.com/a/b.jpg" {
		t.Fatalf("got %s", u)
	}
}
