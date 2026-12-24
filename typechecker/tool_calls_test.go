package typechecker

import "testing"

const searchToolSrc = "tool Search {\n  description: \"Search by email.\"\n  input {\n    email: String,\n    limit: Int = 10,\n    note: Option[String],\n  }\n  output: Int\n  effect: []\n  fn run(self, i: Search.Input) -> Int { len(i.email) + i.limit }\n}\n"

func TestChecker_ToolRun_MissingRequiredInput(t *testing.T) {
	checkErrorsExactly(t, searchToolSrc+"Search.run()", "tool 'Search' is missing input 'email'")
}

func TestChecker_ToolRun_UnknownInput(t *testing.T) {
	checkErrorsExactly(t, searchToolSrc+"Search.run(email: \"a\", emial: \"x\")", "tool 'Search' has no input 'emial'")
}

func TestChecker_ToolRun_WrongInputType(t *testing.T) {
	checkErrorsExactly(t, searchToolSrc+"Search.run(email: 5)", "input 'email' of tool 'Search': expected String, got Int")
}

func TestChecker_ToolRun_ValidCallsPass(t *testing.T) {
	checkOK(t, searchToolSrc+"Search.run(email: \"a\")\nSearch.run(email: \"a\", limit: 2, note: \"t\")")
}
