package typechecker

import "testing"

func TestChecker_TopLevelLetWithWrongAnnotation_IsError(t *testing.T) {
	checkErrorsExactly(t, "let port: Int = \"8080\"\nfn main() {}",
		"type mismatch: expected Int, got String")
}

func TestChecker_TopLevelReassignLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "let x = 1\nx = 2\nfn main() {}",
		"cannot assign to immutable binding 'x'")
}

func TestChecker_TopLevelMixedArithmetic_IsError(t *testing.T) {
	checkErrorsExactly(t, "let s = \"v\" + 1\nfn main() {}",
		"operator '+' cannot be applied to String and Int")
}

func TestChecker_TopLevelUndefinedCall_IsError(t *testing.T) {
	checkErrorsExactly(t, "nope(1)\nfn main() {}",
		"undefined function 'nope'")
}

func TestChecker_TopLevelDuplicateLet_IsError(t *testing.T) {
	checkErrorsExactly(t, "let x = 1\nlet x = \"a\"\nfn main() {}",
		"'x' already declared in this scope")
}

func TestChecker_TopLevelMutAssignedWrongType_IsError(t *testing.T) {
	checkErrorsExactly(t, "mut hits = 0\nhits = \"many\"\nfn main() {}",
		"type mismatch: expected Int, got String")
}

func TestChecker_TopLevelLetTypeFlowsIntoFunctionBodies(t *testing.T) {
	checkErrorsExactly(t, "let tax_percent = 16\nfn label(s: String) -> String {\n  s + tax_percent\n}",
		"operator '+' cannot be applied to String and Int")
}

func TestChecker_TopLevelLetUsedBeforeItsLineInAFunction_IsAllowed(t *testing.T) {
	checkOK(t, "fn with_tax(cents: Int) -> Int {\n  cents + cents * tax_percent / 100\n}\nlet tax_percent = 16")
}

func TestChecker_TopLevelEffects_AreAllowed(t *testing.T) {
	checkOK(t, "let body = JSON.encode([1])\nlet present = FS.exists(\"/tmp\")\nfn main() {}")
}

func TestChecker_TopLevelEffects_DoNotLeakIntoMain(t *testing.T) {
	checkOK(t, "let body = JSON.encode([1])\nfn main() {\n  println(\"x\")\n}")
}

func TestChecker_TopLevelWellTypedStatements_AreAllowed(t *testing.T) {
	checkOK(t, "let tax_percent = 16\nmut hits = 0\nhits = hits + 1\nprintln(to_string(tax_percent))\nfn main() {}")
}

func TestChecker_TopLevelExportedLet_IsDeclared(t *testing.T) {
	checkOK(t, "export let x = 42\nprintln(to_string(x))")
}

func TestChecker_TopLevelExportedLet_IsImmutable(t *testing.T) {
	checkErrorsExactly(t, "export let x = 42\nx = 1",
		"cannot assign to immutable binding 'x'")
}

func TestChecker_HostGlobals_AreKnownNames(t *testing.T) {
	res := CheckSourceWithHostGlobals("explode()\nlet v = config\nfn f() { explode() }", []string{"explode", "config"})
	if len(res.Errors) > 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
}

func TestChecker_HostGlobal_DoesNotShadowDeclaredFunction(t *testing.T) {
	res := CheckSourceWithHostGlobals("fn two(a: Int, b: Int) -> Int { a + b }\ntwo(1)", []string{"two"})
	if len(res.Errors) != 1 || res.Errors[0] != "function 'two' expects 2 arguments, got 1" {
		t.Fatalf("got %v", res.Errors)
	}
}
