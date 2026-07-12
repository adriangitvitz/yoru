package stdlib

import (
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Group 1: Basic Operations (8 tests)
// ---------------------------------------------------------------------------

func TestDB_Memory_InsertAndQueryAll(t *testing.T) {
	d := NewMemoryDriver()
	_, err := d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	require.NoError(t, err)

	rows, err := d.Query("SELECT * FROM users", nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "u1", rows[0]["id"])
	assert.Equal(t, "Alice", rows[0]["name"])
}

func TestDB_Memory_QueryWithWhere(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u3", "Charlie"})

	rows, err := d.Query("SELECT * FROM users WHERE id = ?", []any{"u2"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "Bob", rows[0]["name"])
}

func TestDB_Memory_QueryOne_Found(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})

	row, err := d.QueryRow("SELECT * FROM users WHERE id = ?", []any{"u1"})
	require.NoError(t, err)
	assert.Equal(t, "Alice", row["name"])
}

func TestDB_Memory_QueryOne_NotFound(t *testing.T) {
	d := NewMemoryDriver()
	row, err := d.QueryRow("SELECT * FROM users WHERE id = ?", []any{"missing"})
	require.NoError(t, err)
	assert.Nil(t, row)
}

func TestDB_Memory_QueryOne_MultipleRowsError(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Bob"})

	_, err := d.QueryRow("SELECT * FROM users WHERE id = ?", []any{"u1"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple rows")
}

func TestDB_Memory_ExecReturnsRowsAffected(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})

	affected, err := d.Exec("DELETE FROM users WHERE id = ?", []any{"u1"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), affected)

	rows, _ := d.Query("SELECT * FROM users", nil)
	assert.Len(t, rows, 1)
}

func TestDB_Memory_UpdateRow(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})

	affected, err := d.Exec("UPDATE users SET name = ? WHERE id = ?", []any{"Alicia", "u1"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), affected)

	row, _ := d.QueryRow("SELECT * FROM users WHERE id = ?", []any{"u1"})
	assert.Equal(t, "Alicia", row["name"])
}

func TestDB_Memory_DeleteAll(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})

	affected, err := d.Exec("DELETE FROM users", nil)
	require.NoError(t, err)
	assert.Equal(t, int64(2), affected)

	rows, _ := d.Query("SELECT * FROM users", nil)
	assert.Len(t, rows, 0)
}

// ---------------------------------------------------------------------------
// Group 2: Transactions (4 tests)
// ---------------------------------------------------------------------------

func TestDB_Memory_Transaction_Commit(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})

	tx, err := d.Begin()
	require.NoError(t, err)

	_, _ = tx.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})
	err = tx.Commit()
	require.NoError(t, err)

	rows, _ := d.Query("SELECT * FROM users", nil)
	assert.Len(t, rows, 2)
}

func TestDB_Memory_Transaction_Rollback(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})

	tx, err := d.Begin()
	require.NoError(t, err)

	_, _ = tx.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})
	err = tx.Rollback()
	require.NoError(t, err)

	rows, _ := d.Query("SELECT * FROM users", nil)
	assert.Len(t, rows, 1)
}

func TestDB_Memory_Transaction_PanicRollback(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})

	tx, err := d.Begin()
	require.NoError(t, err)

	_, _ = tx.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})

	// Simulate panic by rolling back (the DBProvider.transaction method would recover and rollback)
	_ = tx.Rollback()

	rows, _ := d.Query("SELECT * FROM users", nil)
	assert.Len(t, rows, 1, "rollback should discard transaction changes")
}

func TestDB_Memory_Transaction_Isolation(t *testing.T) {
	d := NewMemoryDriver()

	// First txn: insert and commit
	tx1, _ := d.Begin()
	_, _ = tx1.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	_ = tx1.Commit()

	// Second txn: should see u1
	tx2, _ := d.Begin()
	rows, err := tx2.Query("SELECT * FROM users", nil)
	require.NoError(t, err)
	assert.Len(t, rows, 1)
	_, _ = tx2.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})
	_ = tx2.Commit()

	// Main driver should see both
	rows, _ = d.Query("SELECT * FROM users", nil)
	assert.Len(t, rows, 2)
}

// ---------------------------------------------------------------------------
// Group 3: Placeholder Styles (3 tests)
// ---------------------------------------------------------------------------

