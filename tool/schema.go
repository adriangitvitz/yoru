package tool

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ToolSchema is the Anthropic-compatible JSON Schema for a tool.
//
// OutputSchema is optional — set when the tool declares an `output { ... }`
// block. Anthropic's tool API doesn't have an `output_schema` field today,
// but MCP 2024-11-05 does, and the field is informational either way
// (helps the model parse responses correctly).
//
// InputSchema and OutputSchema are deliberately distinct types even though
// they currently carry identical fields. Inputs and outputs play different
// roles in a tool contract and we expect them to diverge over time (e.g.
// inputs gaining `Examples` for few-shot prompting, outputs gaining a
// `Streaming` flag, etc.) — keeping them as separate types means a future
// field on one cannot leak into the other and the typechecker enforces
// "don't pass an output schema where an input schema was expected".
type ToolSchema struct {
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	InputSchema  InputSchema   `json:"input_schema"`
	OutputSchema *OutputSchema `json:"output_schema,omitempty"`
}

// InputSchema describes the tool's input parameters.
type InputSchema struct {
	Type       string                    `json:"type"`
	Properties map[string]PropertySchema `json:"properties"`
	Required   []string                  `json:"required"`
}

// OutputSchema describes the tool's structured return shape. Shape today
// mirrors InputSchema, but the types are kept distinct so input- and
// output-specific extensions can evolve independently.
type OutputSchema struct {
	Type       string                    `json:"type"`
	Properties map[string]PropertySchema `json:"properties"`
	Required   []string                  `json:"required"`
}

// PropertySchema describes a single input property.
//
// Most fields are mutually exclusive in practice:
//   - Type+Properties+Required → an object
//   - Type=array + Items       → a list
//   - Type+Enum                → a constrained primitive
//   - AnyOf                    → a tagged union (each branch a sub-schema)
//   - Const                    → a fixed literal (used for the discriminator
//     field in anyOf branches)
type PropertySchema struct {
	Type        string                    `json:"type,omitempty"`
	Description string                    `json:"description,omitempty"`
	Items       *PropertySchema           `json:"items,omitempty"`
	Properties  map[string]PropertySchema `json:"properties,omitempty"`
	Required    []string                  `json:"required,omitempty"`
	AnyOf       []PropertySchema          `json:"anyOf,omitempty"`
	Enum        []string                  `json:"enum,omitempty"`
	Const       string                    `json:"const,omitempty"`
}

// ToJSON serializes a ToolSchema to JSON bytes in the Anthropic API
// shape, where the input schema field is `input_schema` (snake_case).
// Used by the Anthropic client.
func (ts *ToolSchema) ToJSON() ([]byte, error) {
	return json.Marshal(ts)
}

// ToMCPJSON serializes a ToolSchema to JSON bytes in the MCP wire shape,
// where the input schema field is `inputSchema` (camelCase) and the
// output schema (when present) is `outputSchema`. Used by MCP servers
// and by the Yoru-visible `Tool.schema()` call.
func (ts *ToolSchema) ToMCPJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name         string        `json:"name"`
		Description  string        `json:"description"`
		InputSchema  InputSchema   `json:"inputSchema"`
		OutputSchema *OutputSchema `json:"outputSchema,omitempty"`
	}{
		Name:         ts.Name,
		Description:  ts.Description,
		InputSchema:  ts.InputSchema,
		OutputSchema: ts.OutputSchema,
	})
}

// DiscriminatorField is the JSON key used to identify the active variant
// of a tagged-union enum. Yoru convention: every enum-with-payloads
// becomes `{ "kind": "<VariantName>", <payload> }`.
const DiscriminatorField = "kind"

// TypeResolver looks up user-declared object and enum types so the
// schema generator can lower them to nested JSON Schema. Nil resolvers
// keep the primitive-only fallback (custom types → "string"), preserving
// callers that pre-date this interface.
type TypeResolver interface {
	ResolveObject(name string) ([]FieldLike, bool)
	ResolveEnum(name string) (EnumLike, bool)
}

// EnumLike abstracts an enum declaration for the schema layer.
type EnumLike interface {
	EnumName() string
	EnumVariants() []EnumVariantLike
}

// EnumVariantLike abstracts one variant of an enum. A variant with no
// fields is a unit variant (lowers to a JSON `enum` string); a variant
// with fields is a tagged-union branch (lowers to one `anyOf` entry).
type EnumVariantLike interface {
	VariantName() string
	VariantFields() []FieldLike
}

// YoruTypeToJSONSchema converts a Yoru type expression to JSON Schema
// using only primitive knowledge. Custom types fall through to "string".
func YoruTypeToJSONSchema(yoruType string) PropertySchema {
	return YoruTypeToJSONSchemaWith(yoruType, nil)
}

// YoruTypeToJSONSchemaWith is YoruTypeToJSONSchema plus resolver-aware
// lowering for object and enum types. Unknown types still fall through
// to "string".
func YoruTypeToJSONSchemaWith(yoruType string, resolver TypeResolver) PropertySchema {
	if strings.HasPrefix(yoruType, "Option[") && strings.HasSuffix(yoruType, "]") {
		return YoruTypeToJSONSchemaWith(yoruType[7:len(yoruType)-1], resolver)
	}

	if strings.HasPrefix(yoruType, "[") && strings.HasSuffix(yoruType, "]") {
		inner := YoruTypeToJSONSchemaWith(yoruType[1:len(yoruType)-1], resolver)
		return PropertySchema{Type: "array", Items: &inner}
	}

	switch yoruType {
	case "Int":
		return PropertySchema{Type: "integer"}
	case "Float":
		return PropertySchema{Type: "number"}
	case "String":
		return PropertySchema{Type: "string"}
	case "Bool":
		return PropertySchema{Type: "boolean"}
	}

	if resolver != nil {
		if fields, ok := resolver.ResolveObject(yoruType); ok {
			return objectSchema(fields, resolver)
		}
		if enumDecl, ok := resolver.ResolveEnum(yoruType); ok {
			return enumSchema(enumDecl, resolver)
		}
	}

	return PropertySchema{Type: "string"}
}

