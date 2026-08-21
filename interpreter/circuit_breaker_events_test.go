package interpreter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Breaker transition events (agent-observability, design D4): every state
// transition fires the onTransition hook with the breaker name and
// from→to states. A nil hook is always safe.
//
// Synchronization note: release() is fire-and-forget and the hook fires
// from the breaker goroutine, so each test synchronizes by making a
// follow-up acquire() whose REPLY happens-after the goroutine processed
// all earlier releases. The reply channel receive is the barrier — no
// sleeps.

// cbRecorder collects transition events with a channel-based wait so tests
// can block until N events have fired (the hook runs on the breaker
// goroutine before its next reply, so waiting on the next acquire reply is
// sufficient; this recorder additionally gives a direct barrier).
type cbRecorder struct {
	events chan string
}

func newCBRecorder(n int) *cbRecorder {
	return &cbRecorder{events: make(chan string, n*4)}
}

func (r *cbRecorder) hook(name, from, to string) {
	// Never block the breaker goroutine: buffered channel, drop on full.
	select {
	case r.events <- from + "->" + to:
	default:
	}
}

func (r *cbRecorder) expect(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case got := <-r.events:
			assert.Equal(t, w, got)
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for transition %q", w)
		}
	}
	select {
	case extra := <-r.events:
		t.Fatalf("unexpected extra transition: %s", extra)
	default:
	}
}

func TestCircuitBreaker_OnTransition_NilHookIsSafe(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 30 * time.Second}, NewFakeClock())
	b.onTransition = nil

	d := b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, false) // failure #1 → open

	next := b.acquire()
	assert.Equal(t, bdReject, next.kind)
}

func TestCircuitBreaker_OnTransition_ClosedToOpen(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 2, cooldown: 30 * time.Second}, NewFakeClock())
	rec := newCBRecorder(2)
	b.onTransition = rec.hook

	// Failure 1: still closed.
	d := b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, false)

	// Failure 2: hits threshold → closed→open.
	d = b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, false)

	// While open, acquires are rejected — and this acquire's reply is the
	// barrier proving the goroutine processed both releases.
	assert.Equal(t, bdReject, b.acquire().kind)

	rec.expect(t, "closed->open")
}

func TestCircuitBreaker_OnTransition_OpenToClosedViaProbe(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 30 * time.Second}, NewFakeClock())
	rec := newCBRecorder(4)
	b.onTransition = rec.hook

	d := b.acquire()
	b.release(d.isProbe, false) // closed→open
	assert.Equal(t, bdReject, b.acquire().kind) // drain + barrier

	// Cooldown elapses → next acquire is a probe (open→probe_in_flight).
	b.clock.(*FakeClock).Advance(31 * time.Second)
	d = b.acquire()
	require.True(t, d.isProbe)

	// Probe succeeds → probe_in_flight→closed. The next acquire (a plain
	// proceed in the closed state) is the barrier.
	b.release(d.isProbe, true)
	assert.Equal(t, bdProceed, b.acquire().kind)

	rec.expect(t, "closed->open", "open->probe_in_flight", "probe_in_flight->closed")
}

func TestCircuitBreaker_OnTransition_ProbeFailsBackToOpen(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 10 * time.Second}, NewFakeClock())
	rec := newCBRecorder(4)
	b.onTransition = rec.hook

	d := b.acquire()
	b.release(d.isProbe, false) // closed→open
	assert.Equal(t, bdReject, b.acquire().kind) // drain + barrier

	b.clock.(*FakeClock).Advance(11 * time.Second)
	d = b.acquire() // probe
	require.True(t, d.isProbe)
	b.release(d.isProbe, false) // probe_in_flight→open
	assert.Equal(t, bdReject, b.acquire().kind) // drain + barrier

	rec.expect(t, "closed->open", "open->probe_in_flight", "probe_in_flight->open")
}

func TestCircuitBreaker_OnTransition_ResetReportsOpenToClosed(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 30 * time.Second}, NewFakeClock())
	rec := newCBRecorder(2)
	b.onTransition = rec.hook

	d := b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, false) // closed→open
	assert.Equal(t, bdReject, b.acquire().kind) // drain + barrier

	b.reset() // open→closed (synchronous)

	rec.expect(t, "closed->open", "open->closed")
}
