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

type DBDriver interface {
	Query(query string, args []any) ([]map[string]any, error)
	QueryRow(query string, args []any) (map[string]any, error)
	Exec(query string, args []any) (int64, error)
	Begin() (Transaction, error)
	Close() error
}

type Transaction interface {
	Query(query string, args []any) ([]map[string]any, error)
	Exec(query string, args []any) (int64, error)
	Commit() error
	Rollback() error
}

type MemoryDriver struct {
	mu     sync.RWMutex
	tables map[string][]map[string]any
	closed bool
}

func NewMemoryDriver() *MemoryDriver {
	return &MemoryDriver{
		tables: make(map[string][]map[string]any),
	}
}

var (
	reInsert = regexp.MustCompile(`(?i)^\s*INSERT\s+INTO\s+(\w+)\s*\(([^)]+)\)\s*VALUES\s*\(([^)]+)\)\s*$`)
	reSelect = regexp.MustCompile(`(?i)^\s*SELECT\s+(.+?)\s+FROM\s+(\w+)(?:\s+WHERE\s+(\w+)\s*=\s*(?:\?|\$\d+))?\s*$`)
	reUpdate = regexp.MustCompile(`(?i)^\s*UPDATE\s+(\w+)\s+SET\s+(\w+)\s*=\s*(?:\?|\$\d+)\s+WHERE\s+(\w+)\s*=\s*(?:\?|\$\d+)\s*$`)
	reDelete = regexp.MustCompile(`(?i)^\s*DELETE\s+FROM\s+(\w+)(?:\s+WHERE\s+(\w+)\s*=\s*(?:\?|\$\d+))?\s*$`)
	reCreate = regexp.MustCompile(`(?i)^\s*CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+(\w+)\s*\(`)
)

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

func queryTables(tables map[string][]map[string]any, query string, args []any) ([]map[string]any, error) {
	q := normalizePlaceholders(query)
	m := reSelect.FindStringSubmatch(q)
	if m == nil {
		return nil, dbErr(DBErrQueryFailed, "MemoryDriver: unsupported query: "+query)
	}

	table := m[2]
	whereCol := m[3]
	columns, ok := selectColumns(m[1])
	if !ok {
		return nil, dbErr(DBErrQueryFailed, "MemoryDriver: unsupported query: "+query)
	}

	rows := tables[table]
	if rows == nil {
		return []map[string]any{}, nil
	}

	if whereCol == "" {
		result := make([]map[string]any, len(rows))
		for i, row := range rows {
			result[i] = project(row, columns)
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
			result = append(result, project(row, columns))
		}
	}
	if result == nil {
		result = []map[string]any{}
	}
	return result, nil
}

var reColumn = regexp.MustCompile(`^\w+$`)

func selectColumns(list string) ([]string, bool) {
	if strings.TrimSpace(list) == "*" {
		return nil, true
	}
	var cols []string
	for _, c := range strings.Split(list, ",") {
		c = strings.TrimSpace(c)
		if !reColumn.MatchString(c) {
			return nil, false
		}
		cols = append(cols, c)
	}
	return cols, true
}

func project(row map[string]any, columns []string) map[string]any {
	if columns == nil {
		return copyRow(row)
	}
	out := make(map[string]any, len(columns))
	for _, c := range columns {
		if v, ok := row[c]; ok {
			out[c] = v
		}
	}
	return out
}

func (d *MemoryDriver) QueryRow(query string, args []any) (map[string]any, error) {
	rows, err := d.Query(query, args)
	if err != nil {
		return nil, err
	}
	return rowFromRows(rows)
}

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

func execTables(tables map[string][]map[string]any, query string, args []any) (int64, error) {
	q := normalizePlaceholders(query)

	if m := reCreate.FindStringSubmatch(q); m != nil {
		if tables[m[1]] == nil {
			tables[m[1]] = []map[string]any{}
		}
		return 0, nil
	}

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
	return nil
}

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

type DBProvider struct {
	driver DBDriver
	Interp *interpreter.Interpreter
}

func NewDBProvider(driver DBDriver) *DBProvider {
	return &DBProvider{driver: driver}
}

