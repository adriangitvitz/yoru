package interpreter

import "strings"

type Environment struct {
	store     map[string]Value
	immutable map[string]bool
	outer     *Environment
	closure   bool
}

type assignOutcome int

const (
	assigned assignOutcome = iota
	assignUndefined
	assignImmutable
	assignCaptured
)

func NewEnvironment() *Environment {
	return &Environment{store: make(map[string]Value)}
}

func NewEnclosedEnvironment(outer *Environment) *Environment {
	return &Environment{store: make(map[string]Value), outer: outer}
}

func (e *Environment) Get(name string) (Value, bool) {
	val, ok := e.store[name]
	if !ok && e.outer != nil {
		return e.outer.Get(name)
	}
	return val, ok
}

func (e *Environment) Set(name string, val Value) Value {
	e.store[name] = val
	delete(e.immutable, name)
	return val
}

func (e *Environment) SetImmutable(name string, val Value) Value {
	e.store[name] = val
	if e.immutable == nil {
		e.immutable = make(map[string]bool)
	}
	e.immutable[name] = true
	return val
}

func newCallEnv(fn *FunctionVal) *Environment {
	env := NewEnclosedEnvironment(fn.Env)
	env.closure = fn.Name == "<lambda>"
	return env
}

func (e *Environment) Assign(name string, val Value) assignOutcome {
	crossed := false
	for env := e; env != nil; env = env.outer {
		if _, ok := env.store[name]; ok {
			if env.immutable[name] {
				return assignImmutable
			}
			if crossed {
				return assignCaptured
			}
			env.store[name] = val
			return assigned
		}
		if env.closure {
			crossed = true
		}
	}
	return assignUndefined
}

func (e *Environment) Update(name string, val Value) bool {
	if _, ok := e.store[name]; ok {
		e.store[name] = val
		return true
	}
	if e.outer != nil {
		return e.outer.Update(name, val)
	}
	return false
}

func (e *Environment) Exports() map[string]Value {
	result := make(map[string]Value)
	for name, val := range e.store {
		if !strings.HasPrefix(name, "_") {
			result[name] = val
		}
	}
	return result
}

func (e *Environment) ExportsFiltered(names map[string]bool) map[string]Value {
	result := make(map[string]Value)
	for name, val := range e.store {
		if names[name] {
			result[name] = val
		}
	}
	return result
}
