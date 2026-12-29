package pubsub

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReadReply(t *testing.T) {
	in := "+OK\r\n-ERR bad\r\n:42\r\n$5\r\nhello\r\n$-1\r\n*3\r\n$7\r\nmessage\r\n$2\r\nrt\r\n$3\r\nabc\r\n"
	r := bufio.NewReader(strings.NewReader(in))
	if v, _ := readReply(r); v != "OK" {
		t.Fatal(v)
	}
	if _, err := readReply(r); err == nil || err.Error() != "valkey: ERR bad" {
		t.Fatal(err)
	}
	if v, _ := readReply(r); v != int64(42) {
		t.Fatal(v)
	}
	if v, _ := readReply(r); string(v.([]byte)) != "hello" {
		t.Fatal(v)
	}
	if v, _ := readReply(r); v != nil {
		t.Fatal(v)
	}
	arr, _ := readReply(r)
	if a := arr.([]any); string(a[2].([]byte)) != "abc" {
		t.Fatal(a)
	}
}

func TestParseURL(t *testing.T) {
	v, err := NewValkey("rediss://user:pw@cache.example.com/2", nil)
	if err != nil || v.addr != "cache.example.com:6379" || v.tls == nil || v.username != "user" || v.password != "pw" || v.db != 2 {
		t.Fatalf("%+v %v", v, err)
	}
	v, _ = NewValkey("redis://:secret@localhost:6380", nil)
	if v.password != "secret" || v.username != "" || v.tls != nil {
		t.Fatalf("%+v", v)
	}
	for _, bad := range []string{"http://x", "redis://", "redis://h/x"} {
		if _, err := NewValkey(bad, nil); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func roundTrip(t *testing.T, a, b Bus) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan string, 4)
	b.Subscribe(ctx, "rt-test", func(m []byte) { got <- string(m) })
	deadline := time.After(5 * time.Second)
	for {
		// Retry until the subscription is live.
		if err := a.Publish(ctx, "rt-test", []byte("hello\r\n*binary-safe ✓")); err != nil {
			t.Fatal(err)
		}
		select {
		case m := <-got:
			if m != "hello\r\n*binary-safe ✓" {
				t.Fatalf("got %q", m)
			}
			return
		case <-time.After(100 * time.Millisecond):
		case <-deadline:
			t.Fatal("no message")
		}
	}
}

func TestLocal(t *testing.T) {
	l := NewLocal()
	roundTrip(t, l, l)
}

// TestValkey runs against a real server when TEST_VALKEY_URL is set:
// two separate clients, like two API instances.
func TestValkey(t *testing.T) {
	u := os.Getenv("TEST_VALKEY_URL")
	if u == "" {
		t.Skip("TEST_VALKEY_URL not set")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := NewValkey(u, log)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewValkey(u, log)
	if err := a.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	roundTrip(t, a, b)
}
