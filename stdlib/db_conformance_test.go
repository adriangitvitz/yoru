package stdlib

// Driver conformance suite (Sprint 34, T1).
//
// Every DBDriver implementation must pass RunDBDriverConformance and
// RunDBProviderConformance unmodified. The suite is the contract: it locks
// the error taxonomy (db_error.go), transaction persistence semantics, and
// the Yoru-visible failure shape (Result.Err, never an interpreter panic).
//
// MemoryDriver runs it first so the semantics are pinned before any real
// driver exists. SQLite (T2) and Postgres (T3) register their factories
// against the identical suite.

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// DriverFactory builds a fresh, empty driver per subtest. Drivers needing
// cleanup should register it via t.Cleanup.
type DriverFactory func(t *testing.T) DBDriver

func TestDBConformance_MemoryDriver(t *testing.T) {
	factory := func(t *testing.T) DBDriver { return NewMemoryDriver() }
	RunDBDriverConformance(t, factory)
	RunDBProviderConformance(t, factory)
}

// conformanceSchema is the DDL every driver must accept. Real SQL engines
// need tables to exist before INSERT; MemoryDriver treats CREATE TABLE
// IF NOT EXISTS as a no-op registration.
var conformanceSchema = []string{
	`CREATE TABLE IF NOT EXISTS users (id TEXT, name TEXT, role TEXT)`,
	// BIGINT, not INTEGER: Postgres INTEGER is 32-bit (int4) and the
	// suite pins int64 boundary round-trips. SQLite treats both as the
	// same 64-bit INTEGER affinity.
	`CREATE TABLE IF NOT EXISTS nums (id TEXT, n BIGINT)`,
	// BYTEA, not BLOB: Postgres has no BLOB type, while SQLite's type
	// affinity stores []byte as a blob whatever the column is called.
	`CREATE TABLE IF NOT EXISTS blobs (id TEXT, data BYTEA)`,
	`CREATE TABLE IF NOT EXISTS orders (id TEXT)`,
	`CREATE TABLE IF NOT EXISTS audit (id TEXT)`,
	`CREATE TABLE IF NOT EXISTS events (id TEXT)`,
}

// setupDriver builds a driver and applies the conformance schema.
func setupDriver(t *testing.T, factory DriverFactory) DBDriver {
	t.Helper()
	d := factory(t)
	for _, ddl := range conformanceSchema {
		_, err := d.Exec(ddl, nil)
		require.NoError(t, err, "driver must accept conformance DDL: %s", ddl)
	}
	return d
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// requireDBErrKind asserts err is a *DBError with exactly the given kind.
func requireDBErrKind(t *testing.T, err error, kind string) {
	t.Helper()
	require.Error(t, err)
	var de *DBError
	require.True(t, errors.As(err, &de), "expected *DBError, got %T: %v", err, err)
	assert.Equal(t, kind, de.Kind)
	assert.NotEmpty(t, de.Message, "DBError.Message must carry driver detail")
}

// confInterp builds an interpreter with the DB provider wired to the driver.
func confInterp(t *testing.T, driver DBDriver) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	interp.InstallProvider(NewDBProvider(driver).WithInterp(interp))
	return interp
}

// evalLast evaluates Yoru source and returns the last value.
func evalLast(t *testing.T, interp *interpreter.Interpreter, src string) interpreter.Value {
	t.Helper()
	res, err := interp.EvalSourceInto(src)
	require.NoError(t, err, "source must not crash the interpreter:\n%s", src)
	return res.LastValue
}

// resultErrKind unwraps Result.Err{error: {kind}} and returns the kind.
func resultErrKind(t *testing.T, v interpreter.Value) string {
	t.Helper()
	ev, ok := v.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result enum, got %T (%v)", v, v)
	require.Equal(t, "Err", ev.Variant, "expected Result.Err, got Result.%s", ev.Variant)
	errObj, ok := ev.Fields["error"].(*interpreter.ObjectVal)
	require.True(t, ok, "Result.Err must carry a structured error object")
	kind, ok := errObj.Fields["kind"].(*interpreter.StringVal)
	require.True(t, ok, "error object must have a String kind")
	return kind.V
}

// requireOkValue unwraps Result.Ok and returns the payload.
func requireOkValue(t *testing.T, v interpreter.Value) interpreter.Value {
	t.Helper()
	ev, ok := v.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result enum, got %T (%v)", v, v)
	require.Equal(t, "Ok", ev.Variant, "expected Result.Ok, got Result.%s (%v)", ev.Variant, ev.Fields)
	return ev.Fields["value"]
}

