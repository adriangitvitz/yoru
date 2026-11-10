package main

import (
	"sort"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/typechecker"
	"github.com/stretchr/testify/assert"
)

func TestEffects_EveryRuntimeNamespaceIsKnownToTheChecker(t *testing.T) {
	known := typechecker.KnownEffects()
	var missing []string
	for name := range interpreter.RuntimeEffects() {
		if !known[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	assert.Empty(t, missing, "a namespace the runtime dispatches but the checker ignores is invisible to effect checking")
}
