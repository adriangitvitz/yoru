package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_Break_ExitsWhileLoop(t *testing.T) {
	src := `
mut i = 0
while i < 100 {
  if i == 3 { break }
  i = i + 1
}
i
`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func Test_Break_ExitsForInLoop(t *testing.T) {
	src := `
mut sum = 0
for n in [1, 2, 3, 99, 4] {
  if n == 99 { break }
  sum = sum + n
}
sum
`
	assert.Equal(t, int64(6), evalInt(t, src))
}

func Test_Continue_SkipsIterationInWhile(t *testing.T) {
	src := `
mut i = 0
mut sum = 0
while i < 10 {
  i = i + 1
  if i % 2 == 1 { continue }
  sum = sum + i
}
sum
`
	assert.Equal(t, int64(30), evalInt(t, src))
}

func Test_Continue_SkipsIterationInForIn(t *testing.T) {
	src := `
mut sum = 0
for n in [1, 2, 3, 4, 5, 6] {
  if n % 2 == 1 { continue }
  sum = sum + n
}
sum
`
	assert.Equal(t, int64(12), evalInt(t, src))
}

func Test_Break_AffectsOnlyInnermostLoop(t *testing.T) {
	src := `
mut total = 0
for i in [10, 20, 30] {
  for j in [1, 2, 3] {
    if j == 2 { break }
    total = total + 1
  }
}
total
`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func Test_Continue_InNestedLoop_LeavesOuterIntact(t *testing.T) {
	src := `
mut count = 0
for i in [1, 2, 3] {
  for j in [1, 2, 3] {
    if j == 2 { continue }
    count = count + 1
  }
}
count
`
	assert.Equal(t, int64(6), evalInt(t, src))
}

func Test_Break_InFunctionBody_InsideLoop(t *testing.T) {
	src := `
fn find_first_match(xs: [Int], target: Int) -> Int {
  mut found = -1
  mut idx = 0
  for n in xs {
    if n == target {
      found = idx
      break
    }
    idx = idx + 1
  }
  found
}
find_first_match([5, 10, 15, 20], 15)
`
	assert.Equal(t, int64(2), evalInt(t, src))
}

func Test_BreakOutsideLoop_Panics(t *testing.T) {
	src := `
fn bad() {
  break
}
bad()
`
	assert.PanicsWithValue(t, "runtime error: 'break' outside loop", func() {
		_, _ = NewInterpreter().EvalSourceRaw(src)
	})
}

func Test_ContinueOutsideLoop_Panics(t *testing.T) {
	src := `
fn bad() {
  continue
}
bad()
`
	assert.PanicsWithValue(t, "runtime error: 'continue' outside loop", func() {
		_, _ = NewInterpreter().EvalSourceRaw(src)
	})
}
