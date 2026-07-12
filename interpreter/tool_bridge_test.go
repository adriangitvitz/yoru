package interpreter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/tool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// JSON→Yoru bridge: when a tool input is typed as an object, an enum, or
// a list of either, an LLM-shaped JSON argument must reconstruct the
// matching Yoru value (ObjectVal / EnumVal / ListVal) before `fn run`
// observes it. Pairs with the tool/ schema generator that advertises
// those types to the model.

func toolBridgeInterp(t *testing.T, src string) *Interpreter {
	t.Helper()
	interp := NewInterpreter()
	_, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	return interp
}

func TestToolBridge_ObjectInput_ReconstructsObjectVal(t *testing.T) {
	src := `
object Customer { name: String, tier: String }

tool UpdateTier {
  description: "Update a customer's tier"
  input {
    who: Customer,
    new_tier: String,
  }
  output: String
  fn run(self, i: UpdateTier.Input) -> String {
    i.who.name + " -> " + i.new_tier
  }
}
`
	interp := toolBridgeInterp(t, src)
	result, err := interp.InvokeToolJSON("UpdateTier", json.RawMessage(`{"who":{"name":"Alice","tier":"free"},"new_tier":"pro"}`))
	require.NoError(t, err)
	assert.Equal(t, "Alice -> pro", result)
}

func TestToolBridge_TaggedEnumInput_ReconstructsEnumVariant(t *testing.T) {
	src := `
enum PatchOp {
  Insert(line: Int, content: String),
  Delete(start: Int, end: Int),
}

tool ApplyOne {
  description: "Apply a single patch op (test)"
  input {
    op: PatchOp,
  }
  output: String
  fn run(self, i: ApplyOne.Input) -> String {
    match i.op {
      PatchOp.Insert(line, content) => "ins@" + to_string(line) + ":" + content,
      PatchOp.Delete(start, end) => "del " + to_string(start) + "-" + to_string(end),
    }
  }
}
`
	interp := toolBridgeInterp(t, src)
	result, err := interp.InvokeToolJSON("ApplyOne", json.RawMessage(`{"op":{"kind":"Insert","line":5,"content":"hello"}}`))
	require.NoError(t, err)
	assert.Equal(t, "ins@5:hello", result)
}

func TestToolBridge_ListOfTaggedEnum_ReconstructsList(t *testing.T) {
	src := `
enum PatchOp {
  Insert(line: Int, content: String),
  Delete(start: Int, end: Int),
}

tool ApplyMany {
  description: "Apply patches"
  input {
    ops: [PatchOp],
  }
  output: Int
  fn run(self, i: ApplyMany.Input) -> Int {
    len(i.ops)
  }
}
`
	interp := toolBridgeInterp(t, src)
	args := `{"ops":[
    {"kind":"Insert","line":1,"content":"a"},
    {"kind":"Delete","start":5,"end":7},
    {"kind":"Insert","line":9,"content":"z"}
  ]}`
	result, err := interp.InvokeToolJSON("ApplyMany", json.RawMessage(args))
	require.NoError(t, err)
	assert.Equal(t, "3", result)
}

func TestToolBridge_TaggedEnumInput_UnknownVariantIsError(t *testing.T) {
	src := `
enum PatchOp {
  Insert(line: Int, content: String),
}

tool ApplyOne {
  description: "Apply"
  input { op: PatchOp }
  output: String
  fn run(self, i: ApplyOne.Input) -> String { "ok" }
}
`
	interp := toolBridgeInterp(t, src)
	_, err := interp.InvokeToolJSON("ApplyOne", json.RawMessage(`{"op":{"kind":"Mystery","line":1,"content":"x"}}`))
	require.Error(t, err)
	assert.Contains(t, strings.ToLower(err.Error()), "variant")
}

func TestToolBridge_TaggedEnumInput_MissingKindIsError(t *testing.T) {
	src := `
enum PatchOp { Insert(line: Int) }

tool ApplyOne {
  description: "Apply"
  input { op: PatchOp }
  output: String
  fn run(self, i: ApplyOne.Input) -> String { "ok" }
}
`
	interp := toolBridgeInterp(t, src)
	_, err := interp.InvokeToolJSON("ApplyOne", json.RawMessage(`{"op":{"line":1}}`))
	require.Error(t, err)
	assert.Contains(t, strings.ToLower(err.Error()), "kind")
}

func TestToolBridge_ListOfObjects_ReconstructsList(t *testing.T) {
	src := `
object Item { name: String, qty: Int }

tool TotalQty {
  description: "Sum quantities"
  input {
    items: [Item],
  }
  output: Int
  fn run(self, i: TotalQty.Input) -> Int {
    mut total = 0
    for it in i.items {
      total = total + it.qty
    }
    total
  }
}
`
	interp := toolBridgeInterp(t, src)
	args := `{"items":[{"name":"a","qty":2},{"name":"b","qty":3},{"name":"c","qty":5}]}`
	result, err := interp.InvokeToolJSON("TotalQty", json.RawMessage(args))
	require.NoError(t, err)
	assert.Equal(t, "10", result)
}

// The interpreter now exposes a resolver to tool.FromASTWithResolver, so
// tool.input_schema() returns the nested shape for object/enum-typed
// inputs instead of the legacy "string" fallback.

func TestToolBridge_InputSchemaReflectsObjectStructure(t *testing.T) {
	src := `
object Customer { name: String, tier: String }

tool UpdateCustomer {
  description: "Update"
  input { who: Customer }
  output: String
  fn run(self, i: UpdateCustomer.Input) -> String { i.who.name }
}
`
	interp := toolBridgeInterp(t, src)
	schemaVal := interp.evalToolInputSchema("UpdateCustomer")
	sv, ok := schemaVal.(*StringVal)
	require.True(t, ok, "expected StringVal, got %T", schemaVal)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(sv.V), &parsed))
	props := parsed["properties"].(map[string]any)
	who := props["who"].(map[string]any)
	assert.Equal(t, "object", who["type"], "input schema should advertise object structure for Customer-typed inputs")
}

func TestToolBridge_InputSchemaReflectsTaggedEnumAnyOf(t *testing.T) {
	src := `
enum PatchOp {
  Insert(line: Int, content: String),
  Delete(start: Int, end: Int),
}

tool Patch {
  description: "Patch"
  input { ops: [PatchOp] }
  output: String
  fn run(self, i: Patch.Input) -> String { "ok" }
}
`
	interp := toolBridgeInterp(t, src)
	schemaVal := interp.evalToolInputSchema("Patch")
	sv, ok := schemaVal.(*StringVal)
	require.True(t, ok)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(sv.V), &parsed))
	props := parsed["properties"].(map[string]any)
	ops := props["ops"].(map[string]any)
	assert.Equal(t, "array", ops["type"])
	items := ops["items"].(map[string]any)
	anyOf, ok := items["anyOf"].([]any)
	require.True(t, ok, "items should expose anyOf for tagged-union element type, got %v", items)
	assert.Len(t, anyOf, 2, "PatchOp has two variants")
}

// Sanity: schema generator's exported entry continues to satisfy the
// TypeResolver contract through the interpreter's adapter (catches
// silent regression if someone unwires the resolver from FromAST callers).
func TestToolBridge_SchemaAdapterImplementsTypeResolver(t *testing.T) {
	var _ tool.TypeResolver = (*interpTypeResolver)(nil)
}
