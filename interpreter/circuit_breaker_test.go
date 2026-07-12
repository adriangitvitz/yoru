package interpreter

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestBreaker(t *testing.T, cfg breakerCfg, clock Clock) *circuitBreaker {
	t.Helper()
	b := newCircuitBreaker(cfg, clock)
	t.Cleanup(b.close)
	return b
}

// Regression for the Session 34 flake in CooldownElapsed_HalfOpen.
//
// release() is fire-and-forget. When the breaker goroutine is parked in
// its select, a send commits the case immediately — no race. But when it
// is BETWEEN loop iterations (just replied to the previous acquire, not
// yet re-parked), a caller's release-then-acquire lands in BOTH buffers,
// and select picks randomly among ready cases: the acquire could be
// decided on stale state. This test constructs that exact interleaving
// deterministically by pre-loading both channels before run() starts —
// reproducing what full-suite load does to scheduling.
func TestCircuitBreaker_BufferedReleaseAppliedBeforeAcquire(t *testing.T) {
	clk := NewFakeClock()
	for trial := 0; trial < 50; trial++ {
		// Hand-built breaker: goroutine NOT started yet, so we control
		// what is buffered when its select first runs.
		b := &circuitBreaker{
			cfg:       breakerCfg{threshold: 1, cooldown: 30 * time.Second},
			clock:     clk,
			acquireCh: make(chan breakerAcquire, 256),
			releaseCh: make(chan breakerRelease, 256),
			resetCh:   make(chan breakerReset, 1),
			closeCh:   make(chan struct{}),
		}

		// Caller's program order: a failing release (threshold 1 → must
		// open the breaker), THEN an acquire that must see it open.
		b.releaseCh <- breakerRelease{isProbe: false, success: false}
		reply := make(chan breakerDecision, 1)
		b.acquireCh <- breakerAcquire{reply: reply}

		go b.run()
		d := <-reply
		b.close()

		require.Equal(t, bdReject, d.kind,
			"trial %d: a release buffered before an acquire must be applied before deciding it", trial)
	}
}

func TestCircuitBreaker_ConsecutiveFailures_Opens(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{threshold: 3, cooldown: 30 * time.Second}, clk)

	for i := 0; i < 3; i++ {
		d := b.acquire()
		require.Equal(t, bdProceed, d.kind, "attempt %d should Proceed while closed", i+1)
		b.release(d.isProbe, false)
	}

	// 4th Acquire — should be Reject (no fallback configured)
	d := b.acquire()
	assert.Equal(t, bdReject, d.kind, "breaker should be open after 3 consecutive failures")
}

func TestCircuitBreaker_SuccessResetsFailureCount(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{threshold: 3, cooldown: 30 * time.Second}, clk)

	// 2 failures
	for i := 0; i < 2; i++ {
		d := b.acquire()
		require.Equal(t, bdProceed, d.kind)
		b.release(d.isProbe, false)
	}
	// 1 success — counter resets to 0
	d := b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, true)

	// 2 more failures shouldn't open
	for i := 0; i < 2; i++ {
		d := b.acquire()
		require.Equal(t, bdProceed, d.kind, "still closed after reset")
		b.release(d.isProbe, false)
	}
	d = b.acquire()
	assert.Equal(t, bdProceed, d.kind, "counter reset means 4 total failures across success boundary do not open")
}

func TestCircuitBreaker_CooldownElapsed_HalfOpen(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{threshold: 2, cooldown: 30 * time.Second}, clk)

	// Open the breaker
	for i := 0; i < 2; i++ {
		d := b.acquire()
		b.release(d.isProbe, false)
	}
	d := b.acquire()
	require.Equal(t, bdReject, d.kind, "open after 2 failures")

	// Time advances past cooldown
	clk.Advance(31 * time.Second)

	d = b.acquire()
	assert.Equal(t, bdProceed, d.kind, "after cooldown the next Acquire should get a probe")
	assert.True(t, d.isProbe, "Proceed should be tagged isProbe")
	b.release(d.isProbe, true) // probe succeeds → close

	d = b.acquire()
	assert.Equal(t, bdProceed, d.kind, "successful probe closes the circuit")
	assert.False(t, d.isProbe)
}

