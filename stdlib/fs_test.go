package stdlib

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// FS effect provider
//
// FS exposes filesystem primitives backed by Go's os/filepath. All failure
// modes (missing file, permission, no-overwrite conflict, etc.) come back
// as Result.Err{kind: "fs_*"}. Successes are unwrapped values (String,
// Int, ObjectVal, ListVal) — same convention the other providers use so
// callers can `??` or pattern-match.
// ---------------------------------------------------------------------------

func fsProvider() *FSProvider {
	return &FSProvider{}
}

func fsErrKind(t *testing.T, v interpreter.Value) string {
	t.Helper()
	ev, ok := v.(*interpreter.EnumVal)
	require.True(t, ok, "expected EnumVal, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Err", ev.Variant)
	errObj, ok := ev.Fields["error"].(*interpreter.ObjectVal)
	require.True(t, ok)
	kind, ok := errObj.Fields["kind"].(*interpreter.StringVal)
	require.True(t, ok)
	return kind.V
}

// ---- read ------------------------------------------------------------------

func TestFS_Read_ExistingFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	require.NoError(t, os.WriteFile(p, []byte("hello world"), 0o644))

	res := callMethod(t, fsProvider(), "read", &interpreter.StringVal{V: p})
	s, ok := res.(*interpreter.StringVal)
	require.True(t, ok, "expected StringVal, got %T (%s)", res, res.Inspect())
	assert.Equal(t, "hello world", s.V)
}

func TestFS_Read_MissingFile_ReturnsErr(t *testing.T) {
	res := callMethod(t, fsProvider(), "read", &interpreter.StringVal{V: "/no/such/file/yoru"})
	assert.Equal(t, "fs_not_found", fsErrKind(t, res))
}

func TestFS_Read_BadArgs(t *testing.T) {
	res := callMethod(t, fsProvider(), "read", &interpreter.IntVal{V: 1})
	assert.Equal(t, "fs_bad_args", fsErrKind(t, res))
}

// ---- read_lines (pagination) ----------------------------------------------

func TestFS_ReadLines_Paginated(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "lines.txt")
	require.NoError(t, os.WriteFile(p, []byte("a\nb\nc\nd\ne\n"), 0o644))

	res := callMethod(t, fsProvider(), "read_lines",
		&interpreter.StringVal{V: p},
		&interpreter.IntVal{V: 1},
		&interpreter.IntVal{V: 3},
	)
	obj, ok := res.(*interpreter.ObjectVal)
	require.True(t, ok, "expected ObjectVal, got %T", res)

	assert.Equal(t, "b\nc\nd", obj.Fields["content"].(*interpreter.StringVal).V)
	assert.Equal(t, int64(5), obj.Fields["total_lines"].(*interpreter.IntVal).V)
	assert.Equal(t, int64(3), obj.Fields["lines_returned"].(*interpreter.IntVal).V)
	assert.Equal(t, int64(1), obj.Fields["offset"].(*interpreter.IntVal).V)
}

func TestFS_ReadLines_OffsetBeyondEnd_EmptyContent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "lines.txt")
	require.NoError(t, os.WriteFile(p, []byte("a\nb\n"), 0o644))

	res := callMethod(t, fsProvider(), "read_lines",
		&interpreter.StringVal{V: p},
		&interpreter.IntVal{V: 99},
		&interpreter.IntVal{V: 10},
	)
	obj, ok := res.(*interpreter.ObjectVal)
	require.True(t, ok)
	assert.Equal(t, "", obj.Fields["content"].(*interpreter.StringVal).V)
	assert.Equal(t, int64(0), obj.Fields["lines_returned"].(*interpreter.IntVal).V)
}

func TestFS_ReadLines_ZeroLimit_ReadsToEnd(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "lines.txt")
	require.NoError(t, os.WriteFile(p, []byte("a\nb\nc\n"), 0o644))

	res := callMethod(t, fsProvider(), "read_lines",
		&interpreter.StringVal{V: p},
		&interpreter.IntVal{V: 0},
		&interpreter.IntVal{V: 0},
	)
	obj := res.(*interpreter.ObjectVal)
	assert.Equal(t, "a\nb\nc", obj.Fields["content"].(*interpreter.StringVal).V)
	assert.Equal(t, int64(3), obj.Fields["lines_returned"].(*interpreter.IntVal).V)
}

// ---- write -----------------------------------------------------------------

