package typechecker

import "testing"

func TestChecker_Pipeline_StageTypeMismatch(t *testing.T) {
	checkErrorsExactly(t, "pipeline Bad {\n  source: List.of([1, 2, 3])\n  |> transform: fn(x: Int) -> String { to_string(x) }\n  |> transform: fn(x: Int) -> Int { x + 1 }\n  |> sink: Collector.collect()\n}",
		"pipeline 'Bad': transform 2 takes Int, but transform 1 produces String")
}

func TestChecker_Pipeline_SourceElementMismatch(t *testing.T) {
	checkErrorsExactly(t, "pipeline Bad {\n  source: List.of([\"a\", \"b\"])\n  |> transform: fn(x: Int) -> Int { x + 1 }\n  |> sink: Collector.collect()\n}",
		"pipeline 'Bad': transform 1 takes Int, but the source produces String")
}

func TestChecker_Pipeline_NamedFnStageIsChecked(t *testing.T) {
	checkErrorsExactly(t, "fn shout(s: String) -> String { s + \"!\" }\npipeline Bad {\n  source: [1, 2]\n  |> transform: shout\n  |> sink: Collector.collect()\n}",
		"pipeline 'Bad': transform 1 takes String, but the source produces Int")
}

func TestChecker_Pipeline_TransformNotAFunction(t *testing.T) {
	checkErrorsExactly(t, "pipeline Bad {\n  source: [1, 2]\n  |> transform: 5\n  |> sink: Collector.collect()\n}",
		"pipeline 'Bad': transform 1 is not a function (got Int)")
}

func TestChecker_Pipeline_SourceNotAList(t *testing.T) {
	checkErrorsExactly(t, "pipeline Bad {\n  source: 42\n  |> transform: fn(x: Int) -> Int { x }\n  |> sink: Collector.collect()\n}",
		"pipeline 'Bad': source must be a List, got Int")
}

func TestChecker_Pipeline_PartitionMustBePositive(t *testing.T) {
	checkErrorsExactly(t, "pipeline Bad {\n  source: [1]\n  |> partition: 0\n  |> transform: fn(x: Int) -> Int { x }\n  |> sink: Collector.collect()\n}",
		"pipeline 'Bad': partition must be at least 1, got 0")
}

func TestChecker_Pipeline_StageBodiesAreChecked(t *testing.T) {
	checkErrorsExactly(t, "pipeline Bad {\n  source: [1]\n  |> transform: fn(x: Int) -> Int { x + \"a\" }\n  |> sink: Collector.collect()\n}",
		"operator '+' cannot be applied to Int and String")
}

func TestChecker_Pipeline_UndefinedRunTarget(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  println(to_string(Nope.run()))\n}",
		"undefined pipeline, tool or mesh 'Nope'")
}

func TestChecker_Pipeline_ValidChainPasses(t *testing.T) {
	checkOK(t, "fn square(x: Int) -> Int { x * x }\npipeline Ok1 {\n  source: List.of([1, 2, 3])\n  |> partition: 2\n  |> transform: square\n  |> transform: fn(x: Int) -> String { to_string(x) }\n  |> transform: fn(s) { if s == \"4\" { nil } else { s } }\n  |> sink: Collector.collect()\n}\nfn main() {\n  println(to_string(Ok1.run()))\n}")
}
