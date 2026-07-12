package tool

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Step B: YoruTypeToJSONSchema — Tests 1-8
// ---------------------------------------------------------------------------

func TestSchema_IntType(t *testing.T) {
	ps := YoruTypeToJSONSchema("Int")
	assert.Equal(t, "integer", ps.Type)
}

func TestSchema_FloatType(t *testing.T) {
	ps := YoruTypeToJSONSchema("Float")
	assert.Equal(t, "number", ps.Type)
}

func TestSchema_StringType(t *testing.T) {
	ps := YoruTypeToJSONSchema("String")
	assert.Equal(t, "string", ps.Type)
}

func TestSchema_BoolType(t *testing.T) {
	ps := YoruTypeToJSONSchema("Bool")
	assert.Equal(t, "boolean", ps.Type)
}

func TestSchema_ListOfStringType(t *testing.T) {
	ps := YoruTypeToJSONSchema("[String]")
	assert.Equal(t, "array", ps.Type)
	require.NotNil(t, ps.Items)
	assert.Equal(t, "string", ps.Items.Type)
}

func TestSchema_ListOfIntType(t *testing.T) {
	ps := YoruTypeToJSONSchema("[Int]")
	assert.Equal(t, "array", ps.Type)
	require.NotNil(t, ps.Items)
	assert.Equal(t, "integer", ps.Items.Type)
}

func TestSchema_OptionStringType(t *testing.T) {
	ps := YoruTypeToJSONSchema("Option[String]")
	assert.Equal(t, "string", ps.Type, "Option[String] unwraps to string type")
}

func TestSchema_UnknownTypeDefaultsToString(t *testing.T) {
	ps := YoruTypeToJSONSchema("CustomWidget")
	assert.Equal(t, "string", ps.Type, "unknown types default to string")
}

// ---------------------------------------------------------------------------
// Step C: FromAST — Tests 9-15
// ---------------------------------------------------------------------------

func TestSchema_BasicToolFromAST(t *testing.T) {
	decl := makeToolDecl("SearchOrders", "Search orders by email",
		[]testField{
			{Name: "email", Type: "String"},
			{Name: "status", Type: "String"},
		}, "[OrderSummary]")

	schema, err := FromAST(decl)
	require.NoError(t, err)
	assert.Equal(t, "SearchOrders", schema.Name)
	assert.Equal(t, "Search orders by email", schema.Description)
	assert.Contains(t, schema.InputSchema.Required, "email")
	assert.Contains(t, schema.InputSchema.Required, "status")
	assert.Equal(t, "string", schema.InputSchema.Properties["email"].Type)
	assert.Equal(t, "string", schema.InputSchema.Properties["status"].Type)
}

func TestSchema_ToolWithDefaultValue(t *testing.T) {
	decl := makeToolDecl("Search", "Search",
		[]testField{
			{Name: "query", Type: "String"},
			{Name: "limit", Type: "Int", HasDefault: true, DefaultInt: 10},
		}, "[Result]")

	schema, err := FromAST(decl)
	require.NoError(t, err)
	assert.Contains(t, schema.InputSchema.Required, "query")
	assert.NotContains(t, schema.InputSchema.Required, "limit", "fields with defaults are not required")
	prop := schema.InputSchema.Properties["limit"]
	assert.Equal(t, "integer", prop.Type)
}

func TestSchema_ToolWithAnnotation(t *testing.T) {
	decl := makeToolDeclWithAnnotation("Info", "Get info",
		[]testField{
			{Name: "id", Type: "String", DocAnnotation: "The entity ID"},
		}, "Info")

	schema, err := FromAST(decl)
	require.NoError(t, err)
	assert.Equal(t, "The entity ID", schema.InputSchema.Properties["id"].Description)
}

func TestSchema_ToolWithOptionField(t *testing.T) {
	decl := makeToolDecl("Filter", "Filter items",
		[]testField{
			{Name: "category", Type: "Option[String]"},
			{Name: "name", Type: "String"},
		}, "[Item]")

	schema, err := FromAST(decl)
	require.NoError(t, err)
	assert.Contains(t, schema.InputSchema.Required, "name")
	assert.NotContains(t, schema.InputSchema.Required, "category", "Option fields are not required")
	assert.Equal(t, "string", schema.InputSchema.Properties["category"].Type)
}

