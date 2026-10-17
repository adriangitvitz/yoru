package service

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
	src := `
fn ping(req: Request) -> Response { ok("pong") }
service ApiRpsRefill {
  middleware: [RateLimit.rps(2)]
  GET "/ping" -> ping
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	_ = makeBurstClient(ts.URL+"/ping", 4)
	time.Sleep(700 * time.Millisecond)
	resp, err := http.Get(ts.URL + "/ping")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 200, resp.StatusCode, "refilled token should let request through")
}

func TestRateLimit_PerIP_IsolatesBuckets(t *testing.T) {
	src := `
fn ping(req: Request) -> Response { ok("pong") }
service ApiPerIp {
  middleware: [RateLimit.per_ip(1)]
  GET "/ping" -> ping
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)

	a1 := doWithIP(t, ts.URL+"/ping", "10.0.0.1")
	a2 := doWithIP(t, ts.URL+"/ping", "10.0.0.1")
	assert.Equal(t, 200, a1, "IP A first request should pass")
	assert.Equal(t, 429, a2, "IP A second request should be rate-limited")

	b1 := doWithIP(t, ts.URL+"/ping", "10.0.0.2")
	assert.Equal(t, 200, b1, "IP B should be unaffected by IP A's usage")
}

func TestRateLimit_BadArg_FailsClosedToPass(t *testing.T) {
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

func doWithIP(t *testing.T, url, ip string) int {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("X-Forwarded-For", ip)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}
