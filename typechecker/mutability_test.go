package typechecker

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func checkErrorsExactly(t *testing.T, src string, want ...string) {
	t.Helper()
	assert.Equal(t, want, CheckSource(src).Errors)
}

func TestChecker_ReassignLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x = 1\n  x = 2\n}",
		"cannot assign to immutable binding 'x'")
}

func TestChecker_PlusAssignLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x = 1\n  x += 2\n}",
		"cannot assign to immutable binding 'x'")
}

func TestChecker_MinusAssignLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x = 1\n  x -= 2\n}",
		"cannot assign to immutable binding 'x'")
}

func TestChecker_ReassignTypedLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x: Int = 1\n  x = 2\n}",
		"cannot assign to immutable binding 'x'")
}

func TestChecker_ReassignLetFromInnerBlock_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let found = 0\n  for i in [1, 2] {\n    if i == 2 { found = i }\n  }\n}",
		"cannot assign to immutable binding 'found'")
}

func TestChecker_ReassignLetFromClosure_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let n = 0\n  let bump = fn() { n = 1 }\n}",
		"cannot assign to immutable binding 'n'")
}

func TestChecker_ReassignFunctionParameter_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn f(n: Int) -> Int {\n  n = n + 1\n  n\n}",
		"cannot assign to immutable binding 'n'")
}

func TestChecker_ReassignLambdaParameter_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let f = fn(n: Int) { n = 2 }\n}",
		"cannot assign to immutable binding 'n'")
}

func TestChecker_ReassignDestructuredLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let [a, b] = [1, 2]\n  a = 3\n}",
		"cannot assign to immutable binding 'a'")
}

func TestChecker_ReassignMatchArmBinding_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let r = Option.Some(value: 1)\n  match r {\n    Some(v) => { v = 2 },\n    _ => 0\n  }\n}",
		"cannot assign to immutable binding 'v'")
}

func TestChecker_ReassignTopLevelLetFromFunction_IsError(t *testing.T) {
	checkErrorsExactly(t, "let limit = 10\nfn main() {\n  limit = 20\n}",
		"cannot assign to immutable binding 'limit'")
}

func TestChecker_ReassignMut_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  mut x = 1\n  x = 2\n  x += 3\n  x -= 1\n}")
}

func TestChecker_ReassignMutFromClosure_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut n = 0\n  let bump = fn() { n = n + 1 }\n}",
		"cannot assign to captured binding 'n' inside a closure")
}

func TestChecker_ReassignTopLevelMutFromFunction_IsAllowed(t *testing.T) {
	checkOK(t, "mut hits = 0\nfn main() {\n  hits = hits + 1\n}")
}

func TestChecker_ReassignForVariable_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  for i in [1, 2] {\n    i = i + 1\n  }\n}")
}

func TestChecker_ShadowLetWithMutInInnerBlock_AllowsAssignment(t *testing.T) {
	checkOK(t, "fn main() {\n  let x = 1\n  if true {\n    mut x = 2\n    x = 3\n  }\n}")
}

func TestChecker_ReassignValLet_KeepsValError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x: val Int = 42\n  x = 10\n}",
		"cannot assign to val binding 'x'")
}

func TestChecker_AssignObjectFieldThroughLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "object Box { n: Int }\nfn main() {\n  let b = Box { n: 1 }\n  b.n = 2\n}",
		"cannot assign to immutable binding 'b'")
}

func TestChecker_AssignObjectFieldThroughMut_IsAllowed(t *testing.T) {
	checkOK(t, "object Box { n: Int }\nfn main() {\n  mut b = Box { n: 1 }\n  b.n = 2\n}")
}
