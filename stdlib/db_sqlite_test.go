package stdlib

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Conformance — SQLite must pass the identical suite MemoryDriver pinned.
// ---------------------------------------------------------------------------

func sqliteFileFactory(t *testing.T) DBDriver {
	t.Helper()
	d, err := NewSQLiteDriver(filepath.Join(t.TempDir(), "conformance.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestDBConformance_SQLiteDriver_File(t *testing.T) {
	RunDBDriverConformance(t, sqliteFileFactory)
	RunDBProviderConformance(t, sqliteFileFactory)
}

func TestDBConformance_SQLiteDriver_Memory(t *testing.T) {
	factory := func(t *testing.T) DBDriver {
		d, err := NewSQLiteDriver(":memory:")
		require.NoError(t, err)
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	RunDBDriverConformance(t, factory)
	RunDBProviderConformance(t, factory)
}

// ---------------------------------------------------------------------------
// SQLite-specific behavior
// ---------------------------------------------------------------------------

func TestSQLite_OpenNonexistentDir_db_open_failed(t *testing.T) {
	_, err := NewSQLiteDriver("/nonexistent-yoru-dir/sub/db.sqlite")
	requireDBErrKind(t, err, DBErrOpenFailed)
}

func TestSQLite_FileDatabase_PersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "persist.db")

	d1, err := NewSQLiteDriver(path)
	require.NoError(t, err)
	_, err = d1.Exec(`CREATE TABLE IF NOT EXISTS notes (id TEXT, body TEXT)`, nil)
	require.NoError(t, err)
	_, err = d1.Exec("INSERT INTO notes (id, body) VALUES ($1, $2)", []any{"n1", "remember me"})
	require.NoError(t, err)
	require.NoError(t, d1.Close())

	d2, err := NewSQLiteDriver(path)
	require.NoError(t, err)
	defer d2.Close()
	row, err := d2.QueryRow("SELECT * FROM notes WHERE id = $1", []any{"n1"})
	require.NoError(t, err)
	require.NotNil(t, row, "committed data must survive close + reopen")
	assert.Equal(t, "remember me", row["body"])
}

func TestSQLite_MemoryDatabases_AreIsolatedPerDriver(t *testing.T) {
	d1, err := NewSQLiteDriver(":memory:")
	require.NoError(t, err)
	defer d1.Close()
	d2, err := NewSQLiteDriver(":memory:")
	require.NoError(t, err)
	defer d2.Close()

	_, err = d1.Exec(`CREATE TABLE IF NOT EXISTS t (id TEXT)`, nil)
	require.NoError(t, err)
	_, err = d1.Exec("INSERT INTO t (id) VALUES ($1)", []any{"x"})
	require.NoError(t, err)

	// d2 must not see d1's table at all.
	_, err = d2.Query("SELECT * FROM t", nil)
	requireDBErrKind(t, err, DBErrQueryFailed)
}

func TestSQLite_WriterContention_db_busy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "busy.db")

	holder, err := NewSQLiteDriver(path)
	require.NoError(t, err)
	defer holder.Close()
	_, err = holder.Exec(`CREATE TABLE IF NOT EXISTS jobs (id TEXT)`, nil)
	require.NoError(t, err)

	// Second handle on the same file with busy_timeout(0): instead of
	// waiting for the lock it must surface db_busy immediately.
	impatient, err := newSQLiteDriverDSN("file:" + path + "?_pragma=busy_timeout(0)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	defer impatient.Close()

	// Holder takes the write lock with an uncommitted write.
	tx, err := holder.Begin()
	require.NoError(t, err)
	_, err = tx.Exec("INSERT INTO jobs (id) VALUES ($1)", []any{"held"})
	require.NoError(t, err)

	_, err = impatient.Exec("INSERT INTO jobs (id) VALUES ($1)", []any{"blocked"})
	requireDBErrKind(t, err, DBErrBusy)

	// After the lock is released the impatient handle works again.
	require.NoError(t, tx.Commit())
	_, err = impatient.Exec("INSERT INTO jobs (id) VALUES ($1)", []any{"now-fine"})
	require.NoError(t, err)
}

func TestSQLite_PlaceholderConversion_OutOfOrderNumbered(t *testing.T) {
	d := sqliteFileFactory(t)
	_, err := d.Exec(`CREATE TABLE IF NOT EXISTS pairs (a TEXT, b TEXT)`, nil)
	require.NoError(t, err)

	// $2 appears before $1 — numbered placeholders must bind by index,
	// not by textual position (the trap a naive $N → ? rewrite falls into).
	_, err = d.Exec("INSERT INTO pairs (a, b) VALUES ($2, $1)", []any{"goes-to-b", "goes-to-a"})
	require.NoError(t, err)
	row, err := d.QueryRow("SELECT * FROM pairs", nil)
	require.NoError(t, err)
	assert.Equal(t, "goes-to-a", row["a"])
	assert.Equal(t, "goes-to-b", row["b"])
}

func TestSQLite_DollarSignInsideStringLiteral_NotAPlaceholder(t *testing.T) {
	d := sqliteFileFactory(t)
	_, err := d.Exec(`CREATE TABLE IF NOT EXISTS prices (id TEXT, label TEXT)`, nil)
	require.NoError(t, err)

	_, err = d.Exec("INSERT INTO prices (id, label) VALUES ($1, 'costs $99')", []any{"p1"})
	require.NoError(t, err)
	row, err := d.QueryRow("SELECT * FROM prices WHERE id = $1", []any{"p1"})
	require.NoError(t, err)
	assert.Equal(t, "costs $99", row["label"])
}
