package interpreter

import (
	"sync"
	"time"
)

// Clock is the interpreter's source of wall-clock time. Production uses
// realClock; tests inject FakeClock to drive deterministic timing
// without sleeping.
//
// Now() supports point-in-time comparisons (Session 29 breaker cooldown).
// After() supports timeout-style wakeup channels (Session 31 approval
// timeouts).
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                        { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// FakeClock is a deterministic clock for tests. Time only moves when
// Advance() is called. After() returns a channel that the test fires
// (via Advance crossing the deadline) rather than waiting on a real
// timer goroutine.
type FakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	deadline time.Time
	ch       chan time.Time
	fired    bool
}

// NewFakeClock returns a FakeClock anchored at the Unix epoch. Tests that
// care about absolute times can call SetNow first.
func NewFakeClock() *FakeClock {
	return &FakeClock{now: time.Unix(0, 0)}
}

func (f *FakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// After registers a deadline. The returned channel fires the first time
// Advance crosses (or matches) the deadline. Tests that never call
// Advance never see the channel fire — which is the intended hang
// semantics for approval-waiting code under test.
func (f *FakeClock) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- f.now
		return ch
	}
	f.timers = append(f.timers, &fakeTimer{
		deadline: f.now.Add(d),
		ch:       ch,
	})
	return ch
}

// Advance moves the clock forward by d. Any registered After() channel
// whose deadline is now ≤ now fires immediately.
func (f *FakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	for _, t := range f.timers {
		if !t.fired && !t.deadline.After(f.now) {
			t.ch <- f.now
			t.fired = true
		}
	}
}

// SetNow pins the clock to an absolute instant. Mostly useful for tests
// that assert log timestamps.
func (f *FakeClock) SetNow(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = t
}
