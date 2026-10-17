package interpreter

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)


type cbRecorder struct {
	events chan string
}

func newCBRecorder(n int) *cbRecorder {
	return &cbRecorder{events: make(chan string, n*4)}
}

func (r *cbRecorder) hook(name, from, to string) {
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
	b.release(d.isProbe, false)

	next := b.acquire()
	assert.Equal(t, bdReject, next.kind)
}

func TestCircuitBreaker_OnTransition_ClosedToOpen(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 2, cooldown: 30 * time.Second}, NewFakeClock())
	rec := newCBRecorder(2)
	b.onTransition = rec.hook

	d := b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, false)

	d = b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, false)

	assert.Equal(t, bdReject, b.acquire().kind)

	rec.expect(t, "closed->open")
}

func TestCircuitBreaker_OnTransition_OpenToClosedViaProbe(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 30 * time.Second}, NewFakeClock())
	rec := newCBRecorder(4)
	b.onTransition = rec.hook

	d := b.acquire()
	b.release(d.isProbe, false)
	assert.Equal(t, bdReject, b.acquire().kind)

	b.clock.(*FakeClock).Advance(31 * time.Second)
	d = b.acquire()
	require.True(t, d.isProbe)

	b.release(d.isProbe, true)
	assert.Equal(t, bdProceed, b.acquire().kind)

	rec.expect(t, "closed->open", "open->probe_in_flight", "probe_in_flight->closed")
}

func TestCircuitBreaker_OnTransition_ProbeFailsBackToOpen(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 10 * time.Second}, NewFakeClock())
	rec := newCBRecorder(4)
	b.onTransition = rec.hook

	d := b.acquire()
	b.release(d.isProbe, false)
	assert.Equal(t, bdReject, b.acquire().kind)

	b.clock.(*FakeClock).Advance(11 * time.Second)
	d = b.acquire()
	require.True(t, d.isProbe)
	b.release(d.isProbe, false)
	assert.Equal(t, bdReject, b.acquire().kind)

	rec.expect(t, "closed->open", "open->probe_in_flight", "probe_in_flight->open")
}

func TestCircuitBreaker_OnTransition_ResetReportsOpenToClosed(t *testing.T) {
	b := newTestBreaker(t, breakerCfg{threshold: 1, cooldown: 30 * time.Second}, NewFakeClock())
	rec := newCBRecorder(2)
	b.onTransition = rec.hook

	d := b.acquire()
	require.Equal(t, bdProceed, d.kind)
	b.release(d.isProbe, false)
	assert.Equal(t, bdReject, b.acquire().kind)

	b.reset()

	rec.expect(t, "closed->open", "open->closed")
}
