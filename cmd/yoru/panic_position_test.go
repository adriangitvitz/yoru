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
		"mut y = Map.of(\"k\", 2).get(\"k\")\n" +
		"y += true\n"
	path := filepath.Join(t.TempDir(), "boom.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "boom.yr:3:1", "stderr must name file:line:col, got: %s", r.stderr)
	assert.Contains(t, r.stderr, "y += true", "stderr must show the offending source line")
	assert.Contains(t, r.stderr, "mut y = Map.of(\"k\", 2).get(\"k\")", "stderr must show one context line above")
	assert.Contains(t, r.stderr, "cannot apply '+=' to Int and Bool", "original runtime error text must survive")
}

func TestCLI_Run_PanicInsideExpression_ShowsStatementPosition(t *testing.T) {
	src := "// leading comment\n" +
		"for item in Map.of(\"k\", 5).get(\"k\") {\n" +
		"  println(item)\n" +
		"}\n"
	path := filepath.Join(t.TempDir(), "forin.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "forin.yr:2:1", "position of the for statement, got: %s", r.stderr)
	assert.Contains(t, r.stderr, "for item in Map.of(\"k\", 5).get(\"k\") {")
	assert.Contains(t, r.stderr, "// leading comment", "context line above")
}

func TestCLI_Run_PanicMessage_PreservesRuntimeErrorText(t *testing.T) {
	src := "mut a = Map.of(\"k\", [1, 2]).get(\"k\")\n" +
		"a += \"nope\"\n"
	path := filepath.Join(t.TempDir(), "msg.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "cannot apply '+=' to List and String")
	assert.Contains(t, r.stderr, "msg.yr:2:")
}

func TestCLI_Run_PanicOnFirstLine_OmitsContextAbove(t *testing.T) {
	src := "for x in Map.of(\"k\", 7).get(\"k\") {\n}\n"
	path := filepath.Join(t.TempDir(), "first.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "first.yr:1:1")
	assert.NotContains(t, r.stderr, " | \n", "no phantom context line above line 1")
}

func TestCLI_Run_PanicInsideMain_ShowsInnerStatementPosition(t *testing.T) {
	src := "fn main() {\n" +
		"  println(\"start\")\n" +
		"  let v = Map.of(\"k\", true).get(\"k\")\n" +
		"  println(1 + v)\n" +
		"}\n"
	path := filepath.Join(t.TempDir(), "inmain.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "inmain.yr:4:3", "position of the failing statement inside main, got: %s", r.stderr)
	assert.Contains(t, r.stderr, "println(1 + v)")
}

func TestCLI_Run_PanicInNestedFunction_ShowsCalleeStatement(t *testing.T) {
	src := "fn inner(x: Int) -> Int {\n" +
		"  let v = Map.of(\"k\", \"s\").get(\"k\")\n" +
		"  x + v\n" +
		"}\n" +
		"fn main() {\n" +
		"  println(inner(1))\n" +
		"}\n"
	path := filepath.Join(t.TempDir(), "nested.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "nested.yr:3:3", "position inside the callee, got: %s", r.stderr)
	assert.Contains(t, r.stderr, "x + v")
}

func TestCLI_Run_PanicAfterCallReturns_ShowsCallerStatement(t *testing.T) {
	src := "fn helper() -> Int {\n" +
		"  let a = 1\n" +
		"  a\n" +
		"}\n" +
		"fn main() {\n" +
		"  let v = Map.of(\"k\", true).get(\"k\")\n" +
		"  println(helper() + v)\n" +
		"}\n"
	path := filepath.Join(t.TempDir(), "after.yr")
	require.NoError(t, os.WriteFile(path, []byte(src), 0o644))

	r := runYoru(t, []string{"run", path}, "")
	assert.Equal(t, 3, r.exitCode)
	assert.Contains(t, r.stderr, "after.yr:7:3", "position of the caller statement, got: %s", r.stderr)
	assert.Contains(t, r.stderr, "println(helper() + v)")
}
