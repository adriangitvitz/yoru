package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const searchTool = "tool Search {\n  description: \"Search by email.\"\n  input {\n    email: String,\n    limit: Int = 10,\n    note: Option[String],\n  }\n  output: Int\n  effect: []\n  fn run(self, i: Search.Input) -> Int { len(i.email) + i.limit }\n}\n"

func TestTool_DirectCall_MissingRequiredInput_IsErr(t *testing.T) {
	v := evalRawLast(t, searchTool+"Search.run()")
	assert.Equal(t, "Result.Err(error: Error { kind: tool_input_invalid, message: tool 'Search' is missing input 'email' })", v.Inspect())
}

func TestTool_DirectCall_UnknownInput_IsErr(t *testing.T) {
	v := evalRawLast(t, searchTool+"Search.run(email: \"a\", emial: \"x\")")
	assert.Equal(t, "Result.Err(error: Error { kind: tool_input_invalid, message: tool 'Search' has no input 'emial' })", v.Inspect())
}

func TestTool_DirectCall_WrongPrimitiveType_IsErr(t *testing.T) {
	v := evalRawLast(t, searchTool+"Search.run(email: 5)")
	assert.Equal(t, "Result.Err(error: Error { kind: tool_input_invalid, message: input 'email' of tool 'Search': expected String, got Int })", v.Inspect())
}

func TestTool_DirectCall_OptionInputMayBeOmitted(t *testing.T) {
	v := evalRawLast(t, searchTool+"Search.run(email: \"abc\")")
	assert.Equal(t, "13", v.Inspect())
}

func TestTool_SchemaIncludesLiteralDefault(t *testing.T) {
	v := evalRawLast(t, searchTool+"Search.schema()")
	assert.Contains(t, v.Inspect(), `"limit":{"type":"integer","default":10}`)
}