func TestSchema_ToolJSONOutput(t *testing.T) {
	decl := makeToolDecl("Echo", "Echo input",
		[]testField{
			{Name: "message", Type: "String"},
		}, "String")

	schema, err := FromAST(decl)
	require.NoError(t, err)

	data, err := schema.ToJSON()
	require.NoError(t, err)

	var parsed map[string]any
	err = json.Unmarshal(data, &parsed)
	require.NoError(t, err)
	assert.Equal(t, "Echo", parsed["name"])
	assert.Equal(t, "Echo input", parsed["description"])

	inputSchema := parsed["input_schema"].(map[string]any)
	assert.Equal(t, "object", inputSchema["type"])
}

func TestSchema_ToolMissingDescriptionError(t *testing.T) {
	decl := makeToolDecl("Bad", "",
		[]testField{{Name: "x", Type: "Int"}}, "Int")

	_, err := FromAST(decl)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "description")
}

func TestSchema_MultipleToolsToAnthropicFormat(t *testing.T) {
	decls := []*toolDeclForTest{
		makeToolDecl("Add", "Add numbers", []testField{
			{Name: "a", Type: "Int"}, {Name: "b", Type: "Int"},
		}, "Int"),
		makeToolDecl("Concat", "Concatenate strings", []testField{
			{Name: "left", Type: "String"}, {Name: "right", Type: "String"},
		}, "String"),
		makeToolDecl("Empty", "No-op tool", []testField{}, "String"),
	}

	for _, d := range decls {
		schema, err := FromAST(d)
		require.NoError(t, err)
		data, err := schema.ToJSON()
		require.NoError(t, err)
		assert.True(t, json.Valid(data), "schema for %s should be valid JSON", schema.Name)
	}
}

// ---------------------------------------------------------------------------
// Step D: Registry + Invocation — Tests 16-21
// ---------------------------------------------------------------------------

func TestRegistry_InvokeValidArgs(t *testing.T) {
	reg := NewRegistry()
	schema := &ToolSchema{Name: "Add", Description: "Add two ints", InputSchema: InputSchema{
		Type: "object",
		Properties: map[string]PropertySchema{
			"a": {Type: "integer"},
			"b": {Type: "integer"},
		},
		Required: []string{"a", "b"},
	}}
	err := reg.Register(schema, func(argsJSON json.RawMessage) (string, error) {
		var args struct {
			A int `json:"a"`
			B int `json:"b"`
		}
		if err := json.Unmarshal(argsJSON, &args); err != nil {
			return "", err
		}
		return fmt.Sprintf("%d", args.A+args.B), nil
	})
	require.NoError(t, err)

	result, err := reg.Invoke("Add", json.RawMessage(`{"a":3,"b":4}`))
	require.NoError(t, err)
	assert.Equal(t, "7", result)
}

func TestRegistry_InvokeWithDefaultArg(t *testing.T) {
	reg := NewRegistry()
	schema := &ToolSchema{Name: "Greet", Description: "Greet", InputSchema: InputSchema{
		Type: "object",
		Properties: map[string]PropertySchema{
			"name":   {Type: "string"},
			"prefix": {Type: "string"},
		},
		Required: []string{"name"},
	}}
	err := reg.Register(schema, func(argsJSON json.RawMessage) (string, error) {
		var args struct {
			Name   string `json:"name"`
			Prefix string `json:"prefix"`
		}
		if err := json.Unmarshal(argsJSON, &args); err != nil {
			return "", err
		}
		if args.Prefix == "" {
			args.Prefix = "Hello"
		}
		return args.Prefix + " " + args.Name, nil
	})
	require.NoError(t, err)

	result, err := reg.Invoke("Greet", json.RawMessage(`{"name":"World"}`))
	require.NoError(t, err)
	assert.Equal(t, "Hello World", result)
}

