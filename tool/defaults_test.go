package tool

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type defaultedField struct {
	testFieldLike
	def json.RawMessage
}

func (f *defaultedField) FieldDefaultJSON() (json.RawMessage, bool) { return f.def, f.def != nil }

func TestSchema_LiteralDefaultsAppearInInputSchema(t *testing.T) {
	decl := &toolDeclForTest{name: "T", description: "d", inputs: []FieldLike{
		&defaultedField{testFieldLike{name: "limit", typeExpr: "Int", hasDefault: true}, json.RawMessage("10")},
		&defaultedField{testFieldLike{name: "strict", typeExpr: "Bool", hasDefault: true}, json.RawMessage("false")},
		&testFieldLike{name: "q", typeExpr: "String"},
	}}
	ts, err := FromAST(decl)
	require.NoError(t, err)
	out, err := ts.ToMCPJSON()
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"T","description":"d","inputSchema":{"type":"object","properties":{"limit":{"type":"integer","default":10},"strict":{"type":"boolean","default":false},"q":{"type":"string"}},"required":["q"]}}`, string(out))
}
