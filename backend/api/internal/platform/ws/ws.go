// Package ws is a small WebSocket (RFC 6455) implementation: the server
// side for /v1/ws and a client used by tests. It supports text and binary
// messages, fragmentation, ping/pong and the closing handshake; it does not
// support extensions (no compression), which the app does not need.
package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Opcodes.
const (
	OpContinuation = 0x0
	OpText         = 0x1
	OpBinary       = 0x2
	OpClose        = 0x8
	OpPing         = 0x9
	OpPong         = 0xA
)

// Close codes used here.
const (
	CloseNormal          = 1000
	CloseGoingAway       = 1001
	CloseProtocolError   = 1002
	CloseUnsupported     = 1003
	CloseInvalidPayload  = 1007
	ClosePolicyViolation = 1008
	CloseTooBig          = 1009
)

const acceptGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// ErrClosed is returned after the connection closed.
var ErrClosed = errors.New("ws: connection closed")

// CloseError carries the peer's close code.
type CloseError struct {
	Code   int
	Reason string
}

func (e *CloseError) Error() string {
	return fmt.Sprintf("ws: closed by peer (%d %s)", e.Code, e.Reason)
}

// Conn is one WebSocket connection. Reads must come from one goroutine;
// writes may come from several.
type Conn struct {
	nc        net.Conn
	br        *bufio.Reader
	client    bool // client frames are masked
	readLimit int64
	idle      time.Duration

	wmu     sync.Mutex
	closed  bool
	closeMu sync.Mutex
}

func acceptKey(key string) string {
	h := sha1.Sum([]byte(key + acceptGUID))
	return base64.StdEncoding.EncodeToString(h[:])
}

func headerHas(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// Upgrade turns an HTTP request into a WebSocket. On failure it has already
// written an HTTP error. readLimit caps one message (bytes).
func Upgrade(w http.ResponseWriter, r *http.Request, readLimit int64) (*Conn, error) {
	fail := func(status int, msg string) (*Conn, error) {
		w.Header().Set("Sec-WebSocket-Version", "13")
		http.Error(w, msg, status)
		return nil, errors.New("ws: " + msg)
	}
	if r.Method != http.MethodGet {
		return fail(http.StatusMethodNotAllowed, "WebSocket needs GET")
	}
	if !headerHas(r.Header, "Connection", "upgrade") || !headerHas(r.Header, "Upgrade", "websocket") {
		return fail(http.StatusUpgradeRequired, "expected a WebSocket upgrade")
	}
	if r.Header.Get("Sec-WebSocket-Version") != "13" {
		return fail(http.StatusUpgradeRequired, "unsupported WebSocket version")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if raw, err := base64.StdEncoding.DecodeString(key); err != nil || len(raw) != 16 {
		return fail(http.StatusBadRequest, "invalid Sec-WebSocket-Key")
	}
	nc, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return fail(http.StatusInternalServerError, "cannot take over the connection")
	}
	// The HTTP server's read/write timeouts no longer apply.
	_ = nc.SetDeadline(time.Time{})
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + acceptKey(key) + "\r\n\r\n"
	if _, err := brw.WriteString(resp); err != nil {
		nc.Close()
		return nil, err
	}
	if err := brw.Flush(); err != nil {
		nc.Close()
		return nil, err
	}
	return &Conn{nc: nc, br: brw.Reader, readLimit: readLimit}, nil
}

// Dial opens a client connection (used by tests and tools).
func Dial(rawURL string, header http.Header) (*Conn, error) {
	u := strings.TrimPrefix(strings.TrimPrefix(rawURL, "ws://"), "http://")
	host, path, _ := strings.Cut(u, "/")
	nc, err := net.DialTimeout("tcp", host, 5*time.Second)
	if err != nil {
		return nil, err
	}
	var k [16]byte
	_, _ = rand.Read(k[:])
	key := base64.StdEncoding.EncodeToString(k[:])
	req := "GET /" + path + " HTTP/1.1\r\nHost: " + host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Version: 13\r\n"
	for name, vals := range header {
		for _, v := range vals {
			req += name + ": " + v + "\r\n"
		}
	}
	if _, err := io.WriteString(nc, req+"\r\n"); err != nil {
		nc.Close()
		return nil, err
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		nc.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) {
		nc.Close()
		return nil, fmt.Errorf("ws: handshake failed: %s", resp.Status)
	}
	return &Conn{nc: nc, br: br, client: true, readLimit: 1 << 20}, nil
}

// SetReadDeadline bounds the next read.
func (c *Conn) SetReadDeadline(t time.Time) error { return c.nc.SetReadDeadline(t) }

// SetIdleTimeout closes reads that see no frame at all (including pongs)
// for d. Each frame received pushes the deadline back.
func (c *Conn) SetIdleTimeout(d time.Duration) {
	c.idle = d
	_ = c.nc.SetReadDeadline(time.Now().Add(d))
}

// RemoteAddr is the peer address.
func (c *Conn) RemoteAddr() net.Addr { return c.nc.RemoteAddr() }

type frame struct {
	fin     bool
	op      byte
	payload []byte
}

func (c *Conn) readFrame() (frame, error) {
	var h [2]byte
	if _, err := io.ReadFull(c.br, h[:]); err != nil {
		return frame{}, err
	}
	if c.idle > 0 {
		_ = c.nc.SetReadDeadline(time.Now().Add(c.idle))
	}
	f := frame{fin: h[0]&0x80 != 0, op: h[0] & 0x0F}
	if h[0]&0x70 != 0 {
		return f, c.protocolError(CloseProtocolError, "reserved bits set")
	}
	masked := h[1]&0x80 != 0
	if masked == c.client { // servers receive masked frames, clients unmasked
		return f, c.protocolError(CloseProtocolError, "wrong masking")
	}
	n := int64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return f, err
		}
		n = int64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return f, err
		}
		n = int64(binary.BigEndian.Uint64(b[:]))
		if n < 0 {
			return f, c.protocolError(CloseProtocolError, "bad length")
		}
	}
	if f.op >= 0x8 && (n > 125 || !f.fin) {
		return f, c.protocolError(CloseProtocolError, "bad control frame")
	}
	if n > c.readLimit {
		return f, c.protocolError(CloseTooBig, "message too big")
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, mask[:]); err != nil {
			return f, err
		}
	}
	f.payload = make([]byte, n)
	if _, err := io.ReadFull(c.br, f.payload); err != nil {
		return f, err
	}
	if masked {
		for i := range f.payload {
			f.payload[i] ^= mask[i%4]
		}
	}
	return f, nil
}

