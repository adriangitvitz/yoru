package typechecker

import "testing"

func TestChecker_ListIndex_HasElementType(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let ys = [1, 2]\n  let s = ys[0] + \"s\"\n}",
		"operator '+' cannot be applied to Int and String")
}

func TestChecker_ListIndex_ElementTypeFeedsAnnotation(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let ys = [\"a\"]\n  let n: Int = ys[0]\n}",
		"type mismatch: expected Int, got String")
}

func TestChecker_HeterogeneousListLiteral_HasUnknownElementType(t *testing.T) {
	checkOK(t, "fn main() {\n  let params = [\"ada\", 36]\n  let a = params[0] + 1\n  let b = params[1] + \"x\"\n}")
}

func TestChecker_NestedListLiteral_IsFine(t *testing.T) {
	checkOK(t, "fn main() {\n  let g = [[1, 2], [3]]\n  let e = [[], [1]]\n}")
}

func TestChecker_IndexAssign_OnLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let zs = [1, 2]\n  zs[0] = 5\n}",
		"cannot assign to immutable binding 'zs'")
}

func TestChecker_IndexAssign_OnMut_IsFine(t *testing.T) {
	checkOK(t, "fn main() {\n  mut zs = [1, 2]\n  zs[0] = 5\n  mut g = [[1]]\n  g[0][0] += 1\n}")
}

func TestChecker_IndexAssign_WrongElementType_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut zs = [1, 2]\n  zs[0] = \"x\"\n}",
		"type mismatch: expected Int, got String")
}

func TestChecker_Find_ReturnsOptionOfElement(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let n: Int = find([1, 2], fn(x: Int) => x > 1) ?? \"none\"\n}",
		"fallback of '??' must be Int, got String")
	checkOK(t, "fn main() {\n  let n: Int = find([1, 2], fn(x: Int) => x > 1) ?? 0\n}")
}
