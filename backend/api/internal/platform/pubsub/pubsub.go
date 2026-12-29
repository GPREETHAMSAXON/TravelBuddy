// Package pubsub fans real-time events out across API instances. With one
// instance (local, tests) Local is enough; in AWS every instance publishes
// to and subscribes from Valkey, so a phone connected to instance A hears
// about a booking accepted on instance B.
package pubsub

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bus publishes messages and delivers them to subscribers of a channel.
type Bus interface {
	Publish(ctx context.Context, channel string, msg []byte) error
	// Subscribe calls fn for every message until ctx ends. It returns at once.
	Subscribe(ctx context.Context, channel string, fn func([]byte))
}

// --- in-process ------------------------------------------------------------------

// Local is a Bus inside one process.
type Local struct {
	mu   sync.RWMutex
	subs map[string][]chan []byte
}

// NewLocal returns an in-process bus.
func NewLocal() *Local { return &Local{subs: map[string][]chan []byte{}} }

// Publish delivers to current subscribers; a slow subscriber drops messages
// rather than blocking the publisher.
func (l *Local) Publish(_ context.Context, channel string, msg []byte) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, ch := range l.subs[channel] {
		select {
		case ch <- msg:
		default:
		}
	}
	return nil
}

// Subscribe implements Bus.
func (l *Local) Subscribe(ctx context.Context, channel string, fn func([]byte)) {
	ch := make(chan []byte, 1024)
	l.mu.Lock()
	l.subs[channel] = append(l.subs[channel], ch)
	l.mu.Unlock()
	go func() {
		defer func() {
			l.mu.Lock()
			list := l.subs[channel]
			for i, c := range list {
				if c == ch {
					l.subs[channel] = append(list[:i], list[i+1:]...)
					break
				}
			}
			l.mu.Unlock()
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-ch:
				fn(m)
			}
		}
	}()
}

// --- Valkey ------------------------------------------------------------------------

// Valkey speaks the Redis protocol (RESP2) to Valkey or Redis.
type Valkey struct {
	addr     string
	tls      *tls.Config
	username string
	password string
	db       int
	log      *slog.Logger

	mu   sync.Mutex
	conn *respConn
}

// NewValkey parses redis://[user:pass@]host:port[/db] or rediss://... (TLS).
func NewValkey(rawURL string, log *slog.Logger) (*Valkey, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Host == "" {
		return nil, errors.New("pubsub: VALKEY_URL must look like redis://host:6379 or rediss://host:6379")
	}
	v := &Valkey{addr: u.Host, log: log}
	if u.Port() == "" {
		v.addr = net.JoinHostPort(u.Hostname(), "6379")
	}
	if u.Scheme == "rediss" {
		v.tls = &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
	}
	if u.User != nil {
		v.username = u.User.Username()
		v.password, _ = u.User.Password()
		if v.password == "" { // redis://:secret@host form or redis://secret@host
			v.password, v.username = v.username, ""
		}
	}
	if p := strings.Trim(u.Path, "/"); p != "" {
		if v.db, err = strconv.Atoi(p); err != nil {
			return nil, errors.New("pubsub: VALKEY_URL database must be a number")
		}
	}
	return v, nil
}

type respConn struct {
	nc net.Conn
	r  *bufio.Reader
}

func (v *Valkey) dial(ctx context.Context) (*respConn, error) {
	d := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	var nc net.Conn
	var err error
	if v.tls != nil {
		td := tls.Dialer{NetDialer: &d, Config: v.tls}
		nc, err = td.DialContext(ctx, "tcp", v.addr)
	} else {
		nc, err = d.DialContext(ctx, "tcp", v.addr)
	}
	if err != nil {
		return nil, err
	}
	c := &respConn{nc: nc, r: bufio.NewReader(nc)}
	if v.password != "" {
		args := []string{"AUTH", v.password}
		if v.username != "" {
			args = []string{"AUTH", v.username, v.password}
		}
		if _, err := c.do(args...); err != nil {
			nc.Close()
			return nil, err
		}
	}
	if v.db != 0 {
		if _, err := c.do("SELECT", strconv.Itoa(v.db)); err != nil {
			nc.Close()
			return nil, err
		}
	}
	return c, nil
}

