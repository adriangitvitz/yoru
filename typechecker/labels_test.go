package typechecker

import "testing"

func TestChecker_LabelEndorse_EmptyLiteralReason(t *testing.T) {
	checkErrorsExactly(t, "tool T {\n  description: \"d\"\n  input { v: String }\n  output: String\n  effect: [Label]\n  fn run(self, i: T.Input) -> String { Label.endorse(i.v, \"\") }\n}",
		"Label.endorse needs a non-empty reason")
}

func TestChecker_LabelDeclassify_MissingReason(t *testing.T) {
	checkErrorsExactly(t, "tool T {\n  description: \"d\"\n  input { v: String }\n  output: String\n  effect: [Label]\n  fn run(self, i: T.Input) -> String { Label.declassify(i.v) }\n}",
		"Label.declassify needs a non-empty reason")
}

func TestChecker_LabelEndorse_BlankLiteralReason(t *testing.T) {
	checkErrorsExactly(t, "tool T {\n  description: \"d\"\n  input { v: String }\n  output: String\n  effect: [Label]\n  fn run(self, i: T.Input) -> String { Label.endorse(i.v, \"  \") }\n}",
		"Label.endorse needs a non-empty reason")
}
