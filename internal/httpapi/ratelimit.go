package httpapi

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateLimiter is a per-key fixed-window counter held in memory. State is per
// process, so with N replicas the effective limit is up to N× the configured one.
type RateLimiter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]*window
	lastGC  time.Time
}

type window struct {
	start time.Time
	n     int
}

func NewRateLimiter(limit int, per time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: per, now: time.Now, entries: map[string]*window{}}
}

// Allow records a hit for key. When denied it returns how long until the
// window resets.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastGC) > l.window { // opportunistic cleanup, bounded memory
		for k, w := range l.entries {
			if now.Sub(w.start) >= l.window {
				delete(l.entries, k)
			}
		}
		l.lastGC = now
	}
	w := l.entries[key]
	if w == nil || now.Sub(w.start) >= l.window {
		w = &window{start: now}
		l.entries[key] = w
	}
	if w.n >= l.limit {
		return false, w.start.Add(l.window).Sub(now)
	}
	w.n++
	return true, 0
}

// Middleware limits requests whose method is POST; other methods pass through.
func (l *RateLimiter) Middleware(ips IPResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				next.ServeHTTP(w, r)
				return
			}
			ok, retry := l.Allow(ips.ClientIP(r))
			if !ok {
				secs := int(retry.Seconds()) + 1
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
