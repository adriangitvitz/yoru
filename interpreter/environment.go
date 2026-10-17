package interpreter

import "strings"

type Environment struct {
	store map[string]Value
	outer *Environment
}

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
	return val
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
