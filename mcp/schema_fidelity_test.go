package mcp

import (
	"encoding/json"
	"testing"

	"github.com/adriangitvitz/yoru/tool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_ToolsList_KeepsFullPropertySchema(t *testing.T) {
	registry := tool.NewRegistry()
	inner := tool.PropertySchema{Type: "object", Properties: map[string]tool.PropertySchema{"id": {Type: "string"}}, Required: []string{"id"}}
	schema := &tool.ToolSchema{
		Name:        "rich",
		Description: "rich schema",
		InputSchema: tool.InputSchema{
			Type: "object",
			Properties: map[string]tool.PropertySchema{
				"mode":  {Type: "string", Enum: []string{"fast", "slow"}},
				"limit": {Type: "integer", Default: json.RawMessage("10")},
				"items": {Type: "array", Items: &inner},
				"op":    {AnyOf: []tool.PropertySchema{{Type: "object", Properties: map[string]tool.PropertySchema{"kind": {Const: "Insert"}}, Required: []string{"kind"}}}},
			},
			Required: []string{"mode"},
		},
	}
	require.NoError(t, registry.Register(schema, func(json.RawMessage) (string, error) { return "ok", nil }))
	s := NewServer(ServerConfig{Name: "s", Version: "1", Tools: registry})
	initServer(t, s)

	resp := s.HandleRequest(makeRequest("tools/list", 1, map[string]any{}))
	data, err := json.Marshal(resp.Result)
	require.NoError(t, err)
	assert.JSONEq(t, `{"tools":[{"name":"rich","description":"rich schema","inputSchema":{"type":"object","properties":{
		"mode":{"type":"string","enum":["fast","slow"]},
		"limit":{"type":"integer","default":10},
		"items":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}},
		"op":{"anyOf":[{"type":"object","properties":{"kind":{"const":"Insert"}},"required":["kind"]}]}
	},"required":["mode"]}}]}`, string(data))
}
