package typechecker

import "testing"

const statusDecl = "enum Status {\n  Active(score: Int)\n  Pending\n  Inactive(reason: String)\n}\n"

func inMain(body string) string { return statusDecl + "fn main() {\n" + body + "\n}" }

func TestChecker_Enum_UnknownVariant(t *testing.T) {
	checkErrorsExactly(t, inMain("  let s = Status.Nope"), "enum 'Status' has no variant 'Nope'")
}

func TestChecker_Enum_UnknownField(t *testing.T) {
	checkErrorsExactly(t, inMain("  let s = Status.Active(points: 1)"), "variant 'Status.Active' has no field 'points'")
}

func TestChecker_Enum_MissingField(t *testing.T) {
	checkErrorsExactly(t, inMain("  let s = Status.Active()"), "variant 'Status.Active' is missing field 'score'")
}

func TestChecker_Enum_BareVariantWithFields(t *testing.T) {
	checkErrorsExactly(t, inMain("  let s = Status.Active"), "variant 'Status.Active' is missing field 'score'")
}

func TestChecker_Enum_WrongFieldType(t *testing.T) {
	checkErrorsExactly(t, inMain("  let s = Status.Active(score: \"hi\")"), "field 'score' of 'Status.Active': expected Int, got String")
}

func TestChecker_Enum_TooManyFields(t *testing.T) {
	checkErrorsExactly(t, inMain("  let s = Status.Pending(1)"), "variant 'Status.Pending' expects 0 fields, got 1")
}

func TestChecker_Enum_ConstructionHasEnumType(t *testing.T) {
	checkErrorsExactly(t, inMain("  let n: Int = Status.Pending"), "type mismatch: expected Int, got Status")
}

func TestChecker_Match_NonExhaustive(t *testing.T) {
	checkErrorsExactly(t, statusDecl+"fn f(s: Status) -> String {\n  match s {\n    Active(score) => \"a\"\n    Pending => \"p\"\n  }\n}",
		"non-exhaustive match on Status: missing Inactive")
}

func TestChecker_Match_GuardedArmDoesNotCover(t *testing.T) {
	checkErrorsExactly(t, statusDecl+"fn f(s: Status) -> String {\n  match s {\n    Active(score) if score > 1 => \"a\"\n    Pending => \"p\"\n    Inactive(r) => r\n  }\n}",
		"non-exhaustive match on Status: missing Active")
}

func TestChecker_Match_WildcardOrBindingIsExhaustive(t *testing.T) {
	checkOK(t, statusDecl+"fn f(s: Status) -> String {\n  match s {\n    Active(score) => \"a\"\n    _ => \"o\"\n  }\n}\nfn g(s: Status) -> String {\n  match s {\n    Pending => \"p\"\n    other => \"o\"\n  }\n}")
}

func TestChecker_Match_ResultMissingErr(t *testing.T) {
	checkErrorsExactly(t, "fn f(r: Result[Int, String]) -> Int {\n  match r {\n    Ok(v) => v\n  }\n}",
		"non-exhaustive match on Result: missing Err")
}

func TestChecker_Match_UnknownVariantPattern(t *testing.T) {
	checkErrorsExactly(t, statusDecl+"fn f(s: Status) -> String {\n  match s {\n    Activ(score) => \"a\"\n    _ => \"o\"\n  }\n}",
		"Status has no variant 'Activ'")
}

func TestChecker_Match_VariantBindingIsTyped(t *testing.T) {
	checkErrorsExactly(t, statusDecl+"fn f(s: Status) -> String {\n  match s {\n    Active(score) => score + \"x\"\n    _ => \"o\"\n  }\n}",
		"operator '+' cannot be applied to Int and String")
}

func TestChecker_Match_ResultBindingsAreTyped(t *testing.T) {
	checkErrorsExactly(t, "fn f(r: Result[Int, String]) -> Int {\n  match r {\n    Ok(v) => v\n    Err(e) => e\n  }\n}",
		"match arms have different types: Int and String")
}

func TestChecker_Match_PatternArity(t *testing.T) {
	checkErrorsExactly(t, statusDecl+"fn f(s: Status) -> String {\n  match s {\n    Active(a, b) => \"two\"\n    _ => \"o\"\n  }\n}",
		"pattern 'Active' binds 2 fields but variant 'Status.Active' has 1")
}

func TestChecker_Match_NonBoolGuard(t *testing.T) {
	checkErrorsExactly(t, "fn f(n: Int) -> String {\n  match n {\n    x if x => \"w\"\n    _ => \"o\"\n  }\n}",
		"match guard must be Bool, got Int")
}

func TestChecker_Match_ArmTypeReachesReturnCheck(t *testing.T) {
	checkErrorsExactly(t, statusDecl+"fn f(s: Status) -> String {\n  match s {\n    Active(score) => score\n    _ => 0\n  }\n}",
		"return type mismatch: expected String, got Int")
}

func TestChecker_Match_ArmsDisagree(t *testing.T) {
	checkErrorsExactly(t, "fn f(n: Int) -> String {\n  match n {\n    0 => \"zero\"\n    _ => 1\n  }\n}",
		"match arms have different types: String and Int")
}

func TestChecker_Match_NilArmMixesWithOthers(t *testing.T) {
	checkOK(t, "fn f(n: Int) -> Option[String] {\n  match n {\n    0 => nil\n    _ => Option.Some(\"x\")\n  }\n}")
}

func TestChecker_Match_ObjectPatternUnknownField(t *testing.T) {
	checkErrorsExactly(t, "object Point { x: Int, y: Int }\nfn f(p: Point) -> String {\n  match p {\n    Point { z } => \"z\"\n    _ => \"o\"\n  }\n}",
		"Point has no field 'z'")
}

func TestChecker_Match_ObjectPatternBindingIsTyped(t *testing.T) {
	checkErrorsExactly(t, "object Point { x: Int, y: Int }\nfn f(p: Point) -> String {\n  match p {\n    Point { x, y } => x\n  }\n}",
		"return type mismatch: expected String, got Int")
}

func TestChecker_Match_WholeBindingHasSubjectType(t *testing.T) {
	checkErrorsExactly(t, "fn f(n: Int) -> String {\n  match n {\n    x => x\n  }\n}",
		"return type mismatch: expected String, got Int")
}
