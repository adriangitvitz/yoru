package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Static/runtime manifest divergence check (close-governance-bypasses,
// task 4.3): the statically-bound manifest (from the pre-eval AST walk)
// and the runtime-collected set (BuildManifest after evaluation) must
// agree. A divergence means the static view missed something — it must
// be loud, not silent.

func parseForDivergence(t *testing.T, src string) *parser.Program {
	t.Helper()
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	require.Empty(t, p.Errors())
	return prog
}

func TestManifestDivergence_IdenticalSets_Agree(t *testing.T) {
	src := `
capability cap1 { effect: [Crypto] }
tool T {
  description: "t"
  input { x: String }
  output: String
  effect: [Crypto]
  capability: [.cap1]
  fn run(self, i: T.Input) -> String effect [Crypto] { Crypto.sha256(i.x) }
}
"done"
`
	interp := NewInterpreter()
	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	runtimeManifest := interp.BuildManifest()
	prog := parseForDivergence(t, src)
	programs, cerr := interp.CollectImportASTs(prog)
	require.NoError(t, cerr)
	staticManifest := manifest.FromPrograms(programs)

	assert.True(t, manifestsEqual(runtimeManifest, staticManifest),
		"runtime and static manifests must agree")
}

func TestCheckManifestDivergence_Identical_NoPanic(t *testing.T) {
	src := `
capability cap1 { effect: [Crypto] }
tool T {
  description: "t"
  input { x: String }
  output: String
  effect: [Crypto]
  capability: [.cap1]
  fn run(self, i: T.Input) -> String effect [Crypto] { Crypto.sha256(i.x) }
}
`
	interp := NewInterpreter()
	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	runtime := interp.BuildManifest()
	programs, cerr := interp.CollectImportASTs(parseForDivergence(t, src))
	require.NoError(t, cerr)
	static := manifest.FromPrograms(programs)

	assert.NotPanics(t, func() {
		CheckManifestDivergence(runtime, static)
	})
}

func TestCheckManifestDivergence_ExtraRuntimeConstruct_Panics(t *testing.T) {
	src := `
tool A {
  description: "a"
  input { x: String }
  output: String
  effect: []
  fn run(self, i: A.Input) -> String { i.x }
}
`
	interp := NewInterpreter()
	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	runtime := interp.BuildManifest()
	// Simulate the static view missing a construct.
	static := manifest.FromPrograms(nil)

	assert.Panics(t, func() {
		CheckManifestDivergence(runtime, static)
	}, "extra runtime construct must be loud")
}

func TestCheckManifestDivergence_MissingRuntimeConstruct_Panics(t *testing.T) {
	src := `
tool A {
  description: "a"
  input { x: String }
  output: String
  effect: []
  fn run(self, i: A.Input) -> String { i.x }
}
`
	interp := NewInterpreter()
	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	// Empty runtime set, non-empty static set.
	empty := manifest.FromPrograms(nil)
	programs, cerr := interp.CollectImportASTs(parseForDivergence(t, src))
	require.NoError(t, cerr)
	static := manifest.FromPrograms(programs)
	require.NotEmpty(t, static.Constructs)

	assert.Panics(t, func() {
		CheckManifestDivergence(empty, static)
	}, "missing runtime construct must be loud")
}
