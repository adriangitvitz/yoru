package stdlib

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// FS.read is text-only — anything with a null byte or invalid UTF-8
// is rejected with `fs_binary` so an agent can't silently corrupt a
// PNG into UTF-8-ish nonsense. FS.read_bytes / FS.write_bytes own
// the binary path. FS.is_binary is the cheap pre-flight check.

func TestFS_Read_BinaryFile_ReturnsErr(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bin")
	require.NoError(t, os.WriteFile(p, []byte{0x00, 0x01, 0x02, 0xff}, 0o644))

	res := callMethod(t, fsProvider(), "read", &interpreter.StringVal{V: p})
	assert.Equal(t, "fs_binary", fsErrKind(t, res),
		"FS.read must reject binary content rather than silently produce mangled UTF-8")
}

func TestFS_Read_InvalidUTF8_ReturnsErr(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "garbled")
	// 0xC3 is a UTF-8 continuation lead byte; on its own it's invalid.
	require.NoError(t, os.WriteFile(p, []byte{0xC3}, 0o644))

	res := callMethod(t, fsProvider(), "read", &interpreter.StringVal{V: p})
	assert.Equal(t, "fs_binary", fsErrKind(t, res))
}

func TestFS_Read_ValidUTF8_StillWorks(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "u.txt")
	require.NoError(t, os.WriteFile(p, []byte("hello ☃ world"), 0o644))

	res := callMethod(t, fsProvider(), "read", &interpreter.StringVal{V: p})
	s, ok := res.(*interpreter.StringVal)
	require.True(t, ok, "expected StringVal, got %T (%s)", res, res.Inspect())
	assert.Equal(t, "hello ☃ world", s.V)
}

// ---- read_bytes -----------------------------------------------------------

func TestFS_ReadBytes_Binary(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bin")
	data := []byte{0x89, 0x50, 0x4E, 0x47, 0x00, 0xFF} // PNG-ish prefix
	require.NoError(t, os.WriteFile(p, data, 0o644))

	res := callMethod(t, fsProvider(), "read_bytes", &interpreter.StringVal{V: p})
	bv, ok := res.(*interpreter.BytesVal)
	require.True(t, ok, "expected BytesVal, got %T (%s)", res, res.Inspect())
	assert.Equal(t, data, bv.V)
}

func TestFS_ReadBytes_TextFile_AlsoWorks(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "t.txt")
	require.NoError(t, os.WriteFile(p, []byte("plain text"), 0o644))

	res := callMethod(t, fsProvider(), "read_bytes", &interpreter.StringVal{V: p})
	bv, ok := res.(*interpreter.BytesVal)
	require.True(t, ok)
	assert.Equal(t, []byte("plain text"), bv.V)
}

func TestFS_ReadBytes_Missing(t *testing.T) {
	res := callMethod(t, fsProvider(), "read_bytes", &interpreter.StringVal{V: "/no/such/file/yoru"})
	assert.Equal(t, "fs_not_found", fsErrKind(t, res))
}

// ---- write_bytes ----------------------------------------------------------

func TestFS_WriteBytes_RoundTripThroughReadBytes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.bin")
	data := []byte{0x00, 0x01, 0x02, 0xff, 0xfe}

	res := callMethod(t, fsProvider(), "write_bytes",
		&interpreter.StringVal{V: p},
		&interpreter.BytesVal{V: data},
	)
	n, ok := res.(*interpreter.IntVal)
	require.True(t, ok, "expected IntVal bytes written, got %T", res)
	assert.Equal(t, int64(len(data)), n.V)

	got, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, data, got)
}

func TestFS_WriteBytes_BadArgs(t *testing.T) {
	res := callMethod(t, fsProvider(), "write_bytes",
		&interpreter.StringVal{V: "/tmp/x"},
		&interpreter.StringVal{V: "not bytes"},
	)
	assert.Equal(t, "fs_bad_args", fsErrKind(t, res))
}

// ---- is_binary -------------------------------------------------------------

func TestFS_IsBinary_TextFile_False(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "t.txt")
	require.NoError(t, os.WriteFile(p, []byte("hello world\n"), 0o644))

	res := callMethod(t, fsProvider(), "is_binary", &interpreter.StringVal{V: p})
	assert.False(t, res.(*interpreter.BoolVal).V)
}

func TestFS_IsBinary_FileWithNullByte_True(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "null")
	require.NoError(t, os.WriteFile(p, []byte("partly text\x00with null"), 0o644))

	res := callMethod(t, fsProvider(), "is_binary", &interpreter.StringVal{V: p})
	assert.True(t, res.(*interpreter.BoolVal).V)
}

func TestFS_IsBinary_UTF8WithSnowman_False(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "u.txt")
	require.NoError(t, os.WriteFile(p, []byte("hello ☃ world"), 0o644))

	res := callMethod(t, fsProvider(), "is_binary", &interpreter.StringVal{V: p})
	assert.False(t, res.(*interpreter.BoolVal).V)
}

func TestFS_IsBinary_InvalidUTF8_True(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "garbled")
	require.NoError(t, os.WriteFile(p, []byte{0xC3, 0x28}, 0o644)) // invalid 2-byte seq

	res := callMethod(t, fsProvider(), "is_binary", &interpreter.StringVal{V: p})
	assert.True(t, res.(*interpreter.BoolVal).V)
}

func TestFS_IsBinary_Missing(t *testing.T) {
	res := callMethod(t, fsProvider(), "is_binary", &interpreter.StringVal{V: "/no/such/file/yoru"})
	assert.Equal(t, "fs_not_found", fsErrKind(t, res))
}