// ---------------------------------------------------------------------------
// Driver-level conformance — Go-side DBDriver semantics
// ---------------------------------------------------------------------------

func RunDBDriverConformance(t *testing.T, factory DriverFactory) {
	t.Run("Driver_Insert_QueryAll_RoundTrips", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, err := d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", "Alice"})
		require.NoError(t, err)
		rows, err := d.Query("SELECT * FROM users", nil)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "Alice", rows[0]["name"])
	})

	t.Run("Driver_Query_Where_FiltersRows", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", "Alice"})
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u2", "Bob"})
		rows, err := d.Query("SELECT * FROM users WHERE id = $1", []any{"u2"})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, "Bob", rows[0]["name"])
	})

	t.Run("Driver_QueryRow_MissingReturnsNilRow", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", "Alice"})
		row, err := d.QueryRow("SELECT * FROM users WHERE id = $1", []any{"missing"})
		require.NoError(t, err)
		assert.Nil(t, row)
	})

	t.Run("Driver_QueryRow_MultipleRows_db_multiple_rows", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", "Alice"})
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", "Bob"})
		_, err := d.QueryRow("SELECT * FROM users WHERE id = $1", []any{"u1"})
		requireDBErrKind(t, err, DBErrMultipleRows)
	})

	t.Run("Driver_Exec_ReturnsAffectedCount", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", "Alice"})
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u2", "Bob"})
		affected, err := d.Exec("DELETE FROM users WHERE id = $1", []any{"u1"})
		require.NoError(t, err)
		assert.Equal(t, int64(1), affected)
	})

	t.Run("Driver_MalformedQuery_db_query_failed", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, err := d.Query("THIS IS NOT SQL", nil)
		requireDBErrKind(t, err, DBErrQueryFailed)
	})

	t.Run("Driver_MalformedExec_db_exec_failed", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, err := d.Exec("THIS IS NOT SQL EITHER", nil)
		requireDBErrKind(t, err, DBErrExecFailed)
	})

	t.Run("Driver_Insert_ParamCountMismatch_db_param_mismatch", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, err := d.Exec("INSERT INTO users (id, name, role) VALUES ($1, $2, $3)", []any{"only-one"})
		requireDBErrKind(t, err, DBErrParamMismatch)
	})

	t.Run("Driver_QueryWhere_MissingArg_db_param_mismatch", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, _ = d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", "Alice"})
		_, err := d.Query("SELECT * FROM users WHERE id = $1", nil)
		requireDBErrKind(t, err, DBErrParamMismatch)
	})

	t.Run("Driver_NullValue_RoundTripsAsNil", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, err := d.Exec("INSERT INTO users (id, name) VALUES ($1, $2)", []any{"u1", nil})
		require.NoError(t, err)
		row, err := d.QueryRow("SELECT * FROM users WHERE id = $1", []any{"u1"})
		require.NoError(t, err)
		require.NotNil(t, row)
		assert.Nil(t, row["name"])
	})

	t.Run("Driver_Int64Boundaries_RoundTrip", func(t *testing.T) {
		d := setupDriver(t, factory)
		_, err := d.Exec("INSERT INTO nums (id, n) VALUES ($1, $2)", []any{"max", int64(math.MaxInt64)})
		require.NoError(t, err)
		_, err = d.Exec("INSERT INTO nums (id, n) VALUES ($1, $2)", []any{"min", int64(math.MinInt64)})
		require.NoError(t, err)
		row, err := d.QueryRow("SELECT * FROM nums WHERE id = $1", []any{"max"})
		require.NoError(t, err)
		assert.Equal(t, int64(math.MaxInt64), row["n"])
		row, err = d.QueryRow("SELECT * FROM nums WHERE id = $1", []any{"min"})
		require.NoError(t, err)
		assert.Equal(t, int64(math.MinInt64), row["n"])
	})

	t.Run("Driver_Bytes_RoundTripAsBlob", func(t *testing.T) {
		d := setupDriver(t, factory)
		blob := []byte{0x00, 0x01, 0xFF, 0xFE}
		_, err := d.Exec("INSERT INTO blobs (id, data) VALUES ($1, $2)", []any{"b1", blob})
		require.NoError(t, err)
		row, err := d.QueryRow("SELECT * FROM blobs WHERE id = $1", []any{"b1"})
		require.NoError(t, err)
		assert.Equal(t, blob, row["data"])
	})

	t.Run("Driver_TxCommit_PersistsWrites", func(t *testing.T) {
		d := setupDriver(t, factory)
		tx, err := d.Begin()
		require.NoError(t, err)
		_, err = tx.Exec("INSERT INTO orders (id) VALUES ($1)", []any{"o1"})
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		rows, err := d.Query("SELECT * FROM orders", nil)
		require.NoError(t, err)
		assert.Len(t, rows, 1, "committed write must be visible on the driver")
	})

	t.Run("Driver_TxRollback_DiscardsWrites", func(t *testing.T) {
		d := setupDriver(t, factory)
		tx, err := d.Begin()
		require.NoError(t, err)
		_, err = tx.Exec("INSERT INTO orders (id) VALUES ($1)", []any{"o1"})
		require.NoError(t, err)
		require.NoError(t, tx.Rollback())
		rows, err := d.Query("SELECT * FROM orders", nil)
		require.NoError(t, err)
		assert.Len(t, rows, 0, "rolled-back write must not be visible")
	})

	t.Run("Driver_Tx_ReadsItsOwnWrites", func(t *testing.T) {
		d := setupDriver(t, factory)
		tx, err := d.Begin()
		require.NoError(t, err)
		_, _ = tx.Exec("INSERT INTO orders (id) VALUES ($1)", []any{"o1"})
		rows, err := tx.Query("SELECT * FROM orders", nil)
		require.NoError(t, err)
		assert.Len(t, rows, 1, "uncommitted write must be visible inside the same tx")
		_ = tx.Rollback()
	})

	t.Run("Driver_TxCommit_DoesNotClobberOutsideWrites", func(t *testing.T) {
		d := setupDriver(t, factory)
		tx, err := d.Begin()
		require.NoError(t, err)
		// A write that happens outside the tx, after Begin but before the
		// tx's own first write, must survive the commit.
		_, err = d.Exec("INSERT INTO audit (id) VALUES ($1)", []any{"a1"})
		require.NoError(t, err)
		_, err = tx.Exec("INSERT INTO orders (id) VALUES ($1)", []any{"o1"})
		require.NoError(t, err)
		require.NoError(t, tx.Commit())

		audit, err := d.Query("SELECT * FROM audit", nil)
		require.NoError(t, err)
		assert.Len(t, audit, 1, "outside write must survive an unrelated commit")
		orders, err := d.Query("SELECT * FROM orders", nil)
		require.NoError(t, err)
		assert.Len(t, orders, 1)
	})

	t.Run("Driver_TxOpsAfterCompletion_db_tx_done", func(t *testing.T) {
		d := setupDriver(t, factory)
		tx, err := d.Begin()
		require.NoError(t, err)
		require.NoError(t, tx.Commit())

		_, err = tx.Exec("INSERT INTO orders (id) VALUES ($1)", []any{"o1"})
		requireDBErrKind(t, err, DBErrTxDone)
		_, err = tx.Query("SELECT * FROM orders", nil)
		requireDBErrKind(t, err, DBErrTxDone)
		requireDBErrKind(t, tx.Commit(), DBErrTxDone)
		requireDBErrKind(t, tx.Rollback(), DBErrTxDone)
	})

	t.Run("Driver_OpsAfterClose_db_closed", func(t *testing.T) {
		d := setupDriver(t, factory)
		require.NoError(t, d.Close())

		_, err := d.Query("SELECT * FROM users", nil)
		requireDBErrKind(t, err, DBErrClosed)
		_, err = d.Exec("INSERT INTO users (id) VALUES ($1)", []any{"u1"})
		requireDBErrKind(t, err, DBErrClosed)
		_, err = d.Begin()
		requireDBErrKind(t, err, DBErrClosed)
	})

	t.Run("Driver_ConcurrentReadersWriters_RaceClean", func(t *testing.T) {
		d := setupDriver(t, factory)
		const workers = 8
		const perWorker = 25
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := 0; i < perWorker; i++ {
					id := fmt.Sprintf("w%d-i%d", w, i)
					if _, err := d.Exec("INSERT INTO events (id) VALUES ($1)", []any{id}); err != nil {
						t.Errorf("concurrent insert failed: %v", err)
						return
					}
					if _, err := d.Query("SELECT * FROM events", nil); err != nil {
						t.Errorf("concurrent query failed: %v", err)
						return
					}
				}
			}(w)
		}
		wg.Wait()
		rows, err := d.Query("SELECT * FROM events", nil)
		require.NoError(t, err)
		assert.Len(t, rows, workers*perWorker)
	})
}

