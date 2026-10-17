package interpreter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type MemoryFileReader struct {
	Files map[string]string
	Dirs  map[string][]string
}

func (m *MemoryFileReader) ReadFile(path string) (string, error) {
	if content, ok := m.Files[path]; ok {
		return content, nil
	}
	return "", &fileNotFoundError{path: path}
}

func (m *MemoryFileReader) ListDir(path string) ([]string, error) {
	if files, ok := m.Dirs[path]; ok {
		return files, nil
	}
	return nil, &fileNotFoundError{path: path}
}

func (m *MemoryFileReader) IsDir(path string) bool {
	_, ok := m.Dirs[path]
	return ok
}

type fileNotFoundError struct {
	path string
}

func (e *fileNotFoundError) Error() string {
	return "not found: " + e.path
}

func evalWithImports(t *testing.T, mainSrc string, files map[string]string, baseDir string) (Value, error) {
	t.Helper()

	fr := &MemoryFileReader{
		Files: files,
		Dirs:  make(map[string][]string),
	}

	interp := NewInterpreter()
	interp.SetFileReader(fr)
	interp.SetBaseDir(baseDir)

	l := lexer.New(mainSrc)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("parse error: %s", strings.Join(p.Errors(), "; "))
	}

	if err := interp.ProcessImports(prog); err != nil {
		return nil, err
	}

	result, err := interp.EvalProgram(prog)
	if err != nil {
		return nil, err
	}
	return result.LastValue, nil
}

func evalWithImportsAndDirs(t *testing.T, mainSrc string, files map[string]string, dirs map[string][]string, baseDir string) (Value, error) {
	t.Helper()

	fr := &MemoryFileReader{
		Files: files,
		Dirs:  dirs,
	}

	interp := NewInterpreter()
	interp.SetFileReader(fr)
	interp.SetBaseDir(baseDir)

	l := lexer.New(mainSrc)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("parse error: %s", strings.Join(p.Errors(), "; "))
	}

	if err := interp.ProcessImports(prog); err != nil {
		return nil, err
	}

	result, err := interp.EvalProgram(prog)
	if err != nil {
		return nil, err
	}
	return result.LastValue, nil
}

func TestImport_SimpleFile_BindsValues(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `let greeting = "hello from lib"`,
	}
	val, err := evalWithImports(t, `
		import "./lib"
		greeting
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "hello from lib", val.Inspect())
}

func TestImport_NamedImport_NamespacedAccess(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `let greeting = "hello from lib"`,
	}
	val, err := evalWithImports(t, `
		import "./lib" as B
		B.greeting
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "hello from lib", val.Inspect())
}

func TestImport_SelectiveImport_OnlyNamed(t *testing.T) {
	files := map[string]string{
		"/project/math.yr": `
			fn add(a: Int, b: Int) -> Int { a + b }
			fn sub(a: Int, b: Int) -> Int { a - b }
		`,
	}
	val, err := evalWithImports(t, `
		import { add } from "./math"
		add(3, 4)
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "7", val.Inspect())
}

func TestImport_DirectoryImport_AllFiles(t *testing.T) {
	files := map[string]string{
		"/project/models/user.yr":  `let user_name = "alice"`,
		"/project/models/order.yr": `let order_id = 42`,
	}
	dirs := map[string][]string{
		"/project/models": {"user.yr", "order.yr"},
	}
	val, err := evalWithImportsAndDirs(t, `
		import "./models"
		user_name
	`, files, dirs, "/project")
	require.NoError(t, err)
	assert.Equal(t, "alice", val.Inspect())
}

func TestImport_CachedEvaluation_OnlyOnce(t *testing.T) {
	files := map[string]string{
		"/project/counter.yr": `let counter_val = 1`,
		"/project/a.yr":       `import "./counter"`,
	}
	val, err := evalWithImports(t, `
		import "./counter"
		import "./a"
		counter_val
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "1", val.Inspect())
}

