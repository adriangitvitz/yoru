package stdlib

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// DB_URL selects the real driver at InstallAll time. Policy under test:
// a bad DB_URL must NOT silently fall back to the in-memory mock — every
// DB call fails loudly with db_open_failed instead, so a misconfigured
// service can't run against a database that evaporates on restart.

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
let row = DB.query_one("SELECT * FROM notes WHERE id = $1", ["n1"])
row.body
`)
	assert.Equal(t, "from yoru", v.(*interpreter.StringVal).V)

	// Proof it hit the real file, not the in-memory mock: a second driver
	// on the same path sees the row.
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
	// Every DB op fails with the original open error — exec too, not
	// just query, so the failure can't hide behind a write-only path.
	v := evalLast(t, interp, `DB.exec("CREATE TABLE IF NOT EXISTS t (id TEXT)", [])`)
	assert.Equal(t, DBErrOpenFailed, resultErrKind(t, v))
}

func TestInstallAll_NoDBURL_DefaultsToMemoryDriver(t *testing.T) {
	// Regression: without DB_URL the test-friendly in-memory driver stays
	// the default (schemaless inserts keep working for existing programs).
	interp := installAllInterp(t)
	v := evalLast(t, interp, `
DB.exec("INSERT INTO anything (id) VALUES ($1)", ["x"])
len(DB.query("SELECT * FROM anything", []))
`)
	assert.Equal(t, int64(1), v.(*interpreter.IntVal).V)
}
