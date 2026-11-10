package stdlib

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"sync"

	"github.com/adriangitvitz/yoru/interpreter"
)

// ---------------------------------------------------------------------------
// DBDriver interface
// ---------------------------------------------------------------------------

// DBDriver abstracts database operations (mirrors database/sql semantics).
// Implementations must return *DBError (db_error.go) for every failure so
// the conformance suite's taxonomy holds across drivers.
type DBDriver interface {
	Query(query string, args []any) ([]map[string]any, error)
	QueryRow(query string, args []any) (map[string]any, error)
	Exec(query string, args []any) (int64, error)
	Begin() (Transaction, error)
	Close() error
}

// Transaction abstracts a database transaction. Any use after Commit or
// Rollback must fail with db_tx_done.
type Transaction interface {
	Query(query string, args []any) ([]map[string]any, error)
	Exec(query string, args []any) (int64, error)
	Commit() error
	Rollback() error
}

// ---------------------------------------------------------------------------
// MemoryDriver — regex-based SQL pattern matching
// ---------------------------------------------------------------------------

// MemoryDriver is an in-memory DBDriver for testing.
// Storage: map[table][]row where row is map[col]value.
type MemoryDriver struct {
	mu     sync.RWMutex
	tables map[string][]map[string]any
	closed bool
}

// NewMemoryDriver creates an empty MemoryDriver.
func NewMemoryDriver() *MemoryDriver {
	return &MemoryDriver{
		tables: make(map[string][]map[string]any),
	}
}

// Regex patterns for SQL parsing
var (
	reInsert = regexp.MustCompile(`(?i)^\s*INSERT\s+INTO\s+(\w+)\s*\(([^)]+)\)\s*VALUES\s*\(([^)]+)\)\s*$`)
	reSelect = regexp.MustCompile(`(?i)^\s*SELECT\s+(.+?)\s+FROM\s+(\w+)(?:\s+WHERE\s+(\w+)\s*=\s*(?:\?|\$\d+))?\s*$`)
	reUpdate = regexp.MustCompile(`(?i)^\s*UPDATE\s+(\w+)\s+SET\s+(\w+)\s*=\s*(?:\?|\$\d+)\s+WHERE\s+(\w+)\s*=\s*(?:\?|\$\d+)\s*$`)
	reDelete = regexp.MustCompile(`(?i)^\s*DELETE\s+FROM\s+(\w+)(?:\s+WHERE\s+(\w+)\s*=\s*(?:\?|\$\d+))?\s*$`)
	reCreate = regexp.MustCompile(`(?i)^\s*CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+(\w+)\s*\(`)
)

// normalizePlaceholders replaces $1, $2, ... with ? for uniform handling.
func normalizePlaceholders(query string) string {
	re := regexp.MustCompile(`\$\d+`)
	return re.ReplaceAllString(query, "?")
}

func (d *MemoryDriver) Query(query string, args []any) ([]map[string]any, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return nil, dbErr(DBErrClosed, "MemoryDriver: driver is closed")
	}
	return queryTables(d.tables, query, args)
}

// queryTables runs a SELECT against a table map. Shared by the driver
// (live tables) and transactions (workspace).
func queryTables(tables map[string][]map[string]any, query string, args []any) ([]map[string]any, error) {
	q := normalizePlaceholders(query)
	m := reSelect.FindStringSubmatch(q)
	if m == nil {
		return nil, dbErr(DBErrQueryFailed, "MemoryDriver: unsupported query: "+query)
	}

	table := m[2]
	whereCol := m[3]

	rows := tables[table]
	if rows == nil {
		return []map[string]any{}, nil
	}

	if whereCol == "" {
		// Return copies
		result := make([]map[string]any, len(rows))
		for i, row := range rows {
			result[i] = copyRow(row)
		}
		return result, nil
	}

	if len(args) < 1 {
		return nil, dbErr(DBErrParamMismatch, "MemoryDriver: WHERE clause requires argument")
	}
	whereVal := args[0]
	var result []map[string]any
	for _, row := range rows {
		if fmt.Sprintf("%v", row[whereCol]) == fmt.Sprintf("%v", whereVal) {
			result = append(result, copyRow(row))
		}
	}
	if result == nil {
		result = []map[string]any{}
	}
	return result, nil
}

