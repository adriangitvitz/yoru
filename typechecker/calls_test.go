package typechecker

import "testing"

func TestChecker_CallWithTooFewArguments_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn two(a: Int, b: Int) -> Int { a + b }\nfn main() {\n  two(1)\n}",
		"function 'two' expects 2 arguments, got 1")
}

func TestChecker_CallWithTooManyArguments_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn two(a: Int, b: Int) -> Int { a + b }\nfn main() {\n  two(1, 2, 3)\n}",
		"function 'two' expects 2 arguments, got 3")
}

func TestChecker_CallOneParameterFunctionWithNone_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn one(a: Int) -> Int { a }\nfn main() {\n  one()\n}",
		"function 'one' expects 1 argument, got 0")
}

func TestChecker_CallWithDefaultsOutsideRange_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn page(q: String, limit: Int = 10) -> Int { limit }\nfn main() {\n  page()\n  page(\"a\", 5, 6)\n}",
		"function 'page' expects 1 to 2 arguments, got 0",
		"function 'page' expects 1 to 2 arguments, got 3")
}

func TestChecker_CallWithDefaultsInsideRange_IsAllowed(t *testing.T) {
	checkOK(t, "fn page(q: String, limit: Int = 10) -> Int { limit }\nfn main() {\n  page(\"a\")\n  page(\"a\", 5)\n}")
}

func TestChecker_CallWithArgumentOfWrongType_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn one(a: Int) -> Int { a }\nfn main() {\n  one(\"s\")\n}",
		"argument 1 of 'one': expected Int, got String")
}

func TestChecker_CallWithSecondArgumentOfWrongType_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn receipt(label: String, cents: Int) -> String { label }\nfn main() {\n  receipt(\"total\", 43.5)\n}",
		"argument 2 of 'receipt': expected Int, got Float")
}

func TestChecker_NamedArguments_AreMatchedByName(t *testing.T) {
	checkOK(t, "fn page(q: String, limit: Int = 10) -> Int { limit }\nfn main() {\n  page(limit: 5, q: \"a\")\n  page(\"a\", limit: 5)\n}")
}

func TestChecker_NamedArgumentOfWrongType_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn page(q: String, limit: Int = 10) -> Int { limit }\nfn main() {\n  page(q: \"a\", limit: \"5\")\n}",
		"argument 'limit' of 'page': expected Int, got String")
}

func TestChecker_UnknownNamedArgument_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn page(q: String, limit: Int = 10) -> Int { limit }\nfn main() {\n  page(q: \"a\", size: 5)\n}",
		"function 'page' has no parameter 'size'")
}

func TestChecker_MissingRequiredNamedArgument_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn page(q: String, limit: Int = 10) -> Int { limit }\nfn main() {\n  page(limit: 5)\n}",
		"function 'page' is missing argument 'q'")
}

func TestChecker_ArgumentOfUnknownType_IsAllowed(t *testing.T) {
	checkOK(t, "fn one(a: Int) -> Int { a }\nfn main() {\n  let xs = [1]\n  one(xs[0])\n}")
}

func TestChecker_CallUndefinedFunction_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  println(nope(1))\n}",
		"undefined function 'nope'")
}

func TestChecker_CallBuiltin_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  println(to_string(len([1])))\n}")
}

func TestChecker_CallLocalLambda_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let inc = fn(x: Int) -> Int { x + 1 }\n  inc(1)\n}")
}

func TestChecker_LocalBindingShadowsGlobalFunction(t *testing.T) {
	checkOK(t, "fn two(a: Int, b: Int) -> Int { a + b }\nfn main() {\n  let two = fn(x: Int) -> Int { x }\n  two(1)\n}")
}

func TestChecker_CallUndefinedUppercaseName_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let v = Something(1)\n}", "undefined function 'Something'")
}

func TestChecker_FunctionUsedAsValue_IsAllowed(t *testing.T) {
	checkOK(t, "fn two(a: Int, b: Int) -> Int { a + b }\nfn main() {\n  let f = two\n  f(1, 2)\n}")
}

func TestChecker_BuiltinUsedAsValue_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let say = println\n  say(\"x\")\n}")
}

func TestChecker_UndefinedNameUsedAsValue_IsStillError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let f = nope\n}",
		"undefined variable 'nope'")
}

func TestChecker_CallResultTypeComesFromDeclaration(t *testing.T) {
	checkErrorsExactly(t, "fn label() -> String { \"x\" }\nfn main() {\n  let n = label() + 1\n}",
		"operator '+' cannot be applied to String and Int")
}
