package stdlib

import (
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
)

// Diff.unified produces a unified-diff string suitable for surfacing
// edits back to an LLM. Header path defaults to "file" when omitted.

func TestDiff_Identical_EmptyResult(t *testing.T) {
	res := callMethod(t, &DiffProvider{}, "unified",
		&interpreter.StringVal{V: "a\nb\nc\n"},
		&interpreter.StringVal{V: "a\nb\nc\n"},
	)
	s := res.(*interpreter.StringVal).V
	assert.Equal(t, "", s)
}

func TestDiff_ShowsModifiedLine(t *testing.T) {
	res := callMethod(t, &DiffProvider{}, "unified",
		&interpreter.StringVal{V: "alpha\nbeta\ngamma\n"},
		&interpreter.StringVal{V: "alpha\nBETA\ngamma\n"},
	)
	s := res.(*interpreter.StringVal).V
	assert.Contains(t, s, "-beta")
	assert.Contains(t, s, "+BETA")
}

func TestDiff_ShowsAddedLine(t *testing.T) {
	res := callMethod(t, &DiffProvider{}, "unified",
		&interpreter.StringVal{V: "a\nb\n"},
		&interpreter.StringVal{V: "a\nb\nc\n"},
	)
	s := res.(*interpreter.StringVal).V
	assert.Contains(t, s, "+c")
}

func TestDiff_ShowsRemovedLine(t *testing.T) {
	res := callMethod(t, &DiffProvider{}, "unified",
		&interpreter.StringVal{V: "a\nb\nc\n"},
		&interpreter.StringVal{V: "a\nc\n"},
	)
	s := res.(*interpreter.StringVal).V
	assert.Contains(t, s, "-b")
}

func TestDiff_HeaderUsesProvidedPath(t *testing.T) {
	res := callMethod(t, &DiffProvider{}, "unified_named",
		&interpreter.StringVal{V: "a\n"},
		&interpreter.StringVal{V: "b\n"},
		&interpreter.StringVal{V: "src/main.go"},
	)
	s := res.(*interpreter.StringVal).V
	assert.True(t, strings.Contains(s, "src/main.go"),
		"header should mention the supplied path, got: %s", s)
}