func TestFS_Write_CreatesFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.txt")

	res := callMethod(t, fsProvider(), "write",
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "payload"},
	)
	n, ok := res.(*interpreter.IntVal)
	require.True(t, ok, "expected IntVal bytes written, got %T", res)
	assert.Equal(t, int64(7), n.V)

	got, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, "payload", string(got))
}

func TestFS_Write_OverwritesExisting(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.txt")
	require.NoError(t, os.WriteFile(p, []byte("old"), 0o644))

	callMethod(t, fsProvider(), "write",
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "new"},
	)
	got, _ := os.ReadFile(p)
	assert.Equal(t, "new", string(got))
}

func TestFS_Write_CreatesParentDirs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "nested", "deep", "out.txt")

	callMethod(t, fsProvider(), "write",
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "ok"},
	)
	got, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, "ok", string(got))
}

func TestFS_Write_LeavesNoTempFileOnSuccess(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.txt")

	callMethod(t, fsProvider(), "write",
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "x"},
	)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		assert.False(t, strings.HasPrefix(e.Name(), ".out.txt."),
			"atomic-write temp file leaked: %s", e.Name())
	}
}

// ---- write_with (options) --------------------------------------------------

func TestFS_WriteWith_NoOverwrite_Conflicts(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.txt")
	require.NoError(t, os.WriteFile(p, []byte("existing"), 0o644))

	opts := &interpreter.ObjectVal{TypeName: "Object", Fields: map[string]interpreter.Value{
		"no_overwrite": &interpreter.BoolVal{V: true},
	}}
	res := callMethod(t, fsProvider(), "write_with",
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "new"},
		opts,
	)
	assert.Equal(t, "fs_exists", fsErrKind(t, res))

	got, _ := os.ReadFile(p)
	assert.Equal(t, "existing", string(got), "no_overwrite must not touch file")
}

func TestFS_WriteWith_Backup_CopiesOldFirst(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.txt")
	require.NoError(t, os.WriteFile(p, []byte("v1"), 0o644))

	opts := &interpreter.ObjectVal{TypeName: "Object", Fields: map[string]interpreter.Value{
		"backup": &interpreter.BoolVal{V: true},
	}}
	res := callMethod(t, fsProvider(), "write_with",
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "v2"},
		opts,
	)
	obj, ok := res.(*interpreter.ObjectVal)
	require.True(t, ok)

	bkPath := obj.Fields["backup_path"].(*interpreter.StringVal).V
	require.NotEmpty(t, bkPath)

	got, _ := os.ReadFile(p)
	assert.Equal(t, "v2", string(got))
	bk, _ := os.ReadFile(bkPath)
	assert.Equal(t, "v1", string(bk), "backup must preserve old content")
}

func TestFS_WriteWith_Backup_NewFile_NoBackupPath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "fresh.txt")

	opts := &interpreter.ObjectVal{TypeName: "Object", Fields: map[string]interpreter.Value{
		"backup": &interpreter.BoolVal{V: true},
	}}
	res := callMethod(t, fsProvider(), "write_with",
		&interpreter.StringVal{V: p},
		&interpreter.StringVal{V: "x"},
		opts,
	)
	obj := res.(*interpreter.ObjectVal)
	assert.Equal(t, "", obj.Fields["backup_path"].(*interpreter.StringVal).V,
		"backup of non-existent file should have empty backup_path")
	assert.Equal(t, true, obj.Fields["created"].(*interpreter.BoolVal).V)
}

// ---- exists / stat --------------------------------------------------------

func TestFS_Exists_TrueForPresent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.txt")
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))

	res := callMethod(t, fsProvider(), "exists", &interpreter.StringVal{V: p})
	b, ok := res.(*interpreter.BoolVal)
	require.True(t, ok)
	assert.True(t, b.V)
}

func TestFS_Exists_FalseForMissing(t *testing.T) {
	res := callMethod(t, fsProvider(), "exists", &interpreter.StringVal{V: "/no/such/path/yoru"})
	assert.False(t, res.(*interpreter.BoolVal).V)
}

func TestFS_Stat_FileReturnsMetadata(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.txt")
	require.NoError(t, os.WriteFile(p, []byte("12345"), 0o644))

	res := callMethod(t, fsProvider(), "stat", &interpreter.StringVal{V: p})
	obj, ok := res.(*interpreter.ObjectVal)
	require.True(t, ok)
	assert.Equal(t, int64(5), obj.Fields["size"].(*interpreter.IntVal).V)
	assert.True(t, obj.Fields["is_file"].(*interpreter.BoolVal).V)
	assert.False(t, obj.Fields["is_dir"].(*interpreter.BoolVal).V)
	assert.Equal(t, "f.txt", obj.Fields["name"].(*interpreter.StringVal).V)
}

