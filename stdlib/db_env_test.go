package stdlib

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func installAllInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	InstallAll(interp, io.Discard)
	return interp
}

func TestInstallAll_DBURL_SQLiteFile_PersistsToDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	t.Setenv("DB_URL", "sqlite://"+path)

	interp := installAllInterp(t)
	v := evalLast(t, interp, `
DB.exec("CREATE TABLE IF NOT EXISTS notes (id TEXT, body TEXT)", [])
DB.exec("INSERT INTO notes (id, body) VALUES ($1, $2)", ["n1", "from yoru"])
match DB.query_one("SELECT * FROM notes WHERE id = $1", ["n1"]) {
  Err(e) => e,
  nil => nil,
  row => row.body
}
`)
	assert.Equal(t, "from yoru", v.(*interpreter.StringVal).V)

	d, err := NewSQLiteDriver(path)
	require.NoError(t, err)
	defer d.Close()
	row, err := d.QueryRow("SELECT * FROM notes WHERE id = $1", []any{"n1"})
	require.NoError(t, err)
	require.NotNil(t, row)
	assert.Equal(t, "from yoru", row["body"])
}

func TestInstallAll_DBURL_SQLiteMemory_Works(t *testing.T) {
	t.Setenv("DB_URL", "sqlite://:memory:")

	interp := installAllInterp(t)
	v := evalLast(t, interp, `
DB.exec("CREATE TABLE IF NOT EXISTS t (id TEXT)", [])
DB.exec("INSERT INTO t (id) VALUES ($1)", ["x"])
len(DB.query("SELECT * FROM t", []))
`)
	assert.Equal(t, int64(1), v.(*interpreter.IntVal).V)
}

func TestInstallAll_DBURL_UnsupportedScheme_FailsLoudAtFirstUse(t *testing.T) {
	t.Setenv("DB_URL", "mysql://nope:3306/db")

	interp := installAllInterp(t)
	v := evalLast(t, interp, `DB.query("SELECT * FROM t", [])`)
	assert.Equal(t, DBErrOpenFailed, resultErrKind(t, v))

	ev := v.(*interpreter.EnumVal)
	msg := ev.Fields["error"].(*interpreter.ObjectVal).Fields["message"].(*interpreter.StringVal).V
	assert.Contains(t, msg, "unsupported DB_URL scheme")
}

func TestInstallAll_DBURL_SQLiteUnopenablePath_FailsLoudAtFirstUse(t *testing.T) {
	t.Setenv("DB_URL", "sqlite:///nonexistent-yoru-dir/sub/app.db")

	interp := installAllInterp(t)
	v := evalLast(t, interp, `DB.exec("CREATE TABLE IF NOT EXISTS t (id TEXT)", [])`)
	assert.Equal(t, DBErrOpenFailed, resultErrKind(t, v))
}

func TestInstallAll_NoDBURL_DefaultsToMemoryDriver(t *testing.T) {
	interp := installAllInterp(t)
	v := evalLast(t, interp, `
DB.exec("INSERT INTO anything (id) VALUES ($1)", ["x"])
len(DB.query("SELECT * FROM anything", []))
`)
	assert.Equal(t, int64(1), v.(*interpreter.IntVal).V)
}
