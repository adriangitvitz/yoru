package service

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
)

// tokenBucket is a single-flow rate-limit bucket. Capacity equals rps so
// a fresh client gets one full second of burst before throttling kicks in.
// Refill is fractional and continuous (computed on each Allow call) rather
// than periodic — no background goroutine, no per-bucket timer.
type tokenBucket struct {
	mu       sync.Mutex
	capacity float64
	tokens   float64
	rps      float64
	last     time.Time
}

func newBucket(rps int) *tokenBucket {
	r := float64(rps)
	return &tokenBucket{
		capacity: r,
		tokens:   r,
		rps:      r,
		last:     time.Now(),
	}
}

// Allow consumes one token if available. Returns true when the request
// should proceed, false when the bucket is empty.
func (b *tokenBucket) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(b.last).Seconds()
	b.tokens = minF(b.capacity, b.tokens+elapsed*b.rps)
	b.last = now
	if b.tokens >= 1 {
		b.tokens -= 1
		return true
	}
	return false
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// RateLimitMiddleware enforces a single global token bucket.
// Returns 429 when the bucket is empty. Use this when you want a process-
// wide ceiling on request volume regardless of client identity.
func RateLimitMiddleware(rps int) Middleware {
	if rps <= 0 {
		// No-op: documented behavior when the rate arg is missing or zero.
		return func(next http.Handler) http.Handler { return next }
	}
	bucket := newBucket(rps)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !bucket.Allow() {
				writeTooManyRequests(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimitPerIPMiddleware enforces one bucket per client IP, derived from
// X-Forwarded-For first (so reverse-proxy deployments work), then falling
// back to r.RemoteAddr. Unbounded map growth is the trade-off for
// simplicity; for long-running services with large IP turnover, periodic
// pruning belongs in a follow-up.
func RateLimitPerIPMiddleware(rps int) Middleware {
	if rps <= 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	var mu sync.Mutex
	buckets := make(map[string]*tokenBucket)

	getBucket := func(ip string) *tokenBucket {
		mu.Lock()
		defer mu.Unlock()
		b, ok := buckets[ip]
		if !ok {
			b = newBucket(rps)
			buckets[ip] = b
		}
		return b
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r)
			if !getBucket(ip).Allow() {
				writeTooManyRequests(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// clientIP returns the apparent originating IP for r. Honors
// X-Forwarded-For (taking the first entry — RFC 7239 leftmost-is-client)
// and falls back to the TCP-level remote address with the port stripped.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if before, _, ok := strings.Cut(xff, ","); ok {
			return strings.TrimSpace(before)
		}
		return strings.TrimSpace(xff)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeTooManyRequests(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"error":"rate_limited"}`))
}

func init() {
	RegisterMiddleware("RateLimit", func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware {
		var rps int
		if len(ref.Args) > 0 && interp != nil {
			v := interp.EvalExpressionPublic(ref.Args[0])
			if iv, ok := v.(*interpreter.IntVal); ok {
				rps = int(iv.V)
			}
		}
		switch ref.Method {
		case "rps":
			return RateLimitMiddleware(rps)
		case "per_ip":
			return RateLimitPerIPMiddleware(rps)
		}
		// Bare `RateLimit` or unknown method → no-op; ranges with no
		// configured limit shouldn't accidentally block the service.
		return RateLimitMiddleware(0)
	})
}
