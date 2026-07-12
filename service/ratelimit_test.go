package service

import (
	"bytes"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func loadRateLimitInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	rlSrc, err := os.ReadFile("ratelimit.yr")
	require.NoError(t, err, "ratelimit.yr must exist in service/")

	l := lexer.New(string(rlSrc))
	p := parser.New(l)
	prog := p.ParseProgram()
	require.Empty(t, p.Errors(), "parse errors in ratelimit.yr: %v", p.Errors())

	interp := interpreter.NewInterpreter()
	stdlib.InstallAll(interp, &bytes.Buffer{})
	_, err = interp.EvalProgram(prog)
	require.NoError(t, err)
	return interp
}

func spawnLimiter(t *testing.T, interp *interpreter.Interpreter, rpm int64) interpreter.Value {
	t.Helper()
	fnVal, ok := interp.Env().Get("make_rate_limiter")
	require.True(t, ok)
	fn := fnVal.(*interpreter.FunctionVal)
	result, err := interp.CallFunctionWithValues(fn, map[string]interpreter.Value{
		"rpm": &interpreter.IntVal{V: rpm},
	})
	require.NoError(t, err)
	return result
}

func askAllow(t *testing.T, interp *interpreter.Interpreter, limiter interpreter.Value) bool {
	t.Helper()
	result, err := interp.AskActor(limiter, "Allow", nil)
	require.NoError(t, err)
	bv, ok := result.(*interpreter.BoolVal)
	require.True(t, ok, "Allow should return Bool, got %T: %s", result, result.Inspect())
	return bv.V
}

func askReset(t *testing.T, interp *interpreter.Interpreter, limiter interpreter.Value) {
	t.Helper()
	_, err := interp.AskActor(limiter, "Reset", nil)
	require.NoError(t, err)
}

// ---------------------------------------------------------------------------
// RATE LIMITER TESTS (Tests 40-47)
// ---------------------------------------------------------------------------

func TestRateLimiter_AllowsUnderLimit(t *testing.T) {
	interp := loadRateLimitInterp(t)
	limiter := spawnLimiter(t, interp, 60)
	// 10 rapid Allow messages should all be true (burst absorbs)
	for i := range 10 {
		assert.True(t, askAllow(t, interp, limiter), "allow %d should be true", i)
	}
}

func TestRateLimiter_BlocksWhenExhausted(t *testing.T) {
	interp := loadRateLimitInterp(t)
	limiter := spawnLimiter(t, interp, 2)
	assert.True(t, askAllow(t, interp, limiter))
	assert.True(t, askAllow(t, interp, limiter))
	assert.False(t, askAllow(t, interp, limiter), "third Allow should be blocked")
}

func TestRateLimiter_Refills_OverTime(t *testing.T) {
	interp := loadRateLimitInterp(t)
	// rpm=60 means 1 token per second. Start with 1 token, exhaust it.
	limiter := spawnLimiter(t, interp, 60)
	// Exhaust all 60 tokens
	for range 60 {
		askAllow(t, interp, limiter)
	}
	assert.False(t, askAllow(t, interp, limiter), "should be exhausted")

	// Sleep 1.1s to allow refill (60 rpm = 1/sec → 1.1s → ~1 token)
	time.Sleep(1100 * time.Millisecond)
	assert.True(t, askAllow(t, interp, limiter), "should have refilled after 1.1s")
}

func TestRateLimiter_Reset_RestoresTokens(t *testing.T) {
	interp := loadRateLimitInterp(t)
	limiter := spawnLimiter(t, interp, 2)
	askAllow(t, interp, limiter)
	askAllow(t, interp, limiter)
	assert.False(t, askAllow(t, interp, limiter))

	askReset(t, interp, limiter)
	assert.True(t, askAllow(t, interp, limiter), "should allow after reset")
}

func TestRateLimiter_PerActor_Isolation(t *testing.T) {
	interp := loadRateLimitInterp(t)
	limiter1 := spawnLimiter(t, interp, 1)
	limiter2 := spawnLimiter(t, interp, 1)

	// Exhaust first
	assert.True(t, askAllow(t, interp, limiter1))
	assert.False(t, askAllow(t, interp, limiter1))

	// Second should still work
	assert.True(t, askAllow(t, interp, limiter2))
}

func TestRateLimiter_ConcurrentMessages_RaceClean(t *testing.T) {
	interp := loadRateLimitInterp(t)
	limiter := spawnLimiter(t, interp, 100)

	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			for range 10 {
				_, err := interp.AskActor(limiter, "Allow", nil)
				assert.NoError(t, err)
			}
		})
	}
	wg.Wait()
}

func TestRateLimiter_NeverExceedsMaxTokens(t *testing.T) {
	interp := loadRateLimitInterp(t)
	limiter := spawnLimiter(t, interp, 2)

	// Sleep to accumulate refill time, then check we can only use max_tokens
	time.Sleep(200 * time.Millisecond)
	allowed := 0
	for range 10 {
		if askAllow(t, interp, limiter) {
			allowed++
		}
	}
	assert.LessOrEqual(t, allowed, 2, "should never exceed max_tokens")
}

func TestRateLimiter_ITPGuarantee(t *testing.T) {
	interp := loadRateLimitInterp(t)
	limiter := spawnLimiter(t, interp, 10)

	var allowed atomic.Int64
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			result, err := interp.AskActor(limiter, "Allow", nil)
			if err == nil {
				if bv, ok := result.(*interpreter.BoolVal); ok && bv.V {
					allowed.Add(1)
				}
			}
		})
	}
	wg.Wait()
	assert.LessOrEqual(t, allowed.Load(), int64(10), "concurrent allows must not exceed max_tokens")
}