func (c *Conn) protocolError(code int, msg string) error {
	_ = c.Close(code, msg)
	return fmt.Errorf("ws: %s", msg)
}

// ReadMessage returns the next text or binary message, answering pings and
// handling the close handshake on the way.
func (c *Conn) ReadMessage() (int, []byte, error) {
	var op int
	var buf []byte
	for {
		f, err := c.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch f.op {
		case OpPing:
			if err := c.write(OpPong, f.payload); err != nil {
				return 0, nil, err
			}
			continue
		case OpPong:
			continue
		case OpClose:
			code, reason := CloseNormal, ""
			if len(f.payload) >= 2 {
				code = int(binary.BigEndian.Uint16(f.payload))
				reason = string(f.payload[2:])
			}
			_ = c.Close(code, "")
			return 0, nil, &CloseError{Code: code, Reason: reason}
		case OpText, OpBinary:
			if op != 0 {
				return 0, nil, c.protocolError(CloseProtocolError, "new message inside a fragmented one")
			}
			op = int(f.op)
		case OpContinuation:
			if op == 0 {
				return 0, nil, c.protocolError(CloseProtocolError, "continuation without a message")
			}
		default:
			return 0, nil, c.protocolError(CloseProtocolError, "unknown opcode")
		}
		if int64(len(buf)+len(f.payload)) > c.readLimit {
			return 0, nil, c.protocolError(CloseTooBig, "message too big")
		}
		buf = append(buf, f.payload...)
		if f.fin {
			if op == OpText && !utf8.Valid(buf) {
				return 0, nil, c.protocolError(CloseInvalidPayload, "text is not UTF-8")
			}
			return op, buf, nil
		}
	}
}

func (c *Conn) write(op byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed && op != OpClose {
		return ErrClosed
	}
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x80|op)
	maskBit := byte(0)
	if c.client {
		maskBit = 0x80
	}
	switch n := len(payload); {
	case n < 126:
		hdr = append(hdr, maskBit|byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, maskBit|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, maskBit|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	body := payload
	if c.client {
		var mask [4]byte
		_, _ = rand.Read(mask[:])
		hdr = append(hdr, mask[:]...)
		body = make([]byte, len(payload))
		for i := range payload {
			body[i] = payload[i] ^ mask[i%4]
		}
	}
	_ = c.nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.nc.Write(append(hdr, body...)); err != nil {
		return err
	}
	return nil
}

// WriteText sends a text message.
func (c *Conn) WriteText(b []byte) error { return c.write(OpText, b) }

// Ping sends a ping; the peer answers with a pong, which ReadMessage skips.
func (c *Conn) Ping() error { return c.write(OpPing, nil) }

// Close sends a close frame (once) and closes the connection.
func (c *Conn) Close(code int, reason string) error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return nil
	}
	if len(reason) > 120 {
		reason = reason[:120]
	}
	payload := binary.BigEndian.AppendUint16(nil, uint16(code))
	_ = c.write(OpClose, append(payload, reason...))
	c.wmu.Lock()
	c.closed = true
	c.wmu.Unlock()
	return c.nc.Close()
}
