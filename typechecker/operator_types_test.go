package typechecker

import "testing"

func TestChecker_StringPlusInt_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let s = \"v\" + 1\n}",
		"operator '+' cannot be applied to String and Int")
}

func TestChecker_IntPlusString_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let s = 1 + \"v\"\n}",
		"operator '+' cannot be applied to Int and String")
}

func TestChecker_StringMinusInt_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let s = \"v\" - 1\n}",
		"operator '-' cannot be applied to String and Int")
}

func TestChecker_IntPlusFloat_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x = 1 + 2.5\n}",
		"operator '+' cannot be applied to Int and Float")
}

func TestChecker_IntDividedByFloat_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let x = 7 / 2.0\n}",
		"operator '/' cannot be applied to Int and Float")
}

func TestChecker_IntParamDividedByFloatInIntFunction_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn half(n: Int) -> Int {\n  n / 2.0\n}",
		"operator '/' cannot be applied to Int and Float")
}

func TestChecker_StringMinusString_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let s = \"ab\" - \"b\"\n}",
		"operator '-' cannot be applied to String and String")
}

func TestChecker_BoolPlusBool_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let b = true + false\n}",
		"operator '+' cannot be applied to Bool and Bool")
}

func TestChecker_IntLessThanFloat_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let price = 10\n  if price > 9.99 { println(\"expensive\") }\n}",
		"operator '>' cannot be applied to Int and Float")
}

func TestChecker_IntEqualsFloat_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let same = 1 == 1.0\n}",
		"operator '==' cannot be applied to Int and Float")
}

func TestChecker_IntNotEqualsString_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let diff = 1 != \"1\"\n}",
		"operator '!=' cannot be applied to Int and String")
}

func TestChecker_PlusAssignStringToInt_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut n = 1\n  n += \"s\"\n}",
		"operator '+=' cannot be applied to Int and String")
}

func TestChecker_MinusAssignFloatToInt_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut n = 1\n  n -= 0.5\n}",
		"operator '-=' cannot be applied to Int and Float")
}

func TestChecker_MismatchInsideReturnedExpression_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn receipt(cents: Int) -> String {\n  return \"total: \" + cents\n}",
		"operator '+' cannot be applied to String and Int")
}

func TestChecker_SameTypeArithmetic_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let a = 1 + 2 - 3 * 4 / 5 % 6\n  let b = 1.5 + 2.5 - 0.5 * 2.0 / 4.0 % 3.0\n  let c = \"a\" + \"b\"\n}")
}

func TestChecker_SameTypeComparisons_AreAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let a = 1 < 2\n  let b = 1.5 >= 2.5\n  let c = \"a\" <= \"b\"\n  let d = true == false\n  let e = [1] == [2]\n}")
}

func TestChecker_ExplicitConversionBeforeMixing_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let cents = 1999\n  let taxed = round(float(cents) * 1.16)\n  let line = \"total: \" + to_string(cents)\n}")
}

func TestChecker_ComparisonWithNil_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let n = 1\n  let a = n == nil\n  let b = nil != n\n}")
}

func TestChecker_OperandOfUnknownType_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let m = Map.of(\"a\", 1)\n  let a = m.get(\"a\") + 1\n  let b = \"n=\" + m.get(\"a\")\n}")
}

func TestChecker_IntExpressionResultTypeFeedsLaterChecks(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let n = 2 * 3\n  let s = n + \"x\"\n}",
		"operator '+' cannot be applied to Int and String")
}
