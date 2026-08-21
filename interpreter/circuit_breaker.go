package interpreter

import (
	"time"
)

// circuitBreaker is the orchestration-layer breaker that wraps an agent
// declaration's .chat() calls with Acquire/Release semantics. One instance
// per *parser.AgentDecl, lazily created on first spawn — state is shared
// across every ref the user spawns from that declaration.
//
// The breaker is internal Go-side machinery, not a user-facing Yoru actor.
// Typed channels keep the hot path allocation-free (no Value marshalling)
// and the serialized receive loop gives us the same ITP guarantees as a
// real actor for the state transitions.
type circuitBreaker struct {
	cfg   breakerCfg
	clock Clock
	// name identifies the breaker in transition events (the agent name).
	name string
	// onTransition is invoked (from the breaker goroutine) on every state
	// change: name, from, to. Nil-safe — nil means no events. Must never
	// block or panic; the interpreter installs a stderr+metric emitter.
	onTransition func(name, from, to string)

	acquireCh chan breakerAcquire
	releaseCh chan breakerRelease
	resetCh   chan breakerReset
	closeCh   chan struct{}
}

// breakerCfg is the Go-side projection of parser.CircuitConfig.
type breakerCfg struct {
	threshold      int
	cooldown       time.Duration
	fallbackAgent  string // sibling agent name, "" if unset
	fallbackCached string // literal cached text, "" if unset
}

// breakerState enumerates the four states. csProbeInFlight is the
// intermediate state that prevents the half-open TOCTOU race: while a
// probe is outstanding, every other Acquire is treated as if open.
type breakerState int

const (
	csClosed breakerState = iota
	csOpen
	csProbeInFlight
)

// breakerDecisionKind is the response to an Acquire.
type breakerDecisionKind int

const (
	bdProceed  breakerDecisionKind = iota // run the LLM call
	bdReject                              // short-circuit with Result.Err{circuit_open}
	bdFallback                            // route to fallback agent
	bdCached                              // return literal cached text
)

type breakerDecision struct {
	kind     breakerDecisionKind
	isProbe  bool   // true iff this Proceed was a half-open probe
	fallback string // fallback agent name (bdFallback)
	cached   string // cached text (bdCached)
}

type breakerAcquire struct {
	reply chan breakerDecision
}

type breakerRelease struct {
	isProbe bool
	success bool
}

type breakerReset struct {
	reply chan struct{}
}

// newCircuitBreaker spawns the breaker goroutine. Caller must invoke
// close() to release the goroutine when the owning interpreter shuts down.
func newCircuitBreaker(cfg breakerCfg, clock Clock) *circuitBreaker {
	if clock == nil {
		clock = realClock{}
	}
	b := &circuitBreaker{
		cfg:       cfg,
		clock:     clock,
		acquireCh: make(chan breakerAcquire, 256),
		releaseCh: make(chan breakerRelease, 256),
		resetCh:   make(chan breakerReset, 1),
		closeCh:   make(chan struct{}),
	}
	go b.run()
	return b
}

// transition fires the onTransition hook. Called only from the breaker
// goroutine; the hook itself must be non-blocking (the interpreter's
// emitter does a select/default on the metric channel).
func (b *circuitBreaker) transition(from, to breakerState) {
	if b.onTransition == nil {
		return
	}
	b.onTransition(b.name, from.String(), to.String())
}

func (s breakerState) String() string {
	switch s {
	case csClosed:
		return "closed"
	case csOpen:
		return "open"
	case csProbeInFlight:
		return "probe_in_flight"
	}
	return "unknown"
}

func (b *circuitBreaker) run() {
	state := csClosed
	failures := 0
	openedAt := time.Time{}

	openDecision := func() breakerDecision {
		switch {
		case b.cfg.fallbackAgent != "":
			return breakerDecision{kind: bdFallback, fallback: b.cfg.fallbackAgent}
		case b.cfg.fallbackCached != "":
			return breakerDecision{kind: bdCached, cached: b.cfg.fallbackCached}
		default:
			return breakerDecision{kind: bdReject}
		}
	}

	applyRelease := func(rel breakerRelease) {
		if rel.isProbe {
			if rel.success {
				if state != csClosed {
					b.transition(state, csClosed)
				}
				state = csClosed
				failures = 0
			} else {
				if state != csOpen {
					b.transition(state, csOpen)
				}
				state = csOpen
				openedAt = b.clock.Now()
			}
			return
		}
		if rel.success {
			failures = 0
			return
		}
		failures++
		if failures >= b.cfg.threshold {
			if state != csOpen {
				b.transition(state, csOpen)
			}
			state = csOpen
			openedAt = b.clock.Now()
		}
	}

	// drainReleases applies every release already buffered. Called before
	// deciding an acquire: release() is fire-and-forget, and select picks
	// RANDOMLY among ready cases — without this, a caller's
	// release-then-acquire could be processed in reverse order and the
	// acquire decided on stale state (the Session 34 flake). A release
	// sent before an acquire on the same goroutine is guaranteed to be
	// buffered by the time the acquire is received, so draining restores
	// program-order semantics.
	drainReleases := func() {
		for {
			select {
			case rel := <-b.releaseCh:
				applyRelease(rel)
			default:
				return
			}
		}
	}

	for {
		select {
		case <-b.closeCh:
			return

		case acq := <-b.acquireCh:
			drainReleases()
			// Opportunistic state advance: open → half_open if cooldown
			// elapsed. We do this lazily on Acquire rather than scheduling
			// a timer, which keeps the goroutine cheap and means
			// FakeClock.Advance() is enough to drive transitions in tests.
			if state == csOpen && b.clock.Now().Sub(openedAt) >= b.cfg.cooldown {
				// Move directly to probe_in_flight by handing out a probe.
				b.transition(state, csProbeInFlight)
				state = csProbeInFlight
				acq.reply <- breakerDecision{kind: bdProceed, isProbe: true}
				continue
			}
			switch state {
			case csClosed:
				acq.reply <- breakerDecision{kind: bdProceed, isProbe: false}
			case csOpen, csProbeInFlight:
				acq.reply <- openDecision()
			}

		case rel := <-b.releaseCh:
			applyRelease(rel)

		case r := <-b.resetCh:
			if state != csClosed {
				b.transition(state, csClosed)
			}
			state = csClosed
			failures = 0
			openedAt = time.Time{}
			close(r.reply)
		}
	}
}

// acquire blocks until the breaker hands back a decision. Single mailbox
// round-trip. Caller MUST follow with release() exactly when the decision
// is bdProceed; otherwise the breaker state machine never advances.
func (b *circuitBreaker) acquire() breakerDecision {
	reply := make(chan breakerDecision, 1)
	b.acquireCh <- breakerAcquire{reply: reply}
	return <-reply
}

// release reports the outcome of a Proceed-token call. isProbe must match
// the corresponding decision.isProbe; pass false for non-probe (normal)
// proceeds.
func (b *circuitBreaker) release(isProbe, success bool) {
	b.releaseCh <- breakerRelease{isProbe: isProbe, success: success}
}

// reset force-closes the breaker. Synchronous so callers know the state
// has actually transitioned before they proceed.
func (b *circuitBreaker) reset() {
	reply := make(chan struct{})
	b.resetCh <- breakerReset{reply: reply}
	<-reply
}

// close stops the breaker goroutine. Idempotent: subsequent calls panic
// only if invoked twice concurrently — typical usage is one tear-down per
// interpreter shutdown.
func (b *circuitBreaker) close() {
	select {
	case <-b.closeCh:
		// already closed
	default:
		close(b.closeCh)
	}
}