func (d *MemoryDriver) QueryRow(query string, args []any) (map[string]any, error) {
	rows, err := d.Query(query, args)
	if err != nil {
		return nil, err
	}
	return rowFromRows(rows)
}

// rowFromRows applies QueryRow's 0-or-1 contract to a result set.
func rowFromRows(rows []map[string]any) (map[string]any, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	if len(rows) > 1 {
		return nil, dbErr(DBErrMultipleRows, "query returned multiple rows, expected 0 or 1")
	}
	return rows[0], nil
}

func (d *MemoryDriver) Exec(query string, args []any) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, dbErr(DBErrClosed, "MemoryDriver: driver is closed")
	}
	return execTables(d.tables, query, args)
}

// execTables runs INSERT/UPDATE/DELETE against a table map. Shared by the
// driver (live tables) and transactions (workspace + commit replay).
func execTables(tables map[string][]map[string]any, query string, args []any) (int64, error) {
	q := normalizePlaceholders(query)

	// CREATE TABLE IF NOT EXISTS — schemaless storage, so this is just a
	// registration no-op. Lets the driver accept the conformance DDL that
	// real SQL engines require.
	if m := reCreate.FindStringSubmatch(q); m != nil {
		if tables[m[1]] == nil {
			tables[m[1]] = []map[string]any{}
		}
		return 0, nil
	}

	// INSERT
	if m := reInsert.FindStringSubmatch(q); m != nil {
		table := m[1]
		cols := splitTrim(m[2])
		if len(cols) != len(args) {
			return 0, dbErr(DBErrParamMismatch,
				fmt.Sprintf("MemoryDriver: column count (%d) != arg count (%d)", len(cols), len(args)))
		}
		row := make(map[string]any)
		for i, col := range cols {
			row[col] = args[i]
		}
		tables[table] = append(tables[table], row)
		return 1, nil
	}

	// UPDATE
	if m := reUpdate.FindStringSubmatch(q); m != nil {
		table := m[1]
		setCol := m[2]
		whereCol := m[3]
		if len(args) < 2 {
			return 0, dbErr(DBErrParamMismatch, "MemoryDriver: UPDATE requires 2 arguments")
		}
		setVal := args[0]
		whereVal := args[1]
		var affected int64
		for _, row := range tables[table] {
			if fmt.Sprintf("%v", row[whereCol]) == fmt.Sprintf("%v", whereVal) {
				row[setCol] = setVal
				affected++
			}
		}
		return affected, nil
	}

	// DELETE
	if m := reDelete.FindStringSubmatch(q); m != nil {
		table := m[1]
		whereCol := m[2]
		rows := tables[table]
		if rows == nil {
			return 0, nil
		}
		if whereCol == "" {
			count := int64(len(rows))
			tables[table] = nil
			return count, nil
		}
		if len(args) < 1 {
			return 0, dbErr(DBErrParamMismatch, "MemoryDriver: DELETE WHERE requires argument")
		}
		whereVal := args[0]
		var kept []map[string]any
		var affected int64
		for _, row := range rows {
			if fmt.Sprintf("%v", row[whereCol]) == fmt.Sprintf("%v", whereVal) {
				affected++
			} else {
				kept = append(kept, row)
			}
		}
		tables[table] = kept
		return affected, nil
	}

	return 0, dbErr(DBErrExecFailed, "MemoryDriver: unsupported query: "+query)
}

func (d *MemoryDriver) Begin() (Transaction, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return nil, dbErr(DBErrClosed, "MemoryDriver: driver is closed")
	}
	return &memoryTx{
		driver:    d,
		workspace: deepCopyTables(d.tables),
	}, nil
}

func (d *MemoryDriver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	return nil
}

// ---------------------------------------------------------------------------
// MemoryDriver transaction
//
// Writes apply to a private workspace (snapshot of the tables at Begin) so
// the transaction reads its own uncommitted writes, AND are recorded in an
// op log. Commit replays the log against the live tables, so writes that
// happened outside the transaction while it was open are preserved —
// matching real-database semantics, where commit applies the transaction's
// changes rather than restoring a snapshot of the whole database.
// ---------------------------------------------------------------------------

