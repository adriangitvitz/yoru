package typechecker

import "testing"

func TestChecker_AssignStringToIntMut_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut n = 1\n  n = \"s\"\n}",
		"type mismatch: expected Int, got String")
}

func TestChecker_AssignStringToAnnotatedIntMut_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut m: Int = 1\n  m = \"s\"\n}",
		"type mismatch: expected Int, got String")
}

func TestChecker_AssignFloatToIntMut_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut n = 1\n  n = 2.5\n}",
		"type mismatch: expected Int, got Float")
}

func TestChecker_AssignFunctionResultOfWrongType_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn label() -> String { \"x\" }\nfn main() {\n  mut n = 1\n  n = label()\n}",
		"type mismatch: expected Int, got String")
}

func TestChecker_AssignListOfOtherElementType_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut xs = [1, 2]\n  xs = [\"a\"]\n}",
		"type mismatch: expected [Int], got [String]")
}

func TestChecker_AssignWrongTypeToTopLevelMut_IsError(t *testing.T) {
	checkErrorsExactly(t, "mut hits: Int = 0\nfn main() {\n  hits = \"many\"\n}",
		"type mismatch: expected Int, got String")
}

func TestChecker_AssignNilToIntMut_IsError(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut n = 1\n  n = nil\n}",
		"type mismatch: expected Int, got Nil")
}

func TestChecker_AssignSameType_IsAllowed(t *testing.T) {
	checkOK(t, "fn line_total(q: Int) -> Int { q * 2 }\nfn main() {\n  mut total = 0\n  total = total + line_total(3)\n  total = 7\n}")
}

func TestChecker_AssignToMutInitialisedWithNil_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  mut last = nil\n  last = 5\n  last = \"five\"\n}")
}

func TestChecker_AssignToMutInitialisedWithEmptyList_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  mut xs = []\n  xs = [1, 2]\n}")
}

func TestChecker_AssignEmptyListToTypedList_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  mut xs = [1]\n  xs = []\n}")
}

func TestChecker_AssignValueOfUnknownType_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  let xs = [1, 2]\n  mut n = 0\n  n = xs[1]\n}")
}

func TestChecker_AssignOptionVariants_IsAllowed(t *testing.T) {
	checkOK(t, "fn main() {\n  mut found = Option.None\n  found = Option.Some(value: 1)\n}")
}
