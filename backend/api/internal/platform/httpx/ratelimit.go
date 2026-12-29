package httpx

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Limiter decides whether a request identified by key may proceed. When it
// may not, retryAfter says how long the caller should wait.
//
// Phase 0 ships an in-memory implementation, which is correct for a single
// instance. Phase 1 adds a Valkey-backed Limiter so limits hold across all
// API tasks; handlers do not change.
type Limiter interface {
	Allow(key string) (ok bool, retryAfter time.Duration)
}

// MemoryLimiter is a per-key token bucket held in process memory.
type MemoryLimiter struct {
	rate  float64 // tokens per second
	burst float64
	now   func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
	lastGC  time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewMemoryLimiter allows rps requests per second per key with the given burst.
func NewMemoryLimiter(rps float64, burst int) *MemoryLimiter {
	return &MemoryLimiter{rate: rps, burst: float64(burst), now: time.Now, buckets: map[string]*bucket{}}
}

// Allow implements Limiter.
func (l *MemoryLimiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.gc(now)

	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens = math.Min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
	b.last = now

	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.rate * float64(time.Second))
	return false, wait
}

// gc drops buckets that have been idle long enough to be full again, so
// memory stays bounded by the number of recently active clients.
func (l *MemoryLimiter) gc(now time.Time) {
	if now.Sub(l.lastGC) < time.Minute {
		return
	}
	l.lastGC = now
	full := time.Duration(l.burst / l.rate * float64(time.Second))
	for k, b := range l.buckets {
		if now.Sub(b.last) > full {
			delete(l.buckets, k)
		}
	}
}

// RateLimit rejects requests over the limit with 429 and Retry-After.
// The key is the client IP; later phases add per-user and per-phone keys.
func RateLimit(l Limiter, skip func(*http.Request) bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if skip != nil && skip(r) {
				next.ServeHTTP(w, r)
				return
			}
			if ok, wait := l.Allow("ip:" + ClientIPFrom(r.Context())); !ok {
				secs := int(math.Ceil(wait.Seconds()))
				if secs < 1 {
					secs = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				Error(w, r, http.StatusTooManyRequests, CodeRateLimited, "too many requests, retry later")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
