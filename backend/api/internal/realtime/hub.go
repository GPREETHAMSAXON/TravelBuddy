// Package realtime pushes live events to the app over one WebSocket per
// device at /v1/ws.
//
// Protocol (JSON text messages):
//
//	app -> server  {"type":"auth","token":"<access token>"}   first message, and again before the token expires
//	server -> app  {"type":"ready","userId":"..."}
//	server -> app  {"type":"booking.updated","data":{...}}    and chat.message, notification
//	app -> server  {"type":"ping"}  ->  server -> app {"type":"pong"}
//
// Events are hints: after a reconnect the app refetches what it shows, so
// an event missed while offline is never lost data.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"travelbuddy/api/internal/platform/auth"
	"travelbuddy/api/internal/platform/httpx"
	"travelbuddy/api/internal/platform/pubsub"
	"travelbuddy/api/internal/platform/ws"
)

const (
	channel          = "tb:realtime"
	authTimeout      = 10 * time.Second
	pingEvery        = 25 * time.Second
	idleTimeout      = 70 * time.Second // the app or our pings keep it alive
	tokenGrace       = time.Minute      // after expiry, before we hang up
	maxPerUser       = 5
	sendBuffer       = 64
	closeAuthFailed  = 4001
	closeTokenExpiry = 4002
	closeTooMany     = 4003
)

// Event is one message to some users.
type Event struct {
	To   []string `json:"to"`
	Type string   `json:"type"`
	Data any      `json:"data"`
}

type wire struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

type client struct {
	userID string
	conn   *ws.Conn
	send   chan []byte
	done   chan struct{}
	once   sync.Once
}

func (c *client) close(code int, reason string) {
	c.once.Do(func() {
		close(c.done)
		_ = c.conn.Close(code, reason)
	})
}

// Hub tracks this instance's connections and relays events from the bus.
type Hub struct {
	bus      pubsub.Bus
	verifier *auth.Verifier
	log      *slog.Logger
	now      func() time.Time

	mu      sync.RWMutex
	clients map[string]map[*client]struct{}
	ctx     context.Context
}

// NewHub starts relaying bus events until ctx ends, then closes every
// connection.
func NewHub(ctx context.Context, bus pubsub.Bus, v *auth.Verifier, log *slog.Logger) *Hub {
	h := &Hub{bus: bus, verifier: v, log: log, now: time.Now, clients: map[string]map[*client]struct{}{}, ctx: ctx}
	bus.Subscribe(ctx, channel, h.deliver)
	context.AfterFunc(ctx, func() {
		h.mu.RLock()
		defer h.mu.RUnlock()
		for _, set := range h.clients {
			for c := range set {
				go c.close(ws.CloseGoingAway, "server restarting")
			}
		}
	})
	return h
}

// Publish sends an event to every connected device of the recipients, on
// any instance.
func (h *Hub) Publish(ctx context.Context, e Event) error {
	if len(e.To) == 0 {
		return nil
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return h.bus.Publish(ctx, channel, b)
}

// Connected reports how many devices a user has connected to this instance.
func (h *Hub) Connected(userID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[userID])
}

func (h *Hub) deliver(raw []byte) {
	var e struct {
		To   []string        `json:"to"`
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return
	}
	msg, _ := json.Marshal(wire{Type: e.Type, Data: e.Data})
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, uid := range e.To {
		for c := range h.clients[uid] {
			select {
			case c.send <- msg:
			default:
				// A device that cannot keep up is dropped; it will reconnect
				// and refetch.
				go c.close(ws.ClosePolicyViolation, "too slow")
			}
		}
	}
}

func (h *Hub) add(c *client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.clients[c.userID]
	if len(set) >= maxPerUser {
		return false
	}
	if set == nil {
		set = map[*client]struct{}{}
		h.clients[c.userID] = set
	}
	set[c] = struct{}{}
	return true
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if set := h.clients[c.userID]; set != nil {
		delete(set, c)
		if len(set) == 0 {
			delete(h.clients, c.userID)
		}
	}
}

// Register adds GET /v1/ws.
func (h *Hub) Register(rt *httpx.Router) {
	rt.HandleFunc(http.MethodGet, "/v1/ws", h.serve)
}

func (h *Hub) verify(token string) (auth.Claims, bool) {
	c, err := h.verifier.Verify(token)
	return c, err == nil
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	conn, err := ws.Upgrade(w, r, 16<<10)
	if err != nil {
		return
	}
	// Authenticate: an Authorization header, or the first message.
	var claims auth.Claims
	ok := false
	if tok, has := bearerToken(r); has {
		claims, ok = h.verify(tok)
	} else {
		_ = conn.SetReadDeadline(h.now().Add(authTimeout))
		if op, msg, err := conn.ReadMessage(); err == nil && op == ws.OpText {
			var m struct{ Type, Token string }
			if json.Unmarshal(msg, &m) == nil && m.Type == "auth" {
				claims, ok = h.verify(m.Token)
			}
		}
	}
	if !ok {
		_ = conn.Close(closeAuthFailed, "authentication failed")
		return
	}
	c := &client{userID: claims.Subject, conn: conn, send: make(chan []byte, sendBuffer), done: make(chan struct{})}
	if !h.add(c) {
		_ = conn.Close(closeTooMany, "too many connections")
		return
	}
	defer h.remove(c)
	ready, _ := json.Marshal(map[string]string{"type": "ready", "userId": c.userID})
	c.send <- ready

	var mu sync.Mutex
	expires := time.Unix(claims.ExpiresAt, 0)
	go h.writer(c, func() time.Time { mu.Lock(); defer mu.Unlock(); return expires })

	conn.SetIdleTimeout(idleTimeout)
	for {
		op, msg, err := conn.ReadMessage()
		if err != nil {
			c.close(ws.CloseNormal, "")
			return
		}
		if op != ws.OpText {
			continue
		}
		var m struct{ Type, Token string }
		if json.Unmarshal(msg, &m) != nil {
			continue
		}
		switch m.Type {
		case "ping":
			select {
			case c.send <- []byte(`{"type":"pong"}`):
			default:
			}
		case "auth": // a refreshed token keeps the connection open
			nc, ok := h.verify(m.Token)
			if !ok || nc.Subject != c.userID {
				c.close(closeAuthFailed, "authentication failed")
				return
			}
			mu.Lock()
			expires = time.Unix(nc.ExpiresAt, 0)
			mu.Unlock()
		}
	}
}

func (h *Hub) writer(c *client, expires func() time.Time) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.send:
			if err := c.conn.WriteText(msg); err != nil {
				c.close(ws.CloseGoingAway, "")
				return
			}
		case <-ping.C:
			if h.now().After(expires().Add(tokenGrace)) {
				c.close(closeTokenExpiry, "token expired; reconnect")
				return
			}
			if err := c.conn.Ping(); err != nil {
				c.close(ws.CloseGoingAway, "")
				return
			}
		}
	}
}

func bearerToken(r *http.Request) (string, bool) {
	const p = "Bearer "
	v := r.Header.Get("Authorization")
	if len(v) > len(p) && (v[:len(p)] == p || v[:len(p)] == "bearer ") {
		return v[len(p):], true
	}
	return "", false
}
