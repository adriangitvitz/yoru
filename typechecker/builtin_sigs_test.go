package typechecker

import "testing"

func TestChecker_Builtin_ReturnTypeFeedsAnnotation(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let n: String = len(\"a\")\n}",
		"type mismatch: expected String, got Int")
}

func TestChecker_Builtin_Arity(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let n = len(\"a\", \"b\")\n}",
		"function 'len' expects 1 argument, got 2")
	checkErrorsExactly(t, "fn main() {\n  let s = replace(\"a\", \"b\")\n}",
		"function 'replace' expects 3 arguments, got 2")
	checkErrorsExactly(t, "fn main() {\n  let r = range()\n}",
		"function 'range' expects 1 to 2 arguments, got 0")
}

func TestChecker_Builtin_ArgumentType(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let s = uppercase(1)\n}",
		"argument 1 of 'uppercase': expected String, got Int")
	checkErrorsExactly(t, "fn main() {\n  let c = char_at(\"abc\", \"1\")\n}",
		"argument 2 of 'char_at': expected Int, got String")
}

func TestChecker_Builtin_StringResultInArithmetic(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x = to_string(1) + 1\n}",
		"operator '+' cannot be applied to String and Int")
}

func TestChecker_Builtin_ParseIntFallback_IsInt(t *testing.T) {
	checkOK(t, "fn main() {\n  let n: Int = parse_int(\"4\") ?? 0\n  println(n + 1)\n}")
}

func TestChecker_Builtin_NumericResults(t *testing.T) {
	checkOK(t, "fn main() {\n  let a: Float = sqrt(16)\n  let b: Int = floor(2.5)\n  let c: Float = abs(-1.5)\n  let d: Int = max(1, 2)\n  let e: Float = pow(2, 3)\n}")
	checkErrorsExactly(t, "fn main() {\n  let a: Int = abs(-1.5)\n}",
		"type mismatch: expected Int, got Float")
}

func TestChecker_Builtin_LocalBindingShadowsBuiltin(t *testing.T) {
	checkOK(t, "fn main() {\n  let len = fn(a: Int, b: Int) => a + b\n  println(len(1, 2))\n}")
}

func TestChecker_Builtin_MinMaxMixedTypes_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let m = max(1, 2.5)\n}",
		"argument 2 of 'max': expected Int, got Float")
}
