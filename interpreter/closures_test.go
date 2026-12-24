package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClosure_AssignCapturedBinding_Panics(t *testing.T) {
	src := "mut n = 1\nlet bump = fn() => { n = n + 1 }\nbump()\nn"
	evalPanicExactly(t, src, "runtime error: cannot assign to captured binding 'n' inside a closure")
}

func TestClosure_CompoundAssignCapturedBinding_Panics(t *testing.T) {
	src := "fn main() {\n  mut total = 0\n  let add = fn(x: Int) => { total += x }\n  add(2)\n}\nmain()"
	evalPanicExactly(t, src, "runtime error: cannot assign to captured binding 'total' inside a closure")
}

func TestClosure_AssignOwnLocal_IsAllowed(t *testing.T) {
	src := "let f = fn() => {\n  mut k = 1\n  k = k + 1\n  k\n}\nf()"
	assert.Equal(t, &IntVal{V: 2}, evalRawLast(t, src))
}

func TestClosure_ReadsCapturedMutByReference(t *testing.T) {
	src := "mut n = 1\nlet read = fn() => n\nn = 5\nread()"
	assert.Equal(t, &IntVal{V: 5}, evalRawLast(t, src))
}

func TestClosure_NamedFunctionMayAssignTopLevelMut(t *testing.T) {
	src := "mut count = 0\nfn bump() { count += 1 }\nbump()\nbump()\ncount"
	assert.Equal(t, &IntVal{V: 2}, evalRawLast(t, src))
}

func TestClosure_LetBoundLambdaCanRecurse(t *testing.T) {
	src := "let fib = fn(n: Int) -> Int { if n < 2 { n } else { fib(n - 1) + fib(n - 2) } }\nfib(10)"
	assert.Equal(t, &IntVal{V: 55}, evalRawLast(t, src))
}
