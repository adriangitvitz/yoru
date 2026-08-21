package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Build-time multi-file validation (close-governance-bypasses, group 5):
// `yoru build` typechecks the transitive import surface even though
// embedding stays single-file.

func TestCLI_Build_MultiFile_ImportEffectViolation_FailsBuild(t *testing.T) {
	tmp := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "lib"), 0o755))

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

tool Local {
  description: "l"
  input { x: String }
  output: String
  fn run(self, i: Local.Input) -> String { i.x }
}

mcp S {
  tools: [Local],
}
`
	entryPath := filepath.Join(tmp, "main.yr")
	require.NoError(t, os.WriteFile(entryPath, []byte(entrySrc), 0o644))

	outBin := filepath.Join(tmp, "server")
	r := runYoru(t, []string{"build", "--target", "mcp", "--output", outBin, entryPath}, "")
	assert.NotEqual(t, 0, r.exitCode, "build must fail on imported effect violation")
	assert.Contains(t, r.stderr, "type error")
	assert.Contains(t, r.stderr, "effect 'HTTP' used but not declared")
	assert.NoFileExists(t, outBin)
}
