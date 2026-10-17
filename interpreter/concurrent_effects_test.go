package interpreter

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ConcurrentInterpreters_NoRaceOnCustomEffects(t *testing.T) {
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
	srcA := `
effect Frobnitz {
  zap() -> Int
}
1
`
	_, err := EvalSource(srcA)
	require.NoError(t, err)

	srcB := `Frobnitz`
	res, err := EvalSource(srcB)
	require.NoError(t, err)
	_, isNs := res.LastValue.(*EffectNamespaceVal)
	assert.False(t, isNs, "custom effect leaked across interpreter instances")
}

func Test_StdlibEffects_StillAvailable_PerInstance(t *testing.T) {
	src := `JSON`
	res, err := EvalSource(src)
	require.NoError(t, err)
	ns, isNs := res.LastValue.(*EffectNamespaceVal)
	require.True(t, isNs, "JSON should be recognized as an effect namespace")
	assert.Equal(t, "JSON", ns.Name)
}
