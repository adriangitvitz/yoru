package interpreter

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Tier B — Concurrency safety: runtimeEffects must be per-Interpreter
//
// Before the fix, runtimeEffects was a package-level map. Multiple interpreters
// (e.g., per-request HTTP handlers) registering custom effects raced on map
// writes. After the fix, each Interpreter holds its own runtimeEffects.
// ---------------------------------------------------------------------------

func Test_ConcurrentInterpreters_NoRaceOnCustomEffects(t *testing.T) {
	// 50 goroutines each create a fresh interpreter and declare a unique
	// custom effect. Run under `go test -race` to detect data races on the
	// runtimeEffects map.
	const N = 50
	var wg sync.WaitGroup
	errs := make(chan error, N)

	for i := range N {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			src := fmt.Sprintf(`
effect Custom%d {
  ping() -> Int
}
let x = 1 + 1
x
`, idx)
			_, err := EvalSource(src)
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent EvalSource error: %v", err)
	}
}

func Test_CustomEffect_ScopedToInterpreter(t *testing.T) {
	// Interpreter A registers effect "Frobnitz". A fresh Interpreter B should
	// NOT see Frobnitz — proves the registration is instance-scoped.
	srcA := `
effect Frobnitz {
  zap() -> Int
}
1
`
	_, err := EvalSource(srcA)
	require.NoError(t, err)

	// Now a completely fresh interpreter — should not know about Frobnitz.
	srcB := `Frobnitz`
	res, err := EvalSource(srcB)
	require.NoError(t, err)
	// If Frobnitz leaked, this would return an EffectNamespaceVal. Per-instance
	// scoping means it returns NilVal (unknown identifier).
	_, isNs := res.LastValue.(*EffectNamespaceVal)
	assert.False(t, isNs, "custom effect leaked across interpreter instances")
}

func Test_StdlibEffects_StillAvailable_PerInstance(t *testing.T) {
	// Regression guard: every fresh interpreter must still recognize the
	// built-in effect namespaces (HTTP, DB, JSON, etc.).
	src := `JSON`
	res, err := EvalSource(src)
	require.NoError(t, err)
	ns, isNs := res.LastValue.(*EffectNamespaceVal)
	require.True(t, isNs, "JSON should be recognized as an effect namespace")
	assert.Equal(t, "JSON", ns.Name)
}
