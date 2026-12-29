package realtime

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/pubsub"
	"travelbuddy/api/internal/platform/ws"
)

func setup(t *testing.T) (*Hub, *auth.Signer, string) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	signer := auth.NewSigner("k1", priv, "iss", "aud", time.Minute)
	verifier := auth.NewVerifier(map[string]ed25519.PublicKey{"k1": pub}, "iss", "aud")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := NewHub(ctx, pubsub.NewLocal(), verifier, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rt := httpx.NewRouter()
	h.Register(rt)
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	return h, signer, "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/ws"
}

func token(t *testing.T, s *auth.Signer, user string) string {
	tok, _, err := s.Sign(user, "sess", []string{"traveller"})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func read(t *testing.T, c *ws.Conn) map[string]any {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := c.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(msg, &m)
	return m
}

func connect(t *testing.T, url, tok string, viaHeader bool) *ws.Conn {
	t.Helper()
	var hdr http.Header
	if viaHeader {
		hdr = http.Header{"Authorization": {"Bearer " + tok}}
	}
	c, err := ws.Dial(url, hdr)
	if err != nil {
		t.Fatal(err)
	}
	if !viaHeader {
		_ = c.WriteText([]byte(`{"type":"auth","token":"` + tok + `"}`))
	}
	if m := read(t, c); m["type"] != "ready" {
		t.Fatalf("got %v", m)
	}
	t.Cleanup(func() { c.Close(ws.CloseNormal, "") })
	return c
}

func TestDeliveryToTheRightUser(t *testing.T) {
	h, s, url := setup(t)
	alice1 := connect(t, url, token(t, s, "alice"), false)
	alice2 := connect(t, url, token(t, s, "alice"), true) // a second device
	bob := connect(t, url, token(t, s, "bob"), false)
	waitFor(t, func() bool { return h.Connected("alice") == 2 && h.Connected("bob") == 1 })

	_ = h.Publish(context.Background(), Event{To: []string{"alice"}, Type: "booking.updated", Data: map[string]string{"id": "b1"}})
	for _, c := range []*ws.Conn{alice1, alice2} {
		if m := read(t, c); m["type"] != "booking.updated" || m["data"].(map[string]any)["id"] != "b1" {
			t.Fatalf("got %v", m)
		}
	}
	// Bob gets nothing but his own pong.
	_ = bob.WriteText([]byte(`{"type":"ping"}`))
	if m := read(t, bob); m["type"] != "pong" {
		t.Fatalf("bob got %v", m)
	}
}

func TestRejectsBadTokens(t *testing.T) {
	_, s, url := setup(t)
	for _, tok := range []string{"nonsense", token(t, s, "x") + "tampered"} {
		c, err := ws.Dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.WriteText([]byte(`{"type":"auth","token":"` + tok + `"}`))
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, _, err = c.ReadMessage()
		var ce *ws.CloseError
		if !errors.As(err, &ce) || ce.Code != closeAuthFailed {
			t.Fatalf("want 4001, got %v", err)
		}
	}
	// A refreshed token for another user is refused too.
	c := connect(t, url, token(t, s, "carol"), false)
	_ = c.WriteText([]byte(`{"type":"auth","token":"` + token(t, s, "mallory") + `"}`))
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err := c.ReadMessage()
	var ce *ws.CloseError
	if !errors.As(err, &ce) || ce.Code != closeAuthFailed {
		t.Fatalf("want 4001, got %v", err)
	}
}

func TestConnectionLimit(t *testing.T) {
	_, s, url := setup(t)
	for range maxPerUser {
		connect(t, url, token(t, s, "dave"), true)
	}
	c, err := ws.Dial(url, http.Header{"Authorization": {"Bearer " + token(t, s, "dave")}})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err = c.ReadMessage()
	var ce *ws.CloseError
	if !errors.As(err, &ce) || ce.Code != closeTooMany {
		t.Fatalf("want 4003, got %v", err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

// TestAcrossInstances: a phone on instance B hears an event published on
// instance A, through Valkey (set TEST_VALKEY_URL).
func TestAcrossInstances(t *testing.T) {
	u := os.Getenv("TEST_VALKEY_URL")
	if u == "" {
		t.Skip("TEST_VALKEY_URL not set")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pub, priv, _ := ed25519.GenerateKey(nil)
	signer := auth.NewSigner("k1", priv, "iss", "aud", time.Minute)
	verifier := auth.NewVerifier(map[string]ed25519.PublicKey{"k1": pub}, "iss", "aud")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	instance := func() (*Hub, string) {
		bus, err := pubsub.NewValkey(u, log)
		if err != nil {
			t.Fatal(err)
		}
		h := NewHub(ctx, bus, verifier, log)
		rt := httpx.NewRouter()
		h.Register(rt)
		srv := httptest.NewServer(rt)
		t.Cleanup(srv.Close)
		return h, "ws" + strings.TrimPrefix(srv.URL, "http") + "/v1/ws"
	}
	a, _ := instance()
	b, urlB := instance()
	phone := connect(t, urlB, token(t, signer, "erin"), true)
	waitFor(t, func() bool { return b.Connected("erin") == 1 })
	deadline := time.Now().Add(5 * time.Second)
	for {
		_ = a.Publish(ctx, Event{To: []string{"erin"}, Type: "booking.updated", Data: map[string]string{"status": "confirmed"}})
		_ = phone.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		_, msg, err := phone.ReadMessage()
		if err == nil && strings.Contains(string(msg), "confirmed") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("event did not cross instances")
		}
	}
}
