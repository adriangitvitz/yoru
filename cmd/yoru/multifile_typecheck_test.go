package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Multi-file typechecking (close-governance-bypasses, spec
// multi-file-governance): imported files are typechecked before anything
// runs; legal same-named private helpers across files don't false-positive.

func TestCLI_Run_MultiFile_TypechecksImports(t *testing.T) {
	tmp := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "lib"), 0o755))

	// The imported tool declares DB effects but calls HTTP.get — a static
	// effect violation that must be caught before any statement runs.
	// (Effect checking is opt-in on the declared set; an empty/absent set
	// means ungoverned by design.)
	libSrc := `
tool Fetcher {
  description: "f"
  input { url: String }
  output: String
  effect: [DB]
  fn run(self, i: Fetcher.Input) -> String effect [DB] {
    HTTP.get(i.url)
  }
}
`
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "lib", "fetcher.yr"), []byte(libSrc), 0o644))

	entrySrc := `import "lib/fetcher"
println("this must never print")
`
	entryPath := filepath.Join(tmp, "main.yr")
	require.NoError(t, os.WriteFile(entryPath, []byte(entrySrc), 0o644))

	r := runYoru(t, []string{"run", entryPath}, "")
	assert.Equal(t, 2, r.exitCode, "type errors exit 2; stderr=%s stdout=%s", r.stderr, r.stdout)
	assert.Contains(t, r.stderr, "type error")
	assert.NotContains(t, r.stdout, "this must never print", "nothing may execute before the gate")
}

func TestCLI_Run_MultiFile_LegalDuplicatePrivates_NoFalsePositive(t *testing.T) {
	tmp := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "a"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "b"), 0o755))

	// Two files, each with a PRIVATE same-named helper. Exported fns
	// differ. This must not collide.
	aSrc := "fn helper() -> Int { 1 }\nexport fn value_a() -> Int { helper() }\n"
	bSrc := "fn helper() -> Int { 2 }\nexport fn value_b() -> Int { helper() }\n"
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "a", "a.yr"), []byte(aSrc), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "b", "b.yr"), []byte(bSrc), 0o644))

	entrySrc := `import "a/a"
import "b/b"
println(to_string(value_a() + value_b()))
`
	entryPath := filepath.Join(tmp, "main.yr")
	require.NoError(t, os.WriteFile(entryPath, []byte(entrySrc), 0o644))

	r := runYoru(t, []string{"run", entryPath}, "")
	assert.Equal(t, 0, r.exitCode, "legal duplicates must pass; stderr=%s", r.stderr)
	assert.Contains(t, r.stdout, "3")
}
