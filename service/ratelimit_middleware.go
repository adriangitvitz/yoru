package service

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
)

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

func RateLimitMiddleware(rps int) Middleware {
	if rps <= 0 {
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
	RegisterCheckedMiddleware("RateLimit", func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) (Middleware, error) {
		if ref.Method != "rps" && ref.Method != "per_ip" {
			return nil, fmt.Errorf("middleware RateLimit.%s: unknown form — use RateLimit.rps(Int) or RateLimit.per_ip(Int)", ref.Method)
		}
		var got interpreter.Value = &interpreter.NilVal{}
		if len(ref.Args) == 1 && interp != nil {
			got = interp.EvalExpressionPublic(ref.Args[0])
		}
		iv, ok := got.(*interpreter.IntVal)
		if !ok || iv.V <= 0 {
			return nil, fmt.Errorf("middleware RateLimit.%s needs a positive Int, got %s", ref.Method, got.Inspect())
		}
		if ref.Method == "rps" {
			return RateLimitMiddleware(int(iv.V)), nil
		}
		return RateLimitPerIPMiddleware(int(iv.V)), nil
	})
}
