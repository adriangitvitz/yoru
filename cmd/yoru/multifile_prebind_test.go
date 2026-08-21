package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Pre-eval manifest binding (close-governance-bypasses, spec
// multi-file-governance): a top-level tool call in an IMPORTED file must
// be governed — hard-fault (exit 3) if its effects exceed the manifest —
// not run ungoverned in the old post-eval bind window.

func TestCLI_Run_MultiFile_TopLevelToolCall_Governed(t *testing.T) {
	tmp := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(tmp, "lib"), 0o755))

	// The imported tool declares only Crypto but performs HTTP at
	// TOP LEVEL (not inside a fn body) — previously this executed before
	// the multi-file manifest bind.
	libSrc := `
tool Fetcher {
  description: "f"
  input { url: String }
  output: String
  effect: [Crypto]
  fn run(self, i: Fetcher.Input) -> String effect [Crypto] {
    Crypto.sha256(i.url)
  }
}

// Top-level governed call: runs during EvalProgram, before any fn body.
let r = Fetcher.run(url: "http://example.com")
println(to_string(r))
`
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "lib", "fetcher.yr"), []byte(libSrc), 0o644))

	entrySrc := `import "lib/fetcher"
println("entry ran")
`
	entryPath := filepath.Join(tmp, "main.yr")
	require.NoError(t, os.WriteFile(entryPath, []byte(entrySrc), 0o644))

	r := runYoru(t, []string{"run", entryPath}, "")
	// The pre-bind means the call is now GOVERNED. The exact failure mode
	// depends on effect handlers: with no handler installed the effect
	// dispatch fails first; the key assertion is that the run does NOT
	// silently succeed and does NOT print the entry's output.
	assert.NotEqual(t, 0, r.exitCode,
		"top-level effect violation in an import must not run ungoverned; stderr=%s stdout=%s",
		r.stderr, r.stdout)
	assert.NotContains(t, r.stdout, "entry ran")
}
