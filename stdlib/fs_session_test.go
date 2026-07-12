package stdlib

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Read-before-edit tracker: FS.with_session(fn) pushes a fresh
// per-block tracker; FS.read records (path, hash, mtime) under it;
// FS.write_tracked refuses to overwrite a path the session has not
// observed or whose on-disk hash no longer matches what was read.

func fsSessionInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	fs := &FSProvider{}
	fs.WithInterp(interp)
	interp.InstallProvider(fs)
	return interp
}

func TestFSSession_WriteTracked_OutsideSession_Errs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	require.NoError(t, os.WriteFile(p, []byte("old"), 0o644))

	interp := fsSessionInterp(t)
	src := `FS.write_tracked("` + p + `", "new")`
	v := evalRaw(t, interp, src)
	assert.Equal(t, "fs_no_session", fsErrKind(t, v))

	got, _ := os.ReadFile(p)
	assert.Equal(t, "old", string(got), "no-session write must not touch disk")
}

func TestFSSession_WriteTracked_WithoutPriorRead_Errs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	require.NoError(t, os.WriteFile(p, []byte("old"), 0o644))

	interp := fsSessionInterp(t)
	src := `FS.with_session(fn() => FS.write_tracked("` + p + `", "new"))`
	v := evalRaw(t, interp, src)
	assert.Equal(t, "fs_not_read", fsErrKind(t, v))

	got, _ := os.ReadFile(p)
	assert.Equal(t, "old", string(got))
}

func TestFSSession_ReadThenWriteTracked_Succeeds(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	require.NoError(t, os.WriteFile(p, []byte("v1"), 0o644))

	interp := fsSessionInterp(t)
	src := `
FS.with_session(fn() => {
  let _ = FS.read("` + p + `")
  FS.write_tracked("` + p + `", "v2")
})
`
	v := evalRaw(t, interp, src)
	n, ok := v.(*interpreter.IntVal)
	require.True(t, ok, "expected IntVal bytes written, got %T (%s)", v, v.Inspect())
	assert.Equal(t, int64(2), n.V)

	got, _ := os.ReadFile(p)
	assert.Equal(t, "v2", string(got))
}

func TestFSSession_StaleRead_Errs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	require.NoError(t, os.WriteFile(p, []byte("v1"), 0o644))

	interp := fsSessionInterp(t)
	fs := &FSProvider{}
	fs.WithInterp(interp)

	interp.PushFSSession()
	defer interp.PopFSSession()

	read := fs.Methods()["read"].(*interpreter.BuiltinVal)
	_, err := read.Fn([]interpreter.Value{&interpreter.StringVal{V: p}})
	require.NoError(t, err)

	// Simulate external modification: rewrite the file with different
	// content + advance mtime so the tracker's record is stale.
	time.Sleep(20 * time.Millisecond)
	require.NoError(t, os.WriteFile(p, []byte("v1_external"), 0o644))

	writeTracked := fs.Methods()["write_tracked"].(*interpreter.BuiltinVal)
	res, err := writeTracked.Fn([]interpreter.Value{
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "v2"},
	})
	require.NoError(t, err)
	assert.Equal(t, "fs_stale_read", fsErrKind(t, res))

	got, _ := os.ReadFile(p)
	assert.Equal(t, "v1_external", string(got), "stale write must not touch disk")
}

func TestFSSession_NestedSessions_AreIndependent(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.txt")
	require.NoError(t, os.WriteFile(a, []byte("a"), 0o644))
	require.NoError(t, os.WriteFile(b, []byte("b"), 0o644))

	interp := fsSessionInterp(t)
	// Outer reads `a` then opens an inner session; inner tries to write to
	// `a` (read in outer, not in inner) — must error.
	src := `
FS.with_session(fn() => {
  let _ = FS.read("` + a + `")
  FS.with_session(fn() => FS.write_tracked("` + a + `", "x"))
})
`
	v := evalRaw(t, interp, src)
	assert.Equal(t, "fs_not_read", fsErrKind(t, v),
		"inner session must not inherit outer session's reads")
}

func TestFSSession_BlockExits_Tracker_GoneAfterwards(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	require.NoError(t, os.WriteFile(p, []byte("v1"), 0o644))

	interp := fsSessionInterp(t)
	src := `
FS.with_session(fn() => {
  let _ = FS.read("` + p + `")
  "done"
})
FS.write_tracked("` + p + `", "v2")
`
	v := evalRaw(t, interp, src)
	assert.Equal(t, "fs_no_session", fsErrKind(t, v),
		"write_tracked after with_session block must see no active session")
}

func TestFSSession_WithSession_PropagatesClosureReturnValue(t *testing.T) {
	interp := fsSessionInterp(t)
	src := `FS.with_session(fn() => 42)`
	v := evalRaw(t, interp, src)
	n, ok := v.(*interpreter.IntVal)
	require.True(t, ok, "expected IntVal 42, got %T (%s)", v, v.Inspect())
	assert.Equal(t, int64(42), n.V)
}