func TestRegistry_InvokeUnknownToolError(t *testing.T) {
	reg := NewRegistry()
	_, err := reg.Invoke("NonExistent", json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown tool 'NonExistent'")
}

func TestRegistry_InvokeInvalidJSONError(t *testing.T) {
	reg := NewRegistry()
	schema := &ToolSchema{Name: "X", Description: "X"}
	_ = reg.Register(schema, func(argsJSON json.RawMessage) (string, error) {
		return "ok", nil
	})

	_, err := reg.Invoke("X", json.RawMessage(`{not valid`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid JSON")
}

func TestRegistry_InvokeWrongArgTypeError(t *testing.T) {
	reg := NewRegistry()
	schema := &ToolSchema{Name: "Square", Description: "Square a number", InputSchema: InputSchema{
		Type:       "object",
		Properties: map[string]PropertySchema{"n": {Type: "integer"}},
		Required:   []string{"n"},
	}}
	_ = reg.Register(schema, func(argsJSON json.RawMessage) (string, error) {
		var args struct {
			N int `json:"n"`
		}
		if err := json.Unmarshal(argsJSON, &args); err != nil {
			return "", fmt.Errorf("type mismatch: %w", err)
		}
		return fmt.Sprintf("%d", args.N*args.N), nil
	})

	// Pass a string where int is expected — JSON unmarshal will fail
	_, err := reg.Invoke("Square", json.RawMessage(`{"n":"abc"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "type mismatch")
}

func TestRegistry_DuplicateToolNameError(t *testing.T) {
	reg := NewRegistry()
	schema := &ToolSchema{Name: "Dup", Description: "Duplicate"}
	err := reg.Register(schema, func(argsJSON json.RawMessage) (string, error) {
		return "ok", nil
	})
	require.NoError(t, err)

	err = reg.Register(schema, func(argsJSON json.RawMessage) (string, error) {
		return "ok2", nil
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already registered")
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

type testField struct {
	Name          string
	Type          string
	HasDefault    bool
	DefaultInt    int64
	DocAnnotation string
}

// toolDeclForTest is a minimal replica of parser.ToolDecl to avoid circular import.
// FromAST accepts this via the ToolDeclLike interface.
type toolDeclForTest struct {
	name        string
	description string
	inputs      []FieldLike
	outputs     []FieldLike
	outputType  string
}

func (d *toolDeclForTest) ToolName() string         { return d.name }
func (d *toolDeclForTest) ToolDescription() string  { return d.description }
func (d *toolDeclForTest) ToolInputs() []FieldLike  { return d.inputs }
func (d *toolDeclForTest) ToolOutputType() string   { return d.outputType }
func (d *toolDeclForTest) ToolOutputs() []FieldLike { return d.outputs }

type testFieldLike struct {
	name       string
	typeExpr   string
	hasDefault bool
	annotation *AnnotationLike
}

func (f *testFieldLike) FieldName() string                { return f.name }
func (f *testFieldLike) FieldTypeExpr() string            { return f.typeExpr }
func (f *testFieldLike) FieldHasDefault() bool            { return f.hasDefault }
func (f *testFieldLike) FieldAnnotation() *AnnotationLike { return f.annotation }

func makeToolDecl(name, desc string, fields []testField, output string) *toolDeclForTest {
	inputs := make([]FieldLike, len(fields))
	for i, f := range fields {
		inputs[i] = &testFieldLike{
			name:       f.Name,
			typeExpr:   f.Type,
			hasDefault: f.HasDefault,
		}
	}
	return &toolDeclForTest{name: name, description: desc, inputs: inputs, outputType: output}
}

func makeToolDeclWithAnnotation(name, desc string, fields []testField, output string) *toolDeclForTest {
	inputs := make([]FieldLike, len(fields))
	for i, f := range fields {
		fl := &testFieldLike{
			name:       f.Name,
			typeExpr:   f.Type,
			hasDefault: f.HasDefault,
		}
		if f.DocAnnotation != "" {
			fl.annotation = &AnnotationLike{Name: "doc", Value: f.DocAnnotation}
		}
		inputs[i] = fl
	}
	return &toolDeclForTest{name: name, description: desc, inputs: inputs, outputType: output}
}

// ---------------------------------------------------------------------------
// Step E: Object + enum lowering via TypeResolver — Tests 22+
// ---------------------------------------------------------------------------

func TestSchema_ObjectType_NestedProperties(t *testing.T) {
	r := newTestResolver()
	r.addObject("Customer", testField{Name: "name", Type: "String"}, testField{Name: "tier", Type: "String"})

	ps := YoruTypeToJSONSchemaWith("Customer", r)
	assert.Equal(t, "object", ps.Type)
	require.NotNil(t, ps.Properties)
	assert.Equal(t, "string", ps.Properties["name"].Type)
	assert.Equal(t, "string", ps.Properties["tier"].Type)
	assert.ElementsMatch(t, []string{"name", "tier"}, ps.Required)
}

func TestSchema_ObjectType_OptionFieldsNotRequired(t *testing.T) {
	r := newTestResolver()
	r.addObject("Filter",
		testField{Name: "category", Type: "Option[String]"},
		testField{Name: "limit", Type: "Int", HasDefault: true},
		testField{Name: "name", Type: "String"})

	ps := YoruTypeToJSONSchemaWith("Filter", r)
	assert.Equal(t, "object", ps.Type)
	assert.ElementsMatch(t, []string{"name"}, ps.Required)
}

func TestSchema_ListOfObjects(t *testing.T) {
	r := newTestResolver()
	r.addObject("Order", testField{Name: "id", Type: "String"}, testField{Name: "total", Type: "Float"})

	ps := YoruTypeToJSONSchemaWith("[Order]", r)
	assert.Equal(t, "array", ps.Type)
	require.NotNil(t, ps.Items)
	assert.Equal(t, "object", ps.Items.Type)
	assert.Equal(t, "string", ps.Items.Properties["id"].Type)
	assert.Equal(t, "number", ps.Items.Properties["total"].Type)
}

func TestSchema_UnitEnum_AsEnumStrings(t *testing.T) {
	r := newTestResolver()
	r.addEnum("Status",
		testVariant{Name: "Open"},
		testVariant{Name: "Closed"},
		testVariant{Name: "Pending"})

	ps := YoruTypeToJSONSchemaWith("Status", r)
	assert.Equal(t, "string", ps.Type)
	assert.ElementsMatch(t, []string{"Open", "Closed", "Pending"}, ps.Enum)
}

func TestSchema_TaggedEnum_AsAnyOfWithKindDiscriminator(t *testing.T) {
	r := newTestResolver()
	r.addEnum("PatchOp",
		testVariant{Name: "FuzzyReplace", Fields: []testField{
			{Name: "old_text", Type: "String"},
			{Name: "new_text", Type: "String"},
			{Name: "count", Type: "Int", HasDefault: true},
		}},
		testVariant{Name: "DeleteLines", Fields: []testField{
			{Name: "start", Type: "Int"},
			{Name: "end", Type: "Int"},
		}})

	ps := YoruTypeToJSONSchemaWith("PatchOp", r)
	require.Len(t, ps.AnyOf, 2)

	branches := map[string]PropertySchema{}
	for _, b := range ps.AnyOf {
		k := b.Properties["kind"].Const
		branches[k] = b
	}

	fuzzy := branches["FuzzyReplace"]
	assert.Equal(t, "object", fuzzy.Type)
	assert.Equal(t, "FuzzyReplace", fuzzy.Properties["kind"].Const)
	assert.Equal(t, "string", fuzzy.Properties["old_text"].Type)
	assert.Equal(t, "string", fuzzy.Properties["new_text"].Type)
	assert.Equal(t, "integer", fuzzy.Properties["count"].Type)
	assert.ElementsMatch(t, []string{"kind", "old_text", "new_text"}, fuzzy.Required)

	del := branches["DeleteLines"]
	assert.ElementsMatch(t, []string{"kind", "start", "end"}, del.Required)
}

func TestSchema_ListOfTaggedEnum(t *testing.T) {
	r := newTestResolver()
	r.addEnum("PatchOp",
		testVariant{Name: "Insert", Fields: []testField{{Name: "line", Type: "Int"}}},
		testVariant{Name: "Delete", Fields: []testField{{Name: "line", Type: "Int"}}})

	ps := YoruTypeToJSONSchemaWith("[PatchOp]", r)
	assert.Equal(t, "array", ps.Type)
	require.NotNil(t, ps.Items)
	require.Len(t, ps.Items.AnyOf, 2)
}

func TestSchema_UnknownTypeStillFallsThroughToString(t *testing.T) {
	r := newTestResolver()
	ps := YoruTypeToJSONSchemaWith("MysteryType", r)
	assert.Equal(t, "string", ps.Type, "back-compat: unknown types still default to string")
}

func TestSchema_NilResolverBehavesLikePrimitiveOnly(t *testing.T) {
	ps := YoruTypeToJSONSchemaWith("Customer", nil)
	assert.Equal(t, "string", ps.Type, "with no resolver, custom types fall back to string")
}

func TestSchema_ToolInputWithObjectField_ViaResolver(t *testing.T) {
	r := newTestResolver()
	r.addObject("Customer", testField{Name: "email", Type: "String"})
	decl := makeToolDecl("UpdateCustomer", "Update a customer",
		[]testField{{Name: "patch", Type: "Customer"}}, "String")

	schema, err := FromASTWithResolver(decl, r)
	require.NoError(t, err)
	patch := schema.InputSchema.Properties["patch"]
	assert.Equal(t, "object", patch.Type)
	assert.Equal(t, "string", patch.Properties["email"].Type)
}

func TestSchema_ToolInputWithListOfTaggedEnum_ViaResolver(t *testing.T) {
	r := newTestResolver()
	r.addEnum("PatchOp",
		testVariant{Name: "FuzzyReplace", Fields: []testField{
			{Name: "old_text", Type: "String"},
			{Name: "new_text", Type: "String"},
		}},
		testVariant{Name: "DeleteLines", Fields: []testField{
			{Name: "start", Type: "Int"},
			{Name: "end", Type: "Int"},
		}})
	decl := makeToolDecl("PatchFile", "Apply patches",
		[]testField{
			{Name: "path", Type: "String"},
			{Name: "operations", Type: "[PatchOp]"},
		}, "String")

	schema, err := FromASTWithResolver(decl, r)
	require.NoError(t, err)
	ops := schema.InputSchema.Properties["operations"]
	assert.Equal(t, "array", ops.Type)
	require.NotNil(t, ops.Items)
	require.Len(t, ops.Items.AnyOf, 2)
}

func TestSchema_ToolJSONOutput_IncludesNestedSchema(t *testing.T) {
	r := newTestResolver()
	r.addObject("Customer", testField{Name: "name", Type: "String"}, testField{Name: "tier", Type: "String"})
	decl := makeToolDecl("LookupCustomer", "Find a customer",
		[]testField{{Name: "email", Type: "String"}}, "Customer")
	decl.outputs = []FieldLike{
		&testFieldLike{name: "result", typeExpr: "Customer"},
	}
	decl.outputType = ""

	schema, err := FromASTWithResolver(decl, r)
	require.NoError(t, err)
	require.NotNil(t, schema.OutputSchema)

	data, err := schema.ToJSON()
	require.NoError(t, err)
	assert.True(t, json.Valid(data))

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(data, &parsed))
	out := parsed["output_schema"].(map[string]any)
	props := out["properties"].(map[string]any)
	result := props["result"].(map[string]any)
	assert.Equal(t, "object", result["type"])
	resultProps := result["properties"].(map[string]any)
	assert.NotNil(t, resultProps["name"])
	assert.NotNil(t, resultProps["tier"])
}

// ---------------------------------------------------------------------------
// Resolver test helpers
// ---------------------------------------------------------------------------

type testVariant struct {
	Name   string
	Fields []testField
}

type testEnumDecl struct {
	name     string
	variants []EnumVariantLike
}

func (e *testEnumDecl) EnumName() string                  { return e.name }
func (e *testEnumDecl) EnumVariants() []EnumVariantLike   { return e.variants }

type testEnumVariant struct {
	name   string
	fields []FieldLike
}

func (v *testEnumVariant) VariantName() string         { return v.name }
func (v *testEnumVariant) VariantFields() []FieldLike  { return v.fields }

type testResolver struct {
	objects map[string][]FieldLike
	enums   map[string]*testEnumDecl
}

func newTestResolver() *testResolver {
	return &testResolver{
		objects: make(map[string][]FieldLike),
		enums:   make(map[string]*testEnumDecl),
	}
}

func (r *testResolver) ResolveObject(name string) ([]FieldLike, bool) {
	fs, ok := r.objects[name]
	return fs, ok
}

func (r *testResolver) ResolveEnum(name string) (EnumLike, bool) {
	e, ok := r.enums[name]
	if !ok {
		return nil, false
	}
	return e, true
}

func (r *testResolver) addObject(name string, fields ...testField) {
	r.objects[name] = makeFieldLikes(fields)
}

func (r *testResolver) addEnum(name string, variants ...testVariant) {
	vs := make([]EnumVariantLike, len(variants))
	for i, v := range variants {
		vs[i] = &testEnumVariant{name: v.Name, fields: makeFieldLikes(v.Fields)}
	}
	r.enums[name] = &testEnumDecl{name: name, variants: vs}
}

func makeFieldLikes(fields []testField) []FieldLike {
	out := make([]FieldLike, len(fields))
	for i, f := range fields {
		fl := &testFieldLike{name: f.Name, typeExpr: f.Type, hasDefault: f.HasDefault}
		if f.DocAnnotation != "" {
			fl.annotation = &AnnotationLike{Name: "doc", Value: f.DocAnnotation}
		}
		out[i] = fl
	}
	return out
}
