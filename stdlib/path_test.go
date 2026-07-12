package stdlib

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Path effect provider — pure-Go path manipulation backed by
// path/filepath. Separate from FS so non-IO code can compose paths
// without taking the FS dependency (and so sandboxing utilities live
// next to the algorithms they enforce).

func pathProvider() *PathProvider {
	return &PathProvider{}
}

func TestPath_Join_TwoParts(t *testing.T) {
	res := callMethod(t, pathProvider(), "join",
		&interpreter.ListVal{Elements: []interpreter.Value{
			&interpreter.StringVal{V: "a"},
			&interpreter.StringVal{V: "b"},
		}},
	)
	s := res.(*interpreter.StringVal).V
	assert.Equal(t, filepath.Join("a", "b"), s)
}

func TestPath_Join_Empty(t *testing.T) {
	res := callMethod(t, pathProvider(), "join",
		&interpreter.ListVal{Elements: []interpreter.Value{}},
	)
	assert.Equal(t, "", res.(*interpreter.StringVal).V)
}

func TestPath_Join_NormalizesSlashesAndDots(t *testing.T) {
	res := callMethod(t, pathProvider(), "join",
		&interpreter.ListVal{Elements: []interpreter.Value{
			&interpreter.StringVal{V: "a"},
			&interpreter.StringVal{V: "./b"},
			&interpreter.StringVal{V: "c"},
		}},
	)
	assert.Equal(t, filepath.Join("a", "b", "c"), res.(*interpreter.StringVal).V)
}

func TestPath_Resolve_ExistingFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.txt")
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))

	res := callMethod(t, pathProvider(), "resolve", &interpreter.StringVal{V: p})
	s, ok := res.(*interpreter.StringVal)
	require.True(t, ok, "got %T (%s)", res, res.Inspect())
	assert.True(t, filepath.IsAbs(s.V))
}

func TestPath_Resolve_NonExisting_StillReturnsAbs(t *testing.T) {
	res := callMethod(t, pathProvider(), "resolve",
		&interpreter.StringVal{V: "./does-not-exist-yoru"})
	s, ok := res.(*interpreter.StringVal)
	require.True(t, ok)
	assert.True(t, filepath.IsAbs(s.V), "resolve must hand back an absolute path even when target is missing")
}

func TestPath_Dirname_Basename_Extname(t *testing.T) {
	p := pathProvider()
	dir := callMethod(t, p, "dirname", &interpreter.StringVal{V: "/a/b/c.txt"}).(*interpreter.StringVal).V
	base := callMethod(t, p, "basename", &interpreter.StringVal{V: "/a/b/c.txt"}).(*interpreter.StringVal).V
	ext := callMethod(t, p, "extname", &interpreter.StringVal{V: "/a/b/c.txt"}).(*interpreter.StringVal).V

	assert.Equal(t, "/a/b", dir)
	assert.Equal(t, "c.txt", base)
	assert.Equal(t, ".txt", ext)
}

func TestPath_Extname_NoDot_IsEmpty(t *testing.T) {
	res := callMethod(t, pathProvider(), "extname", &interpreter.StringVal{V: "/a/b/no_ext"})
	assert.Equal(t, "", res.(*interpreter.StringVal).V)
}

// ---- is_within: the sandbox primitive --------------------------------------

func TestPath_IsWithin_ChildInsideParent(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "sub", "file.txt")

	res := callMethod(t, pathProvider(), "is_within",
		&interpreter.StringVal{V: child},
		&interpreter.StringVal{V: dir},
	)
	assert.True(t, res.(*interpreter.BoolVal).V)
}

func TestPath_IsWithin_ChildEqualsParent(t *testing.T) {
	dir := t.TempDir()
	res := callMethod(t, pathProvider(), "is_within",
		&interpreter.StringVal{V: dir},
		&interpreter.StringVal{V: dir},
	)
	assert.True(t, res.(*interpreter.BoolVal).V, "a path is within itself")
}

func TestPath_IsWithin_ChildOutsideParent(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	res := callMethod(t, pathProvider(), "is_within",
		&interpreter.StringVal{V: b},
		&interpreter.StringVal{V: a},
	)
	assert.False(t, res.(*interpreter.BoolVal).V)
}

func TestPath_IsWithin_DotDotEscapeIsRejected(t *testing.T) {
	dir := t.TempDir()
	// `..` in the relative path tries to escape; resolving must catch this.
	bad := filepath.Join(dir, "sub", "..", "..", "etc", "passwd")
	res := callMethod(t, pathProvider(), "is_within",
		&interpreter.StringVal{V: bad},
		&interpreter.StringVal{V: dir},
	)
	assert.False(t, res.(*interpreter.BoolVal).V, "../.. escape must be rejected by is_within")
}

func TestPath_IsWithin_RelativeChild_IsResolvedAgainstParent(t *testing.T) {
	dir := t.TempDir()
	// "sub/file.txt" without leading slash → resolve against cwd; usually
	// not within dir. The contract: is_within takes already-known paths and
	// answers a yes/no after resolving both sides. Document by example.
	rel := "sub/file.txt"
	res := callMethod(t, pathProvider(), "is_within",
		&interpreter.StringVal{V: rel},
		&interpreter.StringVal{V: dir},
	)
	assert.False(t, res.(*interpreter.BoolVal).V,
		"bare relative path is not within an unrelated tempdir")
}
