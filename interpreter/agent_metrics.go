package interpreter

import (
	"fmt"
	"os"
)

// Agent observability emission (agent-observability, design D4): a
// best-effort stderr line + Metric counter per agent-loop event. Emission
// must never block or break the calling path — the metric call is
// select/default on a non-blocking basis and errors are discarded.

// metricCounterInc increments counter `name` with optional label pairs
// (key1, val1, key2, val2...). No-op when no Metric provider is installed
// or the provider rejects the call (e.g. cardinality cap). Never panics.
func (interp *Interpreter) metricCounterInc(name string, labelPairs ...string) {
	provider, ok := interp.ResolveEffectProvider("Metric")
	if !ok {
		return
	}
	obj, ok := provider.(*ObjectVal)
	if !ok {
		return
	}
	fn, ok := obj.Fields["inc"].(*BuiltinVal)
	if !ok {
		return
	}
	args := []Value{&StringVal{V: name}}
	if len(labelPairs) >= 2 {
		m := &MapVal{Entries: make(map[string]Value)}
		for i := 0; i+1 < len(labelPairs); i += 2 {
			m.Entries[labelPairs[i]] = &StringVal{V: labelPairs[i+1]}
			m.Order = append(m.Order, labelPairs[i])
		}
		args = append(args, m)
	}
	// The provider methods return (Value, error) and never panic on
	// well-formed args; recover defensively anyway — metrics must never
	// take an agent run down.
	defer func() { _ = recover() }()
	_, _ = fn.Fn(args)
}

// installBreakerEmitter wires the default transition emitter onto a newly
// created breaker: a `[breaker]` stderr line plus the
// yoru_agent_breaker_trips_total counter (closed→open only — the trip
// event; other transitions are stderr-only).
func (interp *Interpreter) installBreakerEmitter(b *circuitBreaker, agentName string) {
	b.name = agentName
	b.onTransition = func(name, from, to string) {
		fmt.Fprintf(os.Stderr, "[breaker] %s %s→%s\n", name, from, to)
		if from == "closed" && to == "open" {
			interp.metricCounterInc("yoru_agent_breaker_trips_total", "agent", name)
		}
	}
}
