package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLI_Run_Panic_ShowsPositionAndSnippet(t *testing.T) {
	src := "let x = 1\n" +
		"mut y = [2][0]\n" +
		"y += true\n"
	path := filepath.Join(t.TempDir(), "boom.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "boom.yr:3:1", "stderr must name file:line:col, got: %s", r.stderr)
	assert.Contains(t, r.stderr, "y += true", "stderr must show the offending source line")
	assert.Contains(t, r.stderr, "mut y = [2][0]", "stderr must show one context line above")
	assert.Contains(t, r.stderr, "cannot apply '+=' to Int and Bool", "original runtime error text must survive")
}

func TestCLI_Run_PanicInsideExpression_ShowsStatementPosition(t *testing.T) {
	src := "// leading comment\n" +
		"for item in 5 {\n" +
		"  println(item)\n" +
		"}\n"
	path := filepath.Join(t.TempDir(), "forin.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "forin.yr:2:1", "position of the for statement, got: %s", r.stderr)
	assert.Contains(t, r.stderr, "for item in 5 {")
	assert.Contains(t, r.stderr, "// leading comment", "context line above")
}

func TestCLI_Run_PanicMessage_PreservesRuntimeErrorText(t *testing.T) {
	src := "mut a = [[1, 2]][0]\n" +
		"a += \"nope\"\n"
	path := filepath.Join(t.TempDir(), "msg.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "cannot apply '+=' to List and String")
	assert.Contains(t, r.stderr, "msg.yr:2:")
}

func TestCLI_Run_PanicOnFirstLine_OmitsContextAbove(t *testing.T) {
	src := "for x in 7 {\n}\n"
	path := filepath.Join(t.TempDir(), "first.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "first.yr:1:1")
	assert.NotContains(t, r.stderr, " | \n", "no phantom context line above line 1")
}
