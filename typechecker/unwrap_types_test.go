package typechecker

import "testing"

const safeDiv = "fn safe_div(a: Int, b: Int) -> Result[Int, Error] {\n  Result.Ok(a / b)\n}\n"

func TestChecker_QuestionOnResult_HasOkType(t *testing.T) {
	checkOK(t, safeDiv+`fn twice(x: Int) -> Int { x * 2 }
fn step(x: Int) -> Result[Int, Error] {
  let d = safe_div(x, 7)?
  Result.Ok(twice(d))
}`)
}

func TestChecker_QuestionOnResult_MismatchIsReported(t *testing.T) {
	checkErrorsExactly(t, safeDiv+`fn step(x: Int) -> Result[Int, Error] {
  let d = safe_div(x, 7)?
  let s = d + "x"
  Result.Ok(1)
}`, "operator '+' cannot be applied to Int and String")
}

func TestChecker_FallbackOnResult_HasOkType(t *testing.T) {
	checkOK(t, safeDiv+`fn main() {
  mut total = 0
  total += safe_div(10, 2) ?? 0
}`)
}

func TestChecker_FallbackOnOption_HasSomeType(t *testing.T) {
	checkErrorsExactly(t, `fn pick(n: Int) -> Option[String] { Option.Some("a") }
fn main() {
  let s = pick(1) ?? "none"
  let bad = s - 1
}`, "operator '-' cannot be applied to String and Int")
}

func TestChecker_QuestionOnResultOfList_HasListType(t *testing.T) {
	checkErrorsExactly(t, `fn items() -> Result[[Int], Error] { Result.Ok([1]) }
fn f() -> Result[Int, Error] {
  let xs = items()?
  let bad = xs + 1
  Result.Ok(1)
}`, "operator '+' cannot be applied to [Int] and Int")
}
