package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuild_MCPTemplate_InvokesToolsWithUntrustedArguments(t *testing.T) {
	assert.True(t, strings.Contains(mcpMainTemplate, "interp.InvokeToolJSONLabelled(name, args, interpreter.LabelUntrusted)"),
		"tools exported over MCP receive arguments from an external client and must enter untrusted")
	assert.False(t, strings.Contains(mcpMainTemplate, "interp.InvokeToolJSON(name, args)"))
}
