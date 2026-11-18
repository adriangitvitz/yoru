package main

import (
	"sort"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/typechecker"
	"github.com/stretchr/testify/assert"
)

func TestBuiltins_EveryRuntimeBuiltinIsKnownToTheChecker(t *testing.T) {
	known := typechecker.KnownBuiltins()
	var missing []string
	for _, name := range interpreter.BuiltinNames() {
		if !known[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	assert.Empty(t, missing, "a builtin the runtime installs but the checker does not know is reported as an undefined function")
}

func TestBuiltins_CheckerKnowsNoBuiltinTheRuntimeLacks(t *testing.T) {
	runtime := map[string]bool{}
	for _, name := range interpreter.BuiltinNames() {
		runtime[name] = true
	}
	var extra []string
	for name := range typechecker.KnownBuiltins() {
		if !runtime[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	assert.Empty(t, extra, "a name the checker accepts but the runtime lacks evaluates to nil")
}
