package typechecker

import "testing"

func TestChecker_If_NonBoolCondition(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  if 1 { println(\"a\") }\n}", "condition of 'if' must be Bool, got Int")
}

func TestChecker_While_NonBoolCondition(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut i = 3\n  while i { i -= 1 }\n}", "condition of 'while' must be Bool, got Int")
}

func TestChecker_If_BranchesDisagree(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x = if true { \"a\" } else { 1 }\n}", "if branches have different types: String and Int")
}

func TestChecker_If_WithoutElse_HasNoValue(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> Int {\n  if false { 1 }\n}", "must return Int but body may not return a value")
}

func TestChecker_If_StatementBranchesMayDiffer(t *testing.T) {
	checkOK(t, "fn main() {\n  mut n = 0\n  if true { println(\"a\") } else { n = 1 }\n}")
}

func TestChecker_Logical_NonBoolOperand(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let b = 1 && true\n}", "operator '&&' cannot be applied to Int and Bool")
}

func TestChecker_Not_NonBool(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let b = !5\n}", "operator '!' cannot be applied to Int")
}

func TestChecker_ForIn_NonIterable(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  for x in 5 { println(x) }\n}", "for-in requires a list, got Int")
}

func TestChecker_Break_OutsideLoop(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  break\n}", "'break' outside loop")
}

func TestChecker_Continue_InLambdaInsideLoop_IsOutsideLoop(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  for x in [1] {\n    let f = fn() => { continue }\n  }\n}", "'continue' outside loop")
}

func TestChecker_BreakInMatchArmInsideLoop_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  for n in range(3) {\n    match n {\n      1 => break\n      _ => println(n)\n    }\n  }\n}")
}

func TestChecker_SameErrorReportedOnce(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> Int {\n  return \"x\"\n}", "return type mismatch: expected Int, got String")
}
