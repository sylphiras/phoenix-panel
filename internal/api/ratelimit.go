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
		win.count++
		count, reset := win.count, win.start.Add(l.Period)
		l.mu.Unlock()

		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(l.Limit))
		remaining := l.Limit - count
		if remaining < 0 {
			remaining = 0
		}
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if count > l.Limit {
			retry := int(time.Until(reset).Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			WriteError(w, r, nil, ErrTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}
