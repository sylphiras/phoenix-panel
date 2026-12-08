package api

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateLimiter is a fixed-window limiter like Laravel's ThrottleRequests,
// sending the same X-RateLimit-* and Retry-After headers.
type RateLimiter struct {
	Limit  int
	Period time.Duration
	// Key identifies the caller (user UUID, else IP).
	Key func(r *http.Request) string
	// LimitFor optionally overrides Limit per request while sharing the
	// same counter (Laravel named limiters returning different Limits).
	LimitFor func(r *http.Request) int

	mu      sync.Mutex
	windows map[string]*window
}

type window struct {
	start time.Time
	count int
}

// Middleware applies the limit.
func (l *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := l.Key(r)
		limit := l.Limit
		if l.LimitFor != nil {
			limit = l.LimitFor(r)
		}
		now := time.Now()
		l.mu.Lock()
		if l.windows == nil {
			l.windows = map[string]*window{}
		}
		win, ok := l.windows[key]
		if !ok || now.Sub(win.start) >= l.Period {
			win = &window{start: now}
			l.windows[key] = win
			if len(l.windows) > 10000 {
				for k, v := range l.windows {
					if now.Sub(v.start) >= l.Period {
						delete(l.windows, k)
					}
				}
			}
		}
		// Like Laravel, a rejected request does not count as a hit.
		limited := win.count >= limit
		if !limited {
			win.count++
		}
		count, reset := win.count, win.start.Add(l.Period)
		l.mu.Unlock()

		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
		remaining := limit - count
		if remaining < 0 {
			remaining = 0
		}
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if limited {
			retry := int(time.Until(reset).Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			WriteError(w, r, nil, ErrTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Attempts is a counter with a decay window, like Laravel's RateLimiter
// facade used by ThrottlesLogins.
type Attempts struct {
	Max   int
	Decay time.Duration

	mu   sync.Mutex
	hits map[string]*window
}

func (a *Attempts) get(key string, now time.Time) *window {
	if a.hits == nil {
		a.hits = map[string]*window{}
	}
	w, ok := a.hits[key]
	if !ok || now.Sub(w.start) >= a.Decay {
		w = &window{start: now}
		a.hits[key] = w
	}
	return w
}

// TooMany reports whether key is locked out and for how many seconds.
func (a *Attempts) TooMany(key string) (bool, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	w := a.get(key, now)
	if w.count < a.Max {
		return false, 0
	}
	secs := int(w.start.Add(a.Decay).Sub(now).Seconds())
	if secs < 0 {
		secs = 0
	}
	return true, secs
}

// Hit records a failed attempt.
func (a *Attempts) Hit(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.get(key, time.Now()).count++
}

// Clear forgets the attempts of key.
func (a *Attempts) Clear(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.hits, key)
}