func TestFS_Stat_DirReports_IsDir(t *testing.T) {
	dir := t.TempDir()
	res := callMethod(t, fsProvider(), "stat", &interpreter.StringVal{V: dir})
	obj := res.(*interpreter.ObjectVal)
	assert.True(t, obj.Fields["is_dir"].(*interpreter.BoolVal).V)
	assert.False(t, obj.Fields["is_file"].(*interpreter.BoolVal).V)
}

func TestFS_Stat_Missing(t *testing.T) {
	res := callMethod(t, fsProvider(), "stat", &interpreter.StringVal{V: "/no/such/path/yoru"})
	assert.Equal(t, "fs_not_found", fsErrKind(t, res))
}

// ---- list ------------------------------------------------------------------

func TestFS_List_SingleLevel(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o755))

	res := callMethod(t, fsProvider(), "list", &interpreter.StringVal{V: dir})
	list, ok := res.(*interpreter.ListVal)
	require.True(t, ok)
	assert.Len(t, list.Elements, 3)

	names := map[string]bool{}
	for _, e := range list.Elements {
		obj := e.(*interpreter.ObjectVal)
		names[obj.Fields["name"].(*interpreter.StringVal).V] = obj.Fields["is_dir"].(*interpreter.BoolVal).V
	}
	assert.False(t, names["a.txt"])
	assert.False(t, names["b.txt"])
	assert.True(t, names["sub"])
}

func TestFS_List_Recursive_DepthLimited(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "a", "b", "c"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a", "top.txt"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a", "b", "deep.txt"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a", "b", "c", "deepest.txt"), []byte("x"), 0o644))

	res := callMethod(t, fsProvider(), "list_recursive",
		&interpreter.StringVal{V: dir},
		&interpreter.IntVal{V: 2},
	)
	list := res.(*interpreter.ListVal)

	seen := map[string]bool{}
	for _, e := range list.Elements {
		obj := e.(*interpreter.ObjectVal)
		seen[obj.Fields["path"].(*interpreter.StringVal).V] = true
	}
	assert.True(t, seen[filepath.Join("a", "top.txt")], "depth 2 sees a/top.txt")
	assert.True(t, seen[filepath.Join("a", "b", "deep.txt")], "depth 2 sees a/b/deep.txt")
	assert.False(t, seen[filepath.Join("a", "b", "c", "deepest.txt")], "depth 2 must not descend to c/")
}

func TestFS_List_Missing(t *testing.T) {
	res := callMethod(t, fsProvider(), "list", &interpreter.StringVal{V: "/no/such/dir/yoru"})
	assert.Equal(t, "fs_not_found", fsErrKind(t, res))
}

// ---- delete + mkdir --------------------------------------------------------

func TestFS_Delete_File(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gone.txt")
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))

	res := callMethod(t, fsProvider(), "delete", &interpreter.StringVal{V: p})
	_, ok := res.(*interpreter.NilVal)
	require.True(t, ok)
	_, err := os.Stat(p)
	assert.True(t, os.IsNotExist(err))
}

func TestFS_Delete_Missing(t *testing.T) {
	res := callMethod(t, fsProvider(), "delete", &interpreter.StringVal{V: "/no/such/file/yoru"})
	assert.Equal(t, "fs_not_found", fsErrKind(t, res))
}

func TestFS_Mkdir_Recursive(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "nested", "deep")
	res := callMethod(t, fsProvider(), "mkdir", &interpreter.StringVal{V: p})
	_, ok := res.(*interpreter.NilVal)
	require.True(t, ok)
	info, err := os.Stat(p)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
}

// ---- Yoru source-level smoke ----------------------------------------------

func TestFS_FromYoruSource_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	interp := interpreter.NewInterpreter()
	interp.InstallProvider(fsProvider())

	src := `
let path = "` + filepath.Join(dir, "round.txt") + `"
FS.write(path, "hello yoru")
FS.read(path)
`
	v := evalRaw(t, interp, src)
	s, ok := v.(*interpreter.StringVal)
	require.True(t, ok, "expected StringVal, got %T", v)
	assert.Equal(t, "hello yoru", s.V)
}