func objectSchema(fields []FieldLike, resolver TypeResolver) PropertySchema {
	props := make(map[string]PropertySchema, len(fields))
	var required []string
	for _, f := range fields {
		ps := YoruTypeToJSONSchemaWith(f.FieldTypeExpr(), resolver)
		if ann := f.FieldAnnotation(); ann != nil && ann.Name == "doc" {
			ps.Description = ann.Value
		}
		props[f.FieldName()] = ps
		if !fieldIsOptional(f) {
			required = append(required, f.FieldName())
		}
	}
	return PropertySchema{Type: "object", Properties: props, Required: required}
}

func enumSchema(decl EnumLike, resolver TypeResolver) PropertySchema {
	variants := decl.EnumVariants()

	allUnit := true
	for _, v := range variants {
		if len(v.VariantFields()) > 0 {
			allUnit = false
			break
		}
	}

	if allUnit {
		names := make([]string, len(variants))
		for i, v := range variants {
			names[i] = v.VariantName()
		}
		return PropertySchema{Type: "string", Enum: names}
	}

	branches := make([]PropertySchema, len(variants))
	for i, v := range variants {
		props := map[string]PropertySchema{
			DiscriminatorField: {Const: v.VariantName()},
		}
		required := []string{DiscriminatorField}
		for _, f := range v.VariantFields() {
			ps := YoruTypeToJSONSchemaWith(f.FieldTypeExpr(), resolver)
			if ann := f.FieldAnnotation(); ann != nil && ann.Name == "doc" {
				ps.Description = ann.Value
			}
			props[f.FieldName()] = ps
			if !fieldIsOptional(f) {
				required = append(required, f.FieldName())
			}
		}
		branches[i] = PropertySchema{Type: "object", Properties: props, Required: required}
	}
	return PropertySchema{AnyOf: branches}
}

func fieldIsOptional(f FieldLike) bool {
	return strings.HasPrefix(f.FieldTypeExpr(), "Option[") || f.FieldHasDefault()
}

// ---------------------------------------------------------------------------
// Interfaces to avoid circular imports with parser package
// ---------------------------------------------------------------------------

// ToolDeclLike abstracts over parser.ToolDecl so tool/ doesn't import parser.
//
// ToolOutputs() returns the declared output fields when the tool uses the
// block form (`output { ... }`); empty otherwise. When non-empty, the
// schema layer emits an OutputSchema in the resulting ToolSchema.
type ToolDeclLike interface {
	ToolName() string
	ToolDescription() string
	ToolInputs() []FieldLike
	ToolOutputType() string
	ToolOutputs() []FieldLike
}

// FieldLike abstracts over parser.Field.
type FieldLike interface {
	FieldName() string
	FieldTypeExpr() string
	FieldHasDefault() bool
	FieldAnnotation() *AnnotationLike
}

// AnnotationLike holds annotation data.
type AnnotationLike struct {
	Name  string
	Value string
}

// FromAST builds a ToolSchema from a ToolDeclLike using primitive-only
// type lowering. Custom types in the declaration fall through to
// "string". For object/enum-aware lowering, use FromASTWithResolver.
func FromAST(decl ToolDeclLike) (*ToolSchema, error) {
	return FromASTWithResolver(decl, nil)
}

// FromASTWithResolver builds a ToolSchema using the resolver to lower
// object and enum type references to nested JSON Schema. A nil resolver
// is equivalent to FromAST.
func FromASTWithResolver(decl ToolDeclLike, resolver TypeResolver) (*ToolSchema, error) {
	if decl.ToolDescription() == "" {
		return nil, fmt.Errorf("tool '%s' missing description", decl.ToolName())
	}

	props := make(map[string]PropertySchema)
	var required []string

	for _, input := range decl.ToolInputs() {
		ps := YoruTypeToJSONSchemaWith(input.FieldTypeExpr(), resolver)
		if ann := input.FieldAnnotation(); ann != nil && ann.Name == "doc" {
			ps.Description = ann.Value
		}
		props[input.FieldName()] = ps
		if !fieldIsOptional(input) {
			required = append(required, input.FieldName())
		}
	}

	ts := &ToolSchema{
		Name:        decl.ToolName(),
		Description: decl.ToolDescription(),
		InputSchema: InputSchema{
			Type:       "object",
			Properties: props,
			Required:   required,
		},
	}
	if outputs := decl.ToolOutputs(); len(outputs) > 0 {
		oprops := make(map[string]PropertySchema)
		var orequired []string
		for _, out := range outputs {
			ps := YoruTypeToJSONSchemaWith(out.FieldTypeExpr(), resolver)
			if ann := out.FieldAnnotation(); ann != nil && ann.Name == "doc" {
				ps.Description = ann.Value
			}
			oprops[out.FieldName()] = ps
			if !strings.HasPrefix(out.FieldTypeExpr(), "Option[") {
				orequired = append(orequired, out.FieldName())
			}
		}
		ts.OutputSchema = &OutputSchema{
			Type:       "object",
			Properties: oprops,
			Required:   orequired,
		}
	}
	return ts, nil
}
