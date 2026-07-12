package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Tier C — Effect Resolve Cache
//
// EffectStack.Resolve walks the handler stack top-down on every effect call.
// With deep handler stacks (e.g., nested handle blocks in pipelines) this
// becomes a hot path. These tests pin the semantics that the cache must
// preserve: invalidation on Push/Pop, top-most handler wins, missing
// effects still return (nil, false).
// ---------------------------------------------------------------------------

func makeProvider(name string) Value {
	return &ObjectVal{TypeName: name, Fields: map[string]Value{
		"tag": &StringVal{V: name},
	}}
}

func providerTag(t *testing.T, v Value) string {
	t.Helper()
	obj, ok := v.(*ObjectVal)
	require.True(t, ok, "expected ObjectVal, got %T", v)
	tag, ok := obj.Fields["tag"].(*StringVal)
	require.True(t, ok, "expected tag field to be String")
	return tag.V
}

func Test_EffectStack_Resolve_HitsTopMostHandler(t *testing.T) {
	s := NewEffectStack()
	s.Push(EffectHandler{EffectName: "X", Provider: makeProvider("inner")})
	s.Push(EffectHandler{EffectName: "X", Provider: makeProvider("outer")})

	v, ok := s.Resolve("X")
	require.True(t, ok)
	assert.Equal(t, "outer", providerTag(t, v))
}

func Test_EffectStack_Resolve_AfterPop_FallsBackToInner(t *testing.T) {
	s := NewEffectStack()
	s.Push(EffectHandler{EffectName: "X", Provider: makeProvider("inner")})
	s.Push(EffectHandler{EffectName: "X", Provider: makeProvider("outer")})

	// Prime any cache by resolving once.
	_, _ = s.Resolve("X")

	s.Pop()

	v, ok := s.Resolve("X")
	require.True(t, ok)
	assert.Equal(t, "inner", providerTag(t, v),
		"after popping outer, resolve must return inner — cache stale otherwise")
}

func Test_EffectStack_Resolve_CacheInvalidatedOnPush(t *testing.T) {
	s := NewEffectStack()
	s.Push(EffectHandler{EffectName: "X", Provider: makeProvider("first")})
	_, _ = s.Resolve("X") // prime cache

	s.Push(EffectHandler{EffectName: "X", Provider: makeProvider("override")})

	v, ok := s.Resolve("X")
	require.True(t, ok)
	assert.Equal(t, "override", providerTag(t, v),
		"new push must invalidate cache so override wins")
}

func Test_EffectStack_Resolve_MissReturnsFalse(t *testing.T) {
	s := NewEffectStack()
	v, ok := s.Resolve("Unknown")
	assert.False(t, ok)
	assert.Nil(t, v)
}

func Test_EffectStack_Resolve_MissDoesNotPoisonCache(t *testing.T) {
	s := NewEffectStack()
	// Miss first (cache might store a sentinel for fast negative lookup).
	_, ok := s.Resolve("Later")
	require.False(t, ok)

	// Now push a real handler.
	s.Push(EffectHandler{EffectName: "Later", Provider: makeProvider("real")})

	v, ok := s.Resolve("Later")
	require.True(t, ok)
	assert.Equal(t, "real", providerTag(t, v),
		"prior miss must not poison cache — a Push always invalidates")
}

// ---------------------------------------------------------------------------
// Benchmarks (run with `go test -bench=. -benchmem ./interpreter/`)
// ---------------------------------------------------------------------------

func Benchmark_EffectResolve_DeepStack(b *testing.B) {
	// Realistic stack shape: stdlib effect (JSON) installed first at the
	// bottom, then ~20 user-level handlers stacked on top. Resolving JSON
	// from this position is the O(N) walk the cache is designed to skip.
	s := NewEffectStack()
	s.Push(EffectHandler{EffectName: "JSON", Provider: makeProvider("json")})
	for range 20 {
		s.Push(EffectHandler{EffectName: "noise", Provider: makeProvider("n")})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = s.Resolve("JSON")
	}
}

func Benchmark_EffectResolve_AfterPushPop(b *testing.B) {
	s := NewEffectStack()
	s.Push(EffectHandler{EffectName: "JSON", Provider: makeProvider("base")})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Push(EffectHandler{EffectName: "JSON", Provider: makeProvider("scoped")})
		_, _ = s.Resolve("JSON")
		s.Pop()
	}
}

// Benchmark_EffectResolve_ManyMisses measures the impact of resolving for
// effects that aren't in the cache — should still be a single map lookup.
func Benchmark_EffectResolve_ManyMisses(b *testing.B) {
	s := NewEffectStack()
	s.Push(EffectHandler{EffectName: "JSON", Provider: makeProvider("json")})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = s.Resolve("NotInStack")
	}
}
