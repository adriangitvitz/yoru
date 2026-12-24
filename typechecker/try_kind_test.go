package typechecker

import "testing"

func TestTry_FallibleBuiltinInOptionFunctionIsRejected(t *testing.T) {
	checkErrorsExactly(t, "fn read() -> Option[String] effect [FS] {\n  let s = FS.read(\"p\")?\n  Some(s)\n}",
		"'?' on String | Err propagates an Err, so 'read' must return Result, but it returns Option[String]")
}

func TestTry_FallibleBuiltinInResultFunctionIsAccepted(t *testing.T) {
	checkOK(t, "fn read() -> Result[String, Error] effect [FS] {\n  let s = FS.read(\"p\")?\n  Ok(s)\n}")
}

func TestTry_FallibleBuiltinInBareResultFunctionIsAccepted(t *testing.T) {
	checkOK(t, "fn read() -> Result effect [FS] {\n  let s = FS.read(\"p\")?\n  Ok(s)\n}")
}

func TestTry_FallibleBuiltinWithOtherErrorTypeIsRejected(t *testing.T) {
	checkErrorsExactly(t, "object AppError { code: Int }\nfn read() -> Result[String, AppError] effect [FS] {\n  let s = FS.read(\"p\")?\n  Ok(s)\n}",
		"'?' on String | Err propagates an Error, but 'read' returns Result[String, AppError]")
}

func TestTry_ResultInOptionFunctionIsRejected(t *testing.T) {
	checkErrorsExactly(t, "fn parse(s: String) -> Option[Int] {\n  let n = parse_int(s)?\n  Some(n)\n}",
		"'?' on Result[Int, Error] propagates an Err, so 'parse' must return Result, but it returns Option[Int]")
}

func TestTry_ResultWithSameErrorTypeIsAccepted(t *testing.T) {
	checkOK(t, "object AppError { code: Int }\nfn inner() -> Result[Int, AppError] { Ok(1) }\nfn outer() -> Result[Int, AppError] {\n  let n = inner()?\n  Ok(n + 1)\n}")
}

func TestTry_ResultWithDifferentErrorTypeIsRejected(t *testing.T) {
	checkErrorsExactly(t, "object AppError { code: Int }\nobject DbError { code: Int }\nfn inner() -> Result[Int, DbError] { Ok(1) }\nfn outer() -> Result[Int, AppError] {\n  let n = inner()?\n  Ok(n + 1)\n}",
		"'?' on Result[Int, DbError] propagates a DbError, but 'outer' returns Result[Int, AppError]")
}

func TestTry_OptionInResultFunctionIsRejected(t *testing.T) {
	checkErrorsExactly(t, "fn inner() -> Option[Int] { Some(1) }\nfn outer() -> Result[Int, Error] {\n  let n = inner()?\n  Ok(n)\n}",
		"'?' on Option[Int] propagates None, so 'outer' must return Option, but it returns Result[Int, Error]")
}

func TestTry_OptionInOptionFunctionIsAccepted(t *testing.T) {
	checkOK(t, "fn inner() -> Option[Int] { Some(1) }\nfn outer() -> Option[Int] {\n  let n = inner()?\n  Some(n + 1)\n}")
}

func TestTry_OutsideResultOrOptionKeepsItsMessage(t *testing.T) {
	checkErrorsExactly(t, "fn read() -> String effect [FS] { FS.read(\"p\")? }",
		"'?' needs 'read' to return Result or Option, but it returns String")
}

func TestTry_DoubleQuestionStillReplacesErr(t *testing.T) {
	checkOK(t, "fn read() -> Option[String] effect [FS] {\n  let s = FS.read(\"p\") ?? \"\"\n  Some(s)\n}")
}

func TestTry_MatchStillNarrowsInOptionFunction(t *testing.T) {
	checkOK(t, "fn read() -> Option[String] effect [FS] {\n  match FS.read(\"p\") {\n    Err(e) => None,\n    s => Some(s)\n  }\n}")
}
