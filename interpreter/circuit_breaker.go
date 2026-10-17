package interpreter

import (
	"time"
)

type circuitBreaker struct {
	cfg          breakerCfg
	clock        Clock
	name         string
	onTransition func(name, from, to string)

	acquireCh chan breakerAcquire
	releaseCh chan breakerRelease
	resetCh   chan breakerReset
	closeCh   chan struct{}
}

type breakerCfg struct {
	threshold      int
	cooldown       time.Duration
	fallbackAgent  string
	fallbackCached string
}

type breakerState int

const (
	csClosed breakerState = iota
	csOpen
	csProbeInFlight
)

type breakerDecisionKind int

const (
	bdProceed breakerDecisionKind = iota
	bdReject
	bdFallback
	bdCached
)

type breakerDecision struct {
	kind     breakerDecisionKind
	isProbe  bool
	fallback string
	cached   string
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
			if state == csOpen && b.clock.Now().Sub(openedAt) >= b.cfg.cooldown {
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

func (b *circuitBreaker) acquire() breakerDecision {
	reply := make(chan breakerDecision, 1)
	b.acquireCh <- breakerAcquire{reply: reply}
	return <-reply
}

func (b *circuitBreaker) release(isProbe, success bool) {
	b.releaseCh <- breakerRelease{isProbe: isProbe, success: success}
}

func (b *circuitBreaker) reset() {
	reply := make(chan struct{})
	b.resetCh <- breakerReset{reply: reply}
	<-reply
}

func (b *circuitBreaker) close() {
	select {
	case <-b.closeCh:
	default:
		close(b.closeCh)
	}
}
