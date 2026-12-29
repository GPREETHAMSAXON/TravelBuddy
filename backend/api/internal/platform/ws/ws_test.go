package ws

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func echoServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, 1<<17)
		if err != nil {
			return
		}
		for {
			op, msg, err := c.ReadMessage()
			if err != nil {
				return
			}
			if op == OpText {
				_ = c.WriteText(msg)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestEcho(t *testing.T) {
	srv := echoServer(t)
	c, err := Dial(strings.Replace(srv.URL, "http", "ws", 1)+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(CloseNormal, "")
	for _, size := range []int{0, 5, 125, 126, 65535, 65536, 100000} {
		msg := bytes.Repeat([]byte("ä"), size/2)
		if err := c.Ping(); err != nil {
			t.Fatal(err)
		}
		if err := c.WriteText(msg); err != nil {
			t.Fatal(err)
		}
		op, got, err := c.ReadMessage()
		if err != nil || op != OpText || !bytes.Equal(got, msg) {
			t.Fatalf("size %d: op=%d len=%d err=%v", size, op, len(got), err)
		}
	}
}

func TestLimitsAndClose(t *testing.T) {
	srv := echoServer(t)
	c, err := Dial(strings.Replace(srv.URL, "http", "ws", 1)+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Over the server's 128 KiB limit: it closes with 1009.
	_ = c.WriteText(bytes.Repeat([]byte("x"), 1<<17+1))
	_, _, err = c.ReadMessage()
	var ce *CloseError
	if !errors.As(err, &ce) || ce.Code != CloseTooBig {
		t.Fatalf("want close 1009, got %v", err)
	}
}

func TestRejectsPlainHTTP(t *testing.T) {
	srv := echoServer(t)
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("status %d", res.StatusCode)
	}
}

func TestAcceptKey(t *testing.T) {
	// The example from RFC 6455 section 1.3.
	if got := acceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("got %s", got)
	}
}