func (p *DBProvider) WithInterp(interp *interpreter.Interpreter) *DBProvider {
	p.Interp = interp
	return p
}

func (p *DBProvider) EffectName() string { return "DB" }

func dbResultErr(defaultKind string, err error) interpreter.Value {
	var de *DBError
	if errors.As(err, &de) {
		return interpreter.MakeErrResult(de.Kind, de.Message)
	}
	return interpreter.MakeErrResult(defaultKind, err.Error())
}

func queryFn(name string, query func(string, []any) ([]map[string]any, error)) *interpreter.BuiltinVal {
	return &interpreter.BuiltinVal{Name: name, Fn: func(args []interpreter.Value) (interpreter.Value, error) {
		sql, params, bad := dbCallArgs(name, args)
		if bad != nil {
			return bad, nil
		}
		rows, err := query(sql.V, params)
		if err != nil {
			return dbResultErr(DBErrQueryFailed, err), nil
		}
		return rowsToListVal(rows), nil
	}}
}

func queryOneFn(name string, queryRow func(string, []any) (map[string]any, error)) *interpreter.BuiltinVal {
	return &interpreter.BuiltinVal{Name: name, Fn: func(args []interpreter.Value) (interpreter.Value, error) {
		sql, params, bad := dbCallArgs(name, args)
		if bad != nil {
			return bad, nil
		}
		row, err := queryRow(sql.V, params)
		if err != nil {
			return dbResultErr(DBErrQueryFailed, err), nil
		}
		if row == nil {
			return &interpreter.NilVal{}, nil
		}
		return rowToObjectVal(row), nil
	}}
}

func execFn(name string, exec func(string, []any) (int64, error)) *interpreter.BuiltinVal {
	return &interpreter.BuiltinVal{Name: name, Fn: func(args []interpreter.Value) (interpreter.Value, error) {
		sql, params, bad := dbCallArgs(name, args)
		if bad != nil {
			return bad, nil
		}
		affected, err := exec(sql.V, params)
		if err != nil {
			return dbResultErr(DBErrExecFailed, err), nil
		}
		return &interpreter.IntVal{V: affected}, nil
	}}
}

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
			switch args[0].(type) {
			case *interpreter.BuiltinVal, *interpreter.FunctionVal:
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

			if panicReason != nil {
				_ = tx.Rollback()
				return interpreter.MakeErrResult(DBErrTransactionPanic,
					fmt.Sprintf("transaction body panicked: %v", panicReason)), nil
			}

			if ev, ok := result.(*interpreter.EnumVal); ok && ev.TypeName == "Result" && ev.Variant == "Err" {
				_ = tx.Rollback()
				return ev, nil
			}

			if err := tx.Commit(); err != nil {
				return dbResultErr(DBErrTxFailed, err), nil
			}

			if ev, ok := result.(*interpreter.EnumVal); ok && ev.TypeName == "Result" {
				return ev, nil
			}
			if result == nil {
				result = &interpreter.NilVal{}
			}
			return interpreter.MakeOkResult(result), nil
		}},
	}
}

func dbCallArgs(name string, args []interpreter.Value) (*interpreter.StringVal, []any, interpreter.Value) {
	if len(args) < 1 || len(args) > 2 {
		return nil, nil, interpreter.MakeErrResult(DBErrParamMismatch, fmt.Sprintf("%s(sql, args?) takes 1 or 2 arguments, got %d", name, len(args)))
	}
	sql, ok := args[0].(*interpreter.StringVal)
	if !ok {
		return nil, nil, interpreter.MakeErrResult(DBErrParamMismatch, fmt.Sprintf("%s: sql must be a String, got %s", name, args[0].Type()))
	}
	if len(args) == 1 {
		return sql, nil, nil
	}
	if _, isList := args[1].(*interpreter.ListVal); !isList {
		return nil, nil, interpreter.MakeErrResult(DBErrParamMismatch, fmt.Sprintf("%s: args must be a List, got %s", name, args[1].Type()))
	}
	return sql, listValToGoArgs(args[1]), nil
}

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

func dbValueToGo(v interpreter.Value) any {
	if b, ok := v.(*interpreter.BytesVal); ok {
		return b.V
	}
	return valueToGo(v)
}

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
