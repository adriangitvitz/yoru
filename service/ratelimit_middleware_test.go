package service

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// RateLimit.rps(n) and RateLimit.per_ip(n) middleware (Tier 3 GAPS.md)
//
// Token-bucket: each bucket starts full (capacity = rps), refills at rps
// tokens/second up to capacity, and each request consumes one token.
// Empty bucket → 429 Too Many Requests.
// ---------------------------------------------------------------------------

// makeBurstClient does N concurrent GETs against url. Returns counts of each
// status code seen, so a single test can assert "X passed, Y rate-limited."
func makeBurstClient(url string, n int) map[int]int {
	var mu sync.Mutex
	codes := make(map[int]int)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			resp, err := http.Get(url)
			if err != nil {
				return
			}
			defer func() { _ = resp.Body.Close() }()
			mu.Lock()
			codes[resp.StatusCode]++
			mu.Unlock()
		})
	}
	wg.Wait()
	return codes
}

func TestRateLimit_Rps_AllowsBurstUpToCapacity(t *testing.T) {
	// Capacity = 3 (since rps=3 → initial bucket holds 3 tokens). Fire 3
	// requests in rapid succession; all should pass.
	src := `
fn ping(req: Request) -> Response { ok("pong") }
service ApiRpsAllow {
  middleware: [RateLimit.rps(3)]
  GET "/ping" -> ping
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	codes := makeBurstClient(ts.URL+"/ping", 3)
	assert.Equal(t, 3, codes[200], "all 3 within capacity should pass")
	assert.Equal(t, 0, codes[429])
}

func TestRateLimit_Rps_RejectsOverBurst(t *testing.T) {
	// Capacity = 2; fire 5 concurrent requests; at least 1 must hit 429.
	src := `
fn ping(req: Request) -> Response { ok("pong") }
service ApiRpsReject {
  middleware: [RateLimit.rps(2)]
  GET "/ping" -> ping
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	codes := makeBurstClient(ts.URL+"/ping", 5)
	assert.LessOrEqual(t, codes[200], 2, "no more than capacity should pass in a burst")
	assert.GreaterOrEqual(t, codes[429], 3, "the rest should be rejected with 429")
}

func TestRateLimit_Rps_RefillsAfterDelay(t *testing.T) {
	// Drain the bucket, wait long enough to refill at least one token,
	// then issue a single request that must succeed.
	src := `
fn ping(req: Request) -> Response { ok("pong") }
service ApiRpsRefill {
  middleware: [RateLimit.rps(2)]
  GET "/ping" -> ping
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	// Drain (2 successes, then any extras are rejected; we don't care).
	_ = makeBurstClient(ts.URL+"/ping", 4)
	// Wait > 500 ms so at least one new token (1/rps = 500ms) is generated.
	time.Sleep(700 * time.Millisecond)
	resp, err := http.Get(ts.URL + "/ping")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 200, resp.StatusCode, "refilled token should let request through")
}

func TestRateLimit_PerIP_IsolatesBuckets(t *testing.T) {
	// Two clients with different X-Forwarded-For values should each get
	// their own bucket. With capacity 1, each should pass exactly once.
	src := `
fn ping(req: Request) -> Response { ok("pong") }
service ApiPerIp {
  middleware: [RateLimit.per_ip(1)]
  GET "/ping" -> ping
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)

	// IP A: first request OK, second 429.
	a1 := doWithIP(t, ts.URL+"/ping", "10.0.0.1")
	a2 := doWithIP(t, ts.URL+"/ping", "10.0.0.1")
	assert.Equal(t, 200, a1, "IP A first request should pass")
	assert.Equal(t, 429, a2, "IP A second request should be rate-limited")

	// IP B: independent bucket, still has its token.
	b1 := doWithIP(t, ts.URL+"/ping", "10.0.0.2")
	assert.Equal(t, 200, b1, "IP B should be unaffected by IP A's usage")
}

func TestRateLimit_BadArg_FailsClosedToPass(t *testing.T) {
	// RateLimit with no arg is treated as no-op (passes everything) so the
	// service still serves. Documented behavior.
	src := `
fn ping(req: Request) -> Response { ok("pong") }
service ApiBadArg {
  middleware: [RateLimit.rps]
  GET "/ping" -> ping
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	codes := makeBurstClient(ts.URL+"/ping", 5)
	assert.Equal(t, 5, codes[200], "missing rate arg should be a no-op, not a bouncer")
}

// doWithIP issues a GET with X-Forwarded-For set so the per-IP limiter
// keys on the chosen address instead of the loopback.
func doWithIP(t *testing.T, url, ip string) int {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("X-Forwarded-For", ip)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}
