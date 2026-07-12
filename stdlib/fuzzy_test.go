package stdlib

import (
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Fuzzy.find_replace: 4-level progressive matcher inspired by Codex
// CLI's seek_sequence (and llm_tools' fuzzy crate). Levels:
//   exact → trim_trailing → trim_all → unicode_normalized
// Levels 3+ also preserve the original line's indentation when
// splicing in the replacement, so an LLM emitting "// new" with no
// leading whitespace still slots into a `    // new` slot.

func fuzzyResult(t *testing.T, v interpreter.Value) (string, string, int64) {
	t.Helper()
	obj, ok := v.(*interpreter.ObjectVal)
	require.True(t, ok, "expected ObjectVal, got %T (%s)", v, v.Inspect())
	result := obj.Fields["result"].(*interpreter.StringVal).V
	level := obj.Fields["match_level"].(*interpreter.StringVal).V
	reps := obj.Fields["replacements"].(*interpreter.IntVal).V
	return result, level, reps
}

func TestFuzzy_ExactMatch(t *testing.T) {
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: "line1\nold\nline3\n"},
		&interpreter.StringVal{V: "old"},
		&interpreter.StringVal{V: "new"},
		&interpreter.IntVal{V: 0},
	)
	out, level, reps := fuzzyResult(t, res)
	assert.Equal(t, "line1\nnew\nline3\n", out)
	assert.Equal(t, "exact", level)
	assert.Equal(t, int64(1), reps)
}

func TestFuzzy_TrimTrailingWhitespace(t *testing.T) {
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: "alpha   \nbeta\n"},
		&interpreter.StringVal{V: "alpha"},
		&interpreter.StringVal{V: "ALPHA"},
		&interpreter.IntVal{V: 0},
	)
	out, level, _ := fuzzyResult(t, res)
	assert.Contains(t, out, "ALPHA")
	assert.Equal(t, "trim_trailing", level)
}

func TestFuzzy_TrimAll_PreservesOriginalIndent(t *testing.T) {
	// Haystack line has 4-space leading indent; the LLM's needle does not.
	// Match should succeed at trim_all AND the replacement should land at
	// the original indent.
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: "fn main() {\n    println(\"old\")\n}\n"},
		&interpreter.StringVal{V: "println(\"old\")"},
		&interpreter.StringVal{V: "println(\"new\")"},
		&interpreter.IntVal{V: 0},
	)
	out, level, _ := fuzzyResult(t, res)
	assert.Equal(t, "trim_all", level)
	assert.Contains(t, out, "    println(\"new\")", "indentation must be preserved")
}

func TestFuzzy_UnicodeNormalized_SmartQuotes(t *testing.T) {
	// File has straight quotes; needle has smart quotes.
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: "let s = \"hi\"\n"},
		&interpreter.StringVal{V: "let s = “hi”"},
		&interpreter.StringVal{V: "let s = \"bye\""},
		&interpreter.IntVal{V: 0},
	)
	out, level, _ := fuzzyResult(t, res)
	assert.Equal(t, "unicode_normalized", level)
	assert.Contains(t, out, "bye")
}

func TestFuzzy_NoMatch_ReturnsErr(t *testing.T) {
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: "alpha\nbeta\n"},
		&interpreter.StringVal{V: "nonexistent"},
		&interpreter.StringVal{V: "x"},
		&interpreter.IntVal{V: 0},
	)
	ev, ok := res.(*interpreter.EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*interpreter.ObjectVal)
	assert.Equal(t, "fuzzy_no_match", errObj.Fields["kind"].(*interpreter.StringVal).V)
}

func TestFuzzy_MultiLineNeedle(t *testing.T) {
	hay := "before\nfn old() {\n    body\n}\nafter\n"
	needle := "fn old() {\n    body\n}"
	new := "fn new() {\n    body2\n}"
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: hay},
		&interpreter.StringVal{V: needle},
		&interpreter.StringVal{V: new},
		&interpreter.IntVal{V: 0},
	)
	out, level, _ := fuzzyResult(t, res)
	assert.Equal(t, "exact", level)
	assert.Contains(t, out, "fn new")
	assert.Contains(t, out, "body2")
	assert.NotContains(t, out, "fn old")
}

func TestFuzzy_CountLimits_Replacements(t *testing.T) {
	// Three occurrences of "x"; count=2 must leave the third intact.
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: "x\ny\nx\nz\nx\n"},
		&interpreter.StringVal{V: "x"},
		&interpreter.StringVal{V: "X"},
		&interpreter.IntVal{V: 2},
	)
	out, _, reps := fuzzyResult(t, res)
	assert.Equal(t, "X\ny\nX\nz\nx\n", out)
	assert.Equal(t, int64(2), reps)
}

func TestFuzzy_EmptyNeedle_Errors(t *testing.T) {
	res := callMethod(t, &FuzzyProvider{}, "find_replace",
		&interpreter.StringVal{V: "anything\n"},
		&interpreter.StringVal{V: ""},
		&interpreter.StringVal{V: "x"},
		&interpreter.IntVal{V: 0},
	)
	ev, ok := res.(*interpreter.EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Err", ev.Variant)
}
