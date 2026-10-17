package interpreter

import (
	"fmt"
	"os"
)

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
	defer func() { _ = recover() }()
	_, _ = fn.Fn(args)
}

func (interp *Interpreter) installBreakerEmitter(b *circuitBreaker, agentName string) {
	b.name = agentName
	b.onTransition = func(name, from, to string) {
		fmt.Fprintf(os.Stderr, "[breaker] %s %s→%s\n", name, from, to)
		if from == "closed" && to == "open" {
			interp.metricCounterInc("yoru_agent_breaker_trips_total", "agent", name)
		}
	}
}
