package interpreter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Parse-only import walker (close-governance-bypasses, D1): resolves the
// transitive import graph exactly as eval-time ProcessImports does, but
// never evaluates. Tests use a real filesystem via osFileReader-equivalent.

type testFileReader struct{}

func (testFileReader) ReadFile(path string) (string, error) {
	data, err := os.ReadFile(path)
		return string(data), err
}
func (testFileReader) ListDir(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out, nil
}
func (testFileReader) IsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}


// parseSrc lexes+parses a source string, failing the test on parse errors.
func parseSrc(t *testing.T, src string) *parser.Program {
	t.Helper()
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	require.Empty(t, p.Errors())
	return prog
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}
	return dir
}

func newCollectingInterp(t *testing.T, dir string) *Interpreter {
	t.Helper()
	interp := NewInterpreter()
	interp.SetFileReader(testFileReader{})
	interp.SetBaseDir(dir)
	return interp
}

func TestCollectImportASTs_EntryPlusTransitive(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.yr":   "import \"lib/helpers\"\nlet x = 1\n",
		"lib/helpers.yr": "import \"deep\"\nlet h = 2\n",
		"lib/deep.yr":    "let d = 3\n",
	})
	interp := newCollectingInterp(t, dir)

	prog := parseSrc(t, "import \"lib/helpers\"\nlet x = 1\n")
	programs, err := interp.CollectImportASTs(prog)
	require.NoError(t, err)
	assert.Len(t, programs, 3, "entry + helpers + deep")
}

func TestCollectImportASTs_DiamondDeduplicated(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.yr":  "import \"a\"\nimport \"b\"\n",
		"a.yr":     "import \"shared\"\nlet a = 1\n",
		"b.yr":     "import \"shared\"\nlet b = 2\n",
		"shared.yr": "let s = 3\n",
	})
	interp := newCollectingInterp(t, dir)

	prog := parseSrc(t, "import \"a\"\nimport \"b\"\n")
	programs, err := interp.CollectImportASTs(prog)
	require.NoError(t, err)
	assert.Len(t, programs, 4, "entry + a + b + shared (shared deduplicated to one)")
}

func TestCollectImportASTs_CycleTerminates(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.yr": "import \"x\"\n",
		"x.yr":    "import \"y\"\nlet x = 1\n",
		"y.yr":    "import \"x\"\nlet y = 2\n",
	})
	interp := newCollectingInterp(t, dir)

	prog := parseSrc(t, "import \"x\"\n")
	programs, err := interp.CollectImportASTs(prog)
	require.NoError(t, err, "cycles must terminate in a parse-only pass")
	assert.Len(t, programs, 3)
}

func TestCollectImportASTs_MissingImportErrors(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.yr": "import \"ghost\"\n",
	})
	interp := newCollectingInterp(t, dir)
	prog := parseSrc(t, "import \"ghost\"\n")
	_, err := interp.CollectImportASTs(prog)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "import not found")
}

func TestCollectImportASTs_DirectoryImportExpanded(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.yr":       "import \"pkg\"\n",
		"pkg/one.yr":    "let one = 1\n",
		"pkg/two.yr":    "let two = 2\n",
		"pkg/readme.md": "not yoru",
	})
	interp := newCollectingInterp(t, dir)
	prog := parseSrc(t, "import \"pkg\"\n")
	programs, err := interp.CollectImportASTs(prog)
	require.NoError(t, err)
	assert.Len(t, programs, 3, "entry + one + two (.md skipped)")
}
