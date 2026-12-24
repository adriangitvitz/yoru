package typechecker

import "testing"

func TestChecker_Try_InIntFunction(t *testing.T) {
	checkErrorsExactly(t, "fn bad(s: String) -> Int {\n  let n = parse_int(s)?\n  n + 1\n}",
		"'?' needs 'bad' to return Result or Option, but it returns Int")
}

func TestChecker_Try_InMain(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let n = parse_int(\"x\")?\n  println(n)\n}",
		"'?' needs 'main' to return Result or Option, but it returns nothing")
}

func TestChecker_Try_AtTopLevel(t *testing.T) {
	checkErrorsExactly(t, "let n = parse_int(\"x\")?", "'?' used outside a function")
}

func TestChecker_Try_InResultFunction_IsAllowed(t *testing.T) {
	checkOK(t, "fn f(s: String) -> Result[Int, Error] {\n  let n = parse_int(s)?\n  Ok(n * 2)\n}")
}

func TestChecker_Try_InLambdaInsideMain_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let g = fn(s: String) => { parse_int(s)? + 1 }\n  println(g(\"4\"))\n}")
}

func TestChecker_Try_OnPlainValue_IsAllowedAnywhere(t *testing.T) {
	checkOK(t, "fn f() -> Int {\n  let q = (10 / 2)?\n  q\n}")
}

func TestChecker_ShortConstructors_AreKnown(t *testing.T) {
	checkOK(t, "fn main() {\n  let a = Ok(1)\n  let b = Err(\"x\")\n  let c = Some(2)\n  let d = None\n}")
}

func TestChecker_UnknownUppercaseCall(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let a = Foo(1)\n}", "undefined function 'Foo'")
}

func TestChecker_EnumFieldNotOnAnyVariant(t *testing.T) {
	checkErrorsExactly(t, "enum AppError {\n  NotFound(id: String)\n}\nfn f(e: AppError) -> String {\n  e.kind\n}",
		"AppError has no field 'kind'")
}

func TestChecker_FieldOnPrimitive(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let c = \"ab\".char_at(1)\n}", "String has no field 'char_at'")
}

func TestChecker_NonTailReturn_IsChecked(t *testing.T) {
	checkErrorsExactly(t, "fn f(c: Bool) -> Int {\n  if c { return \"x\" }\n  1\n}", "return type mismatch: expected Int, got String")
}

func TestChecker_ReturnInLambda_UsesLambdaType(t *testing.T) {
	checkOK(t, "fn outer() -> String {\n  let g = fn(x: Int) -> Int { return x * 2 }\n  to_string(g(4))\n}")
}