// ---------------------------------------------------------------------------
// Provider-level conformance — Yoru-visible semantics
// ---------------------------------------------------------------------------

func RunDBProviderConformance(t *testing.T, factory DriverFactory) {
	t.Run("Provider_MalformedQuery_ResultErr_NotPanic", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `DB.query("THIS IS NOT SQL", [])`)
		assert.Equal(t, DBErrQueryFailed, resultErrKind(t, v))
	})

	t.Run("Provider_ExecParamMismatch_ResultErr", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `DB.exec("INSERT INTO users (id, name) VALUES ($1, $2)", ["only-one"])`)
		assert.Equal(t, DBErrParamMismatch, resultErrKind(t, v))
	})

	t.Run("Provider_QueryOne_Missing_ReturnsNil", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `DB.query_one("SELECT * FROM users WHERE id = $1", ["nope"])`)
		_, isNil := v.(*interpreter.NilVal)
		assert.True(t, isNil, "missing row must surface as nil, got %T", v)
	})

	t.Run("Provider_Int_RoundTrips", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `
DB.exec("INSERT INTO nums (id, n) VALUES ($1, $2)", ["a", 42])
let row = DB.query_one("SELECT * FROM nums WHERE id = $1", ["a"])
row.n
`)
		iv, ok := v.(*interpreter.IntVal)
		require.True(t, ok, "Int column must come back as IntVal, got %T (%v)", v, v)
		assert.Equal(t, int64(42), iv.V)
	})

	t.Run("Provider_Transaction_TxParam_CommitPersists", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `
DB.transaction(fn(tx) => {
  tx.exec("INSERT INTO orders (id) VALUES ($1)", ["o1"])
  Result.Ok("done")
})
`)
		payload := requireOkValue(t, v)
		assert.Equal(t, "done", payload.(*interpreter.StringVal).V)

		count := evalLast(t, interp, `len(DB.query("SELECT * FROM orders", []))`)
		assert.Equal(t, int64(1), count.(*interpreter.IntVal).V,
			"committed transaction write must be visible afterwards")
	})

	t.Run("Provider_Transaction_BodyErr_RollsBackWrites", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `
DB.transaction(fn(tx) => {
  tx.exec("INSERT INTO orders (id) VALUES ($1)", ["o1"])
  Result.Err("validation failed")
})
`)
		ev, ok := v.(*interpreter.EnumVal)
		require.True(t, ok)
		assert.Equal(t, "Err", ev.Variant, "body Err must propagate verbatim")

		count := evalLast(t, interp, `len(DB.query("SELECT * FROM orders", []))`)
		assert.Equal(t, int64(0), count.(*interpreter.IntVal).V,
			"write before body Err must be rolled back")
	})

	t.Run("Provider_Transaction_BodyPanic_RollsBackWrites", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		interp.Env().Set("explode", &interpreter.BuiltinVal{
			Name: "explode",
			Fn: func(args []interpreter.Value) (interpreter.Value, error) {
				panic("synthetic explosion")
			},
		})
		v := evalLast(t, interp, `
DB.transaction(fn(tx) => {
  tx.exec("INSERT INTO orders (id) VALUES ($1)", ["o1"])
  explode()
  Result.Ok("unreachable")
})
`)
		assert.Equal(t, DBErrTransactionPanic, resultErrKind(t, v))

		count := evalLast(t, interp, `len(DB.query("SELECT * FROM orders", []))`)
		assert.Equal(t, int64(0), count.(*interpreter.IntVal).V,
			"write before panic must be rolled back")
	})

	t.Run("Provider_Transaction_TxExecFailure_SurfacesAsResultErr", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `
DB.transaction(fn(tx) => {
  tx.exec("THIS IS NOT SQL", [])
})
`)
		// The tx.exec Result.Err is the closure's last value, so it
		// propagates out and the transaction rolls back.
		assert.Equal(t, DBErrExecFailed, resultErrKind(t, v))
	})

	t.Run("Provider_Transaction_LeakedTxHandle_db_tx_done", func(t *testing.T) {
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `
let res = DB.transaction(fn(tx) => Result.Ok(tx))
let leaked = res ?? nil
leaked.exec("INSERT INTO orders (id) VALUES ($1)", ["o1"])
`)
		assert.Equal(t, DBErrTxDone, resultErrKind(t, v))
	})

	t.Run("Provider_Transaction_ZeroParamClosure_StillAccepted", func(t *testing.T) {
		// Back-compat: zero-param closures run outside tx routing (their
		// DB.* calls are direct, non-transactional). The Result shape is
		// unchanged.
		interp := confInterp(t, setupDriver(t, factory))
		v := evalLast(t, interp, `DB.transaction(fn() => Result.Ok("pure"))`)
		payload := requireOkValue(t, v)
		assert.Equal(t, "pure", payload.(*interpreter.StringVal).V)
	})
}