func TestImport_PrivateNames_Hidden(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `
			let _secret = "hidden"
			let public_val = "visible"
		`,
	}
	val, err := evalWithImports(t, `
		import "./lib"
		public_val
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "visible", val.Inspect())

	val2, err := evalWithImports(t, `
		import "./lib"
		_secret
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "nil", val2.Inspect())
}

func TestImport_PrivateNames_UsableInternally(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `
			let _multiplier = 10
			fn multiply(x: Int) -> Int { x * _multiplier }
		`,
	}
	val, err := evalWithImports(t, `
		import "./lib"
		multiply(5)
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "50", val.Inspect())
}

func TestImport_NoNameCollision_WithAliases(t *testing.T) {
	files := map[string]string{
		"/project/a.yr": `let value = "from_a"`,
		"/project/b.yr": `let value = "from_b"`,
	}
	val, err := evalWithImports(t, `
		import "./a" as A
		import "./b" as B
		A.value
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "from_a", val.Inspect())

	val2, err := evalWithImports(t, `
		import "./a" as A
		import "./b" as B
		B.value
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "from_b", val2.Inspect())
}

func TestImport_NamedImport_NoPollution(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `let greeting = "hello"`,
	}
	val, err := evalWithImports(t, `
		import "./lib" as B
		greeting
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "nil", val.Inspect())
}

func TestImport_DirectCycle_Error(t *testing.T) {
	files := map[string]string{
		"/project/a.yr": `import "./b"`,
		"/project/b.yr": `import "./a"`,
	}
	_, err := evalWithImports(t, `import "./a"`, files, "/project")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "import cycle")
}

func TestImport_IndirectCycle_Error(t *testing.T) {
	files := map[string]string{
		"/project/a.yr": `import "./b"`,
		"/project/b.yr": `import "./c"`,
		"/project/c.yr": `import "./a"`,
	}
	_, err := evalWithImports(t, `import "./a"`, files, "/project")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "import cycle")
}

func TestImport_SelfImport_Error(t *testing.T) {
	files := map[string]string{
		"/project/a.yr": `import "./a"`,
	}
	_, err := evalWithImports(t, `import "./a"`, files, "/project")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "import cycle")
}

func TestImport_FileNotFound_Error(t *testing.T) {
	files := map[string]string{}
	_, err := evalWithImports(t, `import "./nonexistent"`, files, "/project")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestImport_ParseError_InImported(t *testing.T) {
	files := map[string]string{
		"/project/bad.yr": `let x = !!!`,
	}
	_, err := evalWithImports(t, `import "./bad"`, files, "/project")
	require.Error(t, err)
	errStr := err.Error()
	assert.True(t, strings.Contains(errStr, "parse error") || strings.Contains(errStr, "bad.yr"),
		"error should mention parse error or file name, got: %s", errStr)
}

func TestImport_ImportedFunctions_WithClosures(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `
			let base = 100
			fn add_base(x: Int) -> Int { x + base }
		`,
	}
	val, err := evalWithImports(t, `
		import "./lib"
		add_base(42)
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "142", val.Inspect())
}

func TestImport_ExplicitExport_HidesNonExported(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `
export fn public_fn() -> Int { 42 }
fn _private_fn() -> Int { 99 }
let helper = 10
`,
	}
	val, err := evalWithImports(t, `
		import "./lib"
		public_fn()
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "42", val.Inspect())
}

func TestImport_ExplicitExport_NonExportedNotVisible(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `
export fn public_fn() -> Int { 42 }
let helper = 10
`,
	}
	val, err := evalWithImports(t, `
		import "./lib"
		helper
	`, files, "/project")
	require.NoError(t, err)
	_, isNil := val.(*NilVal)
	assert.True(t, isNil, "expected non-exported 'helper' to be nil, got %s", val.Inspect())
}

func TestImport_NoExportStatements_FallsBackToConvention(t *testing.T) {
	files := map[string]string{
		"/project/lib.yr": `
fn public_fn() -> Int { 42 }
let helper = 10
`,
	}
	val, err := evalWithImports(t, `
		import "./lib"
		helper
	`, files, "/project")
	require.NoError(t, err)
	assert.Equal(t, "10", val.Inspect())
}