func TestCircuitBreaker_ConcurrentProbes_OnlyOneProceeds(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 30 * time.Second}, clk)

	// Open it (threshold=1, one failure suffices)
	d := b.acquire()
	b.release(d.isProbe, false)
	d = b.acquire()
	require.Equal(t, bdReject, d.kind)

	// Cross cooldown
	clk.Advance(31 * time.Second)

	// 10 concurrent Acquires — exactly one should get the probe
	const N = 10
	var proceedCount, rejectCount int64
	var wg sync.WaitGroup
	gate := make(chan struct{})
	wg.Add(N)
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			<-gate
			res := b.acquire()
			switch res.kind {
			case bdProceed:
				atomic.AddInt64(&proceedCount, 1)
			case bdReject:
				atomic.AddInt64(&rejectCount, 1)
			}
		}()
	}
	close(gate)
	wg.Wait()

	assert.Equal(t, int64(1), atomic.LoadInt64(&proceedCount), "exactly one probe should proceed")
	assert.Equal(t, int64(N-1), atomic.LoadInt64(&rejectCount), "all others rejected")
}

func TestCircuitBreaker_ProbeFailure_Reopens_AndResetsCooldown(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 30 * time.Second}, clk)

	// Open
	d := b.acquire()
	b.release(d.isProbe, false)
	require.Equal(t, bdReject, b.acquire().kind)

	// Past cooldown → half open
	clk.Advance(31 * time.Second)
	d = b.acquire()
	require.True(t, d.isProbe)

	// Probe fails — should reopen and the cooldown timer should restart
	b.release(d.isProbe, false)

	// Just past previous cooldown shouldn't be enough now
	d = b.acquire()
	assert.Equal(t, bdReject, d.kind, "probe failure reopens immediately")

	// Advance just under cooldown from the reopen point — still rejected
	clk.Advance(29 * time.Second)
	assert.Equal(t, bdReject, b.acquire().kind, "cooldown timer reset on reopen")

	// One more second crosses fresh cooldown
	clk.Advance(2 * time.Second)
	d = b.acquire()
	assert.Equal(t, bdProceed, d.kind, "fresh cooldown elapsed → probe allowed")
	assert.True(t, d.isProbe)
}

func TestCircuitBreaker_FallbackAgent_ReturnedWhenOpen(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{
		threshold:     1,
		cooldown:      30 * time.Second,
		fallbackAgent: "BackupAgent",
	}, clk)

	d := b.acquire()
	b.release(d.isProbe, false)

	d = b.acquire()
	assert.Equal(t, bdFallback, d.kind)
	assert.Equal(t, "BackupAgent", d.fallback)
}

func TestCircuitBreaker_FallbackCached_ReturnedWhenOpen(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{
		threshold:      1,
		cooldown:       30 * time.Second,
		fallbackCached: "safe default",
	}, clk)

	d := b.acquire()
	b.release(d.isProbe, false)

	d = b.acquire()
	assert.Equal(t, bdCached, d.kind)
	assert.Equal(t, "safe default", d.cached)
}

func TestCircuitBreaker_Reset_RestoresClosedState(t *testing.T) {
	clk := NewFakeClock()
	b := newTestBreaker(t, breakerCfg{threshold: 2, cooldown: 30 * time.Second}, clk)

	for i := 0; i < 2; i++ {
		d := b.acquire()
		b.release(d.isProbe, false)
	}
	require.Equal(t, bdReject, b.acquire().kind, "open")

	b.reset()

	d := b.acquire()
	assert.Equal(t, bdProceed, d.kind, "reset clears state back to closed")
	assert.False(t, d.isProbe)
}