func (c *respConn) send(args ...string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	_ = c.nc.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := io.WriteString(c.nc, b.String())
	return err
}

func (c *respConn) do(args ...string) (any, error) {
	if err := c.send(args...); err != nil {
		return nil, err
	}
	_ = c.nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	defer c.nc.SetReadDeadline(time.Time{})
	return readReply(c.r)
}

// ServerError is an error reply.
type ServerError string

func (e ServerError) Error() string { return "valkey: " + string(e) }

// readReply parses one RESP2 value: string, int64, []byte, []any or nil.
func readReply(r *bufio.Reader) (any, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || !strings.HasSuffix(line, "\r\n") {
		return nil, errors.New("valkey: malformed reply")
	}
	kind, body := line[0], line[1:len(line)-2]
	switch kind {
	case '+':
		return body, nil
	case '-':
		return nil, ServerError(body)
	case ':':
		return strconv.ParseInt(body, 10, 64)
	case '$':
		n, err := strconv.Atoi(body)
		if err != nil || n < -1 || n > 512<<20 {
			return nil, errors.New("valkey: bad bulk length")
		}
		if n == -1 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		return buf[:n], nil
	case '*':
		n, err := strconv.Atoi(body)
		if err != nil || n < -1 || n > 1<<20 {
			return nil, errors.New("valkey: bad array length")
		}
		if n == -1 {
			return nil, nil
		}
		out := make([]any, n)
		for i := range out {
			if out[i], err = readReply(r); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("valkey: unknown reply type %q", kind)
}

// Ping checks the connection (for readiness).
func (v *Valkey) Ping(ctx context.Context) error {
	_, err := v.command(ctx, "PING")
	return err
}

func (v *Valkey) command(ctx context.Context, args ...string) (any, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if v.conn == nil {
			c, err := v.dial(ctx)
			if err != nil {
				return nil, err
			}
			v.conn = c
		}
		res, err := v.conn.do(args...)
		var se ServerError
		if err == nil || errors.As(err, &se) {
			return res, err
		}
		// Broken connection: drop it and retry once on a fresh one.
		v.conn.nc.Close()
		v.conn = nil
	}
	return nil, errors.New("valkey: connection failed twice")
}

// Publish implements Bus.
func (v *Valkey) Publish(ctx context.Context, channel string, msg []byte) error {
	_, err := v.command(ctx, "PUBLISH", channel, string(msg))
	return err
}

// Subscribe implements Bus. It reconnects with backoff until ctx ends.
// Messages published while it is reconnecting are lost; the app refetches
// state when its WebSocket reconnects, so nothing is lost for good.
func (v *Valkey) Subscribe(ctx context.Context, channel string, fn func([]byte)) {
	go func() {
		backoff := 200 * time.Millisecond
		for ctx.Err() == nil {
			err := v.subscribeOnce(ctx, channel, fn, func() { backoff = 200 * time.Millisecond })
			if ctx.Err() != nil {
				return
			}
			v.log.Warn("valkey subscription lost; reconnecting", "channel", channel, "error", err, "in", backoff.String())
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 10*time.Second)
		}
	}()
}

func (v *Valkey) subscribeOnce(ctx context.Context, channel string, fn func([]byte), connected func()) error {
	c, err := v.dial(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { c.nc.Close() })
	defer stop()
	defer c.nc.Close()
	if err := c.send("SUBSCRIBE", channel); err != nil {
		return err
	}
	for {
		reply, err := readReply(c.r)
		if err != nil {
			return err
		}
		parts, ok := reply.([]any)
		if !ok || len(parts) < 3 {
			continue
		}
		kind, _ := parts[0].([]byte)
		switch string(kind) {
		case "subscribe":
			connected()
		case "message":
			if payload, ok := parts[2].([]byte); ok {
				fn(payload)
			}
		}
	}
}