type txOp struct {
	query string
	args  []any
}

type memoryTx struct {
	mu        sync.Mutex
	driver    *MemoryDriver
	workspace map[string][]map[string]any
	log       []txOp
	done      bool
}

func (tx *memoryTx) Query(query string, args []any) ([]map[string]any, error) {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.done {
		return nil, dbErr(DBErrTxDone, "MemoryDriver: transaction already completed")
	}
	return queryTables(tx.workspace, query, args)
}

func (tx *memoryTx) Exec(query string, args []any) (int64, error) {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.done {
		return 0, dbErr(DBErrTxDone, "MemoryDriver: transaction already completed")
	}
	affected, err := execTables(tx.workspace, query, args)
	if err != nil {
		return 0, err
	}
	tx.log = append(tx.log, txOp{query: query, args: args})
	return affected, nil
}

func (tx *memoryTx) Commit() error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.done {
		return dbErr(DBErrTxDone, "MemoryDriver: transaction already completed")
	}
	tx.done = true

	tx.driver.mu.Lock()
	defer tx.driver.mu.Unlock()
	if tx.driver.closed {
		return dbErr(DBErrClosed, "MemoryDriver: driver is closed")
	}
	for _, op := range tx.log {
		if _, err := execTables(tx.driver.tables, op.query, op.args); err != nil {
			return dbErr(DBErrTxFailed, "MemoryDriver: commit replay failed: "+err.Error())
		}
	}
	return nil
}

func (tx *memoryTx) Rollback() error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.done {
		return dbErr(DBErrTxDone, "MemoryDriver: transaction already completed")
	}
	tx.done = true
	// Discard workspace and log — driver tables were never touched.
	return nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func copyRow(row map[string]any) map[string]any {
	c := make(map[string]any, len(row))
	maps.Copy(c, row)
	return c
}

func splitTrim(s string) []string {
	parts := strings.Split(s, ",")
	result := make([]string, len(parts))
	for i, p := range parts {
		result[i] = strings.TrimSpace(p)
	}
	return result
}

func deepCopyTables(tables map[string][]map[string]any) map[string][]map[string]any {
	cp := make(map[string][]map[string]any)
	for table, rows := range tables {
		cpRows := make([]map[string]any, len(rows))
		for i, row := range rows {
			cpRows[i] = copyRow(row)
		}
		cp[table] = cpRows
	}
	return cp
}

// ---------------------------------------------------------------------------
// DBProvider — wraps DBDriver as EffectProvider
// ---------------------------------------------------------------------------

// DBProvider implements the DB effect namespace.
//
// Interp is optional. When non-nil, DB.transaction can run user-defined
// Yoru closures (`fn(tx) => { ... }`) inside the transaction; without it,
// only Go-side BuiltinVal callbacks work. stdlib.InstallAll wires Interp
// automatically.
type DBProvider struct {
	driver DBDriver
	Interp *interpreter.Interpreter
}

// NewDBProvider creates a DBProvider wrapping the given driver.
func NewDBProvider(driver DBDriver) *DBProvider {
	return &DBProvider{driver: driver}
}

// WithInterp attaches an interpreter so DB.transaction can invoke
// user-defined Yoru closures. Returns the provider for chaining.
func (p *DBProvider) WithInterp(interp *interpreter.Interpreter) *DBProvider {
	p.Interp = interp
	return p
}

func (p *DBProvider) EffectName() string { return "DB" }

// dbResultErr converts a driver error into the canonical Result.Err value.
// *DBError kinds pass through; anything else falls back to the operation's
// default kind so non-conforming errors still land in the taxonomy.
func dbResultErr(defaultKind string, err error) interpreter.Value {
	var de *DBError
	if errors.As(err, &de) {
		return interpreter.MakeErrResult(de.Kind, de.Message)
	}
	return interpreter.MakeErrResult(defaultKind, err.Error())
}