func TestDB_Memory_QuestionMarkPlaceholder(t *testing.T) {
	d := NewMemoryDriver()
	_, err := d.Exec("INSERT INTO items (id, val) VALUES (?, ?)", []any{"i1", "x"})
	require.NoError(t, err)

	rows, err := d.Query("SELECT * FROM items WHERE id = ?", []any{"i1"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "x", rows[0]["val"])
}

func TestDB_Memory_DollarPlaceholder(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO items (id, val) VALUES ($1, $2)", []any{"i1", "x"})

	rows, err := d.Query("SELECT * FROM items WHERE id = $1", []any{"i1"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "x", rows[0]["val"])
}

func TestDB_Memory_MultipleDollarPlaceholders(t *testing.T) {
	d := NewMemoryDriver()
	_, err := d.Exec("INSERT INTO items (id, val, extra) VALUES ($1, $2, $3)", []any{"i1", "x", "e"})
	require.NoError(t, err)

	rows, err := d.Query("SELECT * FROM items", nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "i1", rows[0]["id"])
	assert.Equal(t, "x", rows[0]["val"])
	assert.Equal(t, "e", rows[0]["extra"])
}

// ---------------------------------------------------------------------------
// Group 4: Yoru Integration (3 tests)
// ---------------------------------------------------------------------------

func TestDB_Provider_QueryReturnsListVal(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})

	p := NewDBProvider(d)
	result := callMethod(t, p, "query",
		&interpreter.StringVal{V: "SELECT * FROM users"},
		&interpreter.ListVal{Elements: nil},
	)
	list, ok := result.(*interpreter.ListVal)
	require.True(t, ok, "expected ListVal, got %T", result)
	assert.Len(t, list.Elements, 2)

	obj := list.Elements[0].(*interpreter.ObjectVal)
	assert.Equal(t, "u1", obj.Fields["id"].(*interpreter.StringVal).V)
}

func TestDB_Provider_QueryOneReturnsObjectVal(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})

	p := NewDBProvider(d)
	result := callMethod(t, p, "query_one",
		&interpreter.StringVal{V: "SELECT * FROM users WHERE id = ?"},
		&interpreter.ListVal{Elements: []interpreter.Value{&interpreter.StringVal{V: "u1"}}},
	)
	obj, ok := result.(*interpreter.ObjectVal)
	require.True(t, ok, "expected ObjectVal, got %T", result)
	assert.Equal(t, "Alice", obj.Fields["name"].(*interpreter.StringVal).V)
}

func TestDB_Provider_ExecReturnsIntVal(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u1", "Alice"})
	_, _ = d.Exec("INSERT INTO users (id, name) VALUES (?, ?)", []any{"u2", "Bob"})

	p := NewDBProvider(d)
	result := callMethod(t, p, "exec",
		&interpreter.StringVal{V: "DELETE FROM users"},
		&interpreter.ListVal{Elements: nil},
	)
	iv, ok := result.(*interpreter.IntVal)
	require.True(t, ok, "expected IntVal, got %T", result)
	assert.Equal(t, int64(2), iv.V)
}

// ---------------------------------------------------------------------------
// Group 5: Edge Cases (2 tests)
// ---------------------------------------------------------------------------

func TestDB_Provider_UnsupportedQueryError(t *testing.T) {
	// Driver failures surface as Result.Err (Sprint 34 conformance
	// taxonomy), never as a Go error that would panic the interpreter.
	d := NewMemoryDriver()
	p := NewDBProvider(d)
	methods := p.Methods()
	fn := methods["query"].(*interpreter.BuiltinVal)
	result, err := fn.Fn([]interpreter.Value{
		&interpreter.StringVal{V: "SELECT * FROM users JOIN orders ON users.id = orders.user_id"},
		&interpreter.ListVal{Elements: nil},
	})
	require.NoError(t, err)
	ev, ok := result.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", result)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*interpreter.ObjectVal)
	assert.Equal(t, DBErrQueryFailed, errObj.Fields["kind"].(*interpreter.StringVal).V)
	assert.Contains(t, errObj.Fields["message"].(*interpreter.StringVal).V, "unsupported")
}

func TestDB_EffectName(t *testing.T) {
	p := NewDBProvider(NewMemoryDriver())
	assert.Equal(t, "DB", p.EffectName())
}
