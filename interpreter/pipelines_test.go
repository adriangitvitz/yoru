package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPipeline_TransformNotAFunction_Panics(t *testing.T) {
	evalPanicExactly(t, "pipeline Bad {\n  source: [1, 2]\n  |> transform: 5\n  |> sink: Collector.collect()\n}\nBad.run()",
		"runtime error: transform 1 of pipeline 'Bad' is not a function (got Int)")
}

func TestPipeline_SourceNotAList_Panics(t *testing.T) {
	evalPanicExactly(t, "pipeline Bad {\n  source: 42\n  |> transform: fn(x: Int) -> Int { x }\n}\nBad.run()",
		"runtime error: source of pipeline 'Bad' must be a List, got Int")
}

func TestPipeline_PartitionBelowOne_Panics(t *testing.T) {
	evalPanicExactly(t, "pipeline Bad {\n  source: [1]\n  |> partition: 0\n  |> transform: fn(x: Int) -> Int { x }\n}\nBad.run()",
		"runtime error: partition of pipeline 'Bad' must be at least 1, got 0")
}

func TestPipeline_FunctionSink_ReceivesTheList(t *testing.T) {
	v := evalRawLast(t, "fn total(xs: List[Int]) -> Int { reduce(xs, 0, fn(a, b) => a + b) }\npipeline Sum {\n  source: [1, 2, 3]\n  |> transform: fn(x: Int) -> Int { x * 10 }\n  |> sink: total\n}\nSum.run()")
	assert.Equal(t, "60", v.Inspect())
}

func TestPipeline_NonCallableSink_Panics(t *testing.T) {
	evalPanicExactly(t, "pipeline Bad {\n  source: [1]\n  |> transform: fn(x: Int) -> Int { x }\n  |> sink: 7\n}\nBad.run()",
		"runtime error: sink of pipeline 'Bad' is not a function (got Int)")
}

func TestPipeline_Partitioned_PreservesSourceOrder(t *testing.T) {
	v := evalRawLast(t, "pipeline P {\n  source: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]\n  |> partition: 4\n  |> transform: fn(x: Int) -> Int { x * x }\n}\nP.run()")
	assert.Equal(t, "[1, 4, 9, 16, 25, 36, 49, 64, 81, 100, 121, 144]", v.Inspect())
}

const checkStage = "fn check(x: Int) -> Result[Int, Error] {\n  if x == 2 { Err(Error { kind: \"bad\", message: \"two\" }) } else { Ok(x) }\n}\n"

func TestPipeline_Partitioned_AppliesOnErrorAndNilFilterPerStage(t *testing.T) {
	v := evalRawLast(t, checkStage+"pipeline P {\n  source: [1, 2, 3, 4]\n  |> partition: 2\n  |> transform: check\n  |> transform: fn(x: Int) { if x == 3 { nil } else { x } }\n  |> transform: fn(x: Int) -> Int { x * 10 }\n  on_error: .skip\n}\nP.run()")
	assert.Equal(t, "[10, 40]", v.Inspect())
}

func TestPipeline_OnError_StillFiltersNil(t *testing.T) {
	v := evalRawLast(t, checkStage+"pipeline P {\n  source: [1, 2, 3, 4]\n  |> transform: check\n  |> transform: fn(x: Int) { if x == 3 { nil } else { x } }\n  |> transform: fn(x: Int) -> Int { x * 10 }\n  on_error: .skip\n}\nP.run()")
	assert.Equal(t, "[10, 40]", v.Inspect())
}

func TestPipeline_WithoutOnError_ErrValuesFlowDownstream(t *testing.T) {
	v := evalRawLast(t, checkStage+"pipeline P {\n  source: [1, 2]\n  |> transform: check\n}\nP.run()")
	assert.Equal(t, "[Result.Ok(value: 1), Result.Err(error: Error { kind: bad, message: two })]", v.Inspect())
}