// queryFn implements DB.query / tx.query against any query-capable target.
func queryFn(name string, query func(string, []any) ([]map[string]any, error)) *interpreter.BuiltinVal {
	return &interpreter.BuiltinVal{Name: name, Fn: func(args []interpreter.Value) (interpreter.Value, error) {
		if len(args) < 2 {
			return nil, fmt.Errorf("%s() takes 2 arguments (sql, args)", name)
		}
		sql, ok := args[0].(*interpreter.StringVal)
		if !ok {
			return nil, fmt.Errorf("%s() first argument must be String", name)
		}
		rows, err := query(sql.V, listValToGoArgs(args[1]))
		if err != nil {
			return dbResultErr(DBErrQueryFailed, err), nil
		}
		return rowsToListVal(rows), nil
	}}
}

// queryOneFn implements DB.query_one / tx.query_one.
func queryOneFn(name string, queryRow func(string, []any) (map[string]any, error)) *interpreter.BuiltinVal {
	return &interpreter.BuiltinVal{Name: name, Fn: func(args []interpreter.Value) (interpreter.Value, error) {
		if len(args) < 2 {
			return nil, fmt.Errorf("%s() takes 2 arguments (sql, args)", name)
		}
		sql, ok := args[0].(*interpreter.StringVal)
		if !ok {
			return nil, fmt.Errorf("%s() first argument must be String", name)
		}
		row, err := queryRow(sql.V, listValToGoArgs(args[1]))
		if err != nil {
			return dbResultErr(DBErrQueryFailed, err), nil
		}
		if row == nil {
			return &interpreter.NilVal{}, nil
		}
		return rowToObjectVal(row), nil
	}}
}

// execFn implements DB.exec / tx.exec.
func execFn(name string, exec func(string, []any) (int64, error)) *interpreter.BuiltinVal {
	return &interpreter.BuiltinVal{Name: name, Fn: func(args []interpreter.Value) (interpreter.Value, error) {
		if len(args) < 2 {
			return nil, fmt.Errorf("%s() takes 2 arguments (sql, args)", name)
		}
		sql, ok := args[0].(*interpreter.StringVal)
		if !ok {
			return nil, fmt.Errorf("%s() first argument must be String", name)
		}
		affected, err := exec(sql.V, listValToGoArgs(args[1]))
		if err != nil {
			return dbResultErr(DBErrExecFailed, err), nil
		}
		return &interpreter.IntVal{V: affected}, nil
	}}
}

// makeTxHandle wraps a Transaction as the Yoru-visible tx object passed to
// transaction closures: tx.exec / tx.query / tx.query_one. After the
// transaction completes, the driver's db_tx_done errors surface through
// the same Result.Err mapping, so a leaked handle fails loudly.
func makeTxHandle(tx Transaction) *interpreter.ObjectVal {
	return &interpreter.ObjectVal{
		TypeName:        "DBTx",
		HandleNamespace: "DB",
		Fields: map[string]interpreter.Value{
			"query": queryFn("tx.query", tx.Query),
			"query_one": queryOneFn("tx.query_one", func(query string, args []any) (map[string]any, error) {
				rows, err := tx.Query(query, args)
				if err != nil {
					return nil, err
				}
				return rowFromRows(rows)
			}),
			"exec": execFn("tx.exec", tx.Exec),
		},
	}
}

func (p *DBProvider) Methods() map[string]interpreter.Value {
	return map[string]interpreter.Value{
		"query":     queryFn("DB.query", p.driver.Query),
		"query_one": queryOneFn("DB.query_one", p.driver.QueryRow),
		"exec":      execFn("DB.exec", p.driver.Exec),
		"transaction": &interpreter.BuiltinVal{Name: "DB.transaction", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) < 1 {
				return nil, fmt.Errorf("DB.transaction() takes 1 argument (fn)")
			}
			// Accept both Yoru closures (*FunctionVal) and Go-side
			// callbacks (*BuiltinVal). The Yoru path requires the
			// provider to have been wired with an interpreter via
			// WithInterp (or via stdlib.InstallAll).
			switch args[0].(type) {
			case *interpreter.BuiltinVal, *interpreter.FunctionVal:
				// ok
			default:
				return nil, fmt.Errorf("DB.transaction() argument must be a function")
			}
			if _, isFn := args[0].(*interpreter.FunctionVal); isFn && p.Interp == nil {
				return nil, fmt.Errorf("DB.transaction(): Yoru closures require the DB provider to hold an interpreter handle (use WithInterp)")
			}

			tx, err := p.driver.Begin()
			if err != nil {
				return dbResultErr(DBErrTxFailed, err), nil
			}

			// Closures that declare a parameter receive the tx handle —
			// their DB work routes through the transaction. Zero-param
			// closures run without it (any DB.* calls inside are direct
			// and non-transactional); kept for pure bodies and
			// backward compatibility.
			var callArgs []interpreter.Value
			if fnVal, isFn := args[0].(*interpreter.FunctionVal); isFn && len(fnVal.Params) >= 1 {
				callArgs = []interpreter.Value{makeTxHandle(tx)}
			}

			var result interpreter.Value
			var panicReason any
			func() {
				defer func() {
					if r := recover(); r != nil {
						panicReason = r
					}
				}()
				switch fn := args[0].(type) {
				case *interpreter.BuiltinVal:
					v, fnErr := fn.Fn(callArgs)
					if fnErr != nil {
						panicReason = fnErr.Error()
						return
					}
					result = v
				case *interpreter.FunctionVal:
					result = p.Interp.ApplyCallback(fn, callArgs)
				}
			}()

			// Panic path: roll back and surface as Result.Err so callers
			// pattern-match instead of catching a Go error. Matches the
			// rest of the stdlib's failure shape.
			if panicReason != nil {
				_ = tx.Rollback()
				return interpreter.MakeErrResult(DBErrTransactionPanic,
					fmt.Sprintf("transaction body panicked: %v", panicReason)), nil
			}

			// Closure returned Result.Err — roll back and propagate the
			// Err verbatim (don't re-wrap).
			if ev, ok := result.(*interpreter.EnumVal); ok && ev.TypeName == "Result" && ev.Variant == "Err" {
				_ = tx.Rollback()
				return ev, nil
			}

			if err := tx.Commit(); err != nil {
				return dbResultErr(DBErrTxFailed, err), nil
			}

			// On success, wrap the closure's return in Result.Ok so the
			// caller always sees a Result — same symmetric shape `.ask`
			// adopted in Tier 2.5.
			if ev, ok := result.(*interpreter.EnumVal); ok && ev.TypeName == "Result" {
				return ev, nil // already Ok, pass through
			}
			if result == nil {
				result = &interpreter.NilVal{}
			}
			return interpreter.MakeOkResult(result), nil
		}},
	}
}

// ---------------------------------------------------------------------------
// Value conversion helpers
// ---------------------------------------------------------------------------

func listValToGoArgs(v interpreter.Value) []any {
	list, ok := v.(*interpreter.ListVal)
	if !ok || list == nil || list.Elements == nil {
		return nil
	}
	result := make([]any, len(list.Elements))
	for i, elem := range list.Elements {
		result[i] = dbValueToGo(elem)
	}
	return result
}

// dbValueToGo extends the shared JSON converter with DB-specific types:
// Bytes parameters must reach drivers as []byte, not a display string.
func dbValueToGo(v interpreter.Value) any {
	if b, ok := v.(*interpreter.BytesVal); ok {
		return b.V
	}
	return valueToGo(v)
}

// dbGoToValue extends the shared JSON converter with types real drivers
// produce that JSON decoding never does: int64 columns and BLOBs.
func dbGoToValue(raw any) interpreter.Value {
	switch v := raw.(type) {
	case int64:
		return &interpreter.IntVal{V: v}
	case int:
		return &interpreter.IntVal{V: int64(v)}
	case []byte:
		return &interpreter.BytesVal{V: v}
	default:
		return goToValue(raw)
	}
}

func rowToObjectVal(row map[string]any) *interpreter.ObjectVal {
	fields := make(map[string]interpreter.Value, len(row))
	for k, v := range row {
		fields[k] = dbGoToValue(v)
	}
	return &interpreter.ObjectVal{TypeName: "Object", Fields: fields}
}

func rowsToListVal(rows []map[string]any) *interpreter.ListVal {
	elems := make([]interpreter.Value, len(rows))
	for i, row := range rows {
		elems[i] = rowToObjectVal(row)
	}
	return &interpreter.ListVal{Elements: elems}
}
