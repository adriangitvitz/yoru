package stdlib

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	_ "modernc.org/sqlite"
)

var memDBCounter atomic.Int64

type SQLiteDriver struct {
	db *sql.DB
}

func NewSQLiteDriver(path string) (*SQLiteDriver, error) {
	var dsn string
	if path == ":memory:" {
		dsn = fmt.Sprintf("file:/yoru-memdb-%d?vfs=memdb&_pragma=busy_timeout(5000)", memDBCounter.Add(1))
	} else {
		dsn = "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	}
	return newSQLiteDriverDSN(dsn)
}

func newSQLiteDriverDSN(dsn string) (*SQLiteDriver, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, dbErr(DBErrOpenFailed, "sqlite: "+err.Error())
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, dbErr(DBErrOpenFailed, "sqlite: "+err.Error())
	}
	return &SQLiteDriver{db: db}, nil
}

func (d *SQLiteDriver) Query(query string, args []any) ([]map[string]any, error) {
	return sqliteQuery(d.db.Query, query, args)
}

func (d *SQLiteDriver) QueryRow(query string, args []any) (map[string]any, error) {
	rows, err := d.Query(query, args)
	if err != nil {
		return nil, err
	}
	return rowFromRows(rows)
}

func (d *SQLiteDriver) Exec(query string, args []any) (int64, error) {
	return sqliteExec(d.db.Exec, query, args)
}

func (d *SQLiteDriver) Begin() (Transaction, error) {
	tx, err := d.db.Begin()
	if err != nil {
		return nil, sqliteErr(DBErrTxFailed, err)
	}
	return &sqliteTx{tx: tx}, nil
}

func (d *SQLiteDriver) Close() error {
	if err := d.db.Close(); err != nil {
		return dbErr(DBErrClosed, "sqlite: "+err.Error())
	}
	return nil
}

type sqliteTx struct {
	mu   sync.Mutex
	tx   *sql.Tx
	done bool
}

func (t *sqliteTx) checkDone() error {
	if t.done {
		return dbErr(DBErrTxDone, "sqlite: transaction already completed")
	}
	return nil
}

func (t *sqliteTx) Query(query string, args []any) ([]map[string]any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return nil, err
	}
	return sqliteQuery(t.tx.Query, query, args)
}

func (t *sqliteTx) Exec(query string, args []any) (int64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return 0, err
	}
	return sqliteExec(t.tx.Exec, query, args)
}

func (t *sqliteTx) Commit() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return err
	}
	t.done = true
	if err := t.tx.Commit(); err != nil {
		return sqliteErr(DBErrTxFailed, err)
	}
	return nil
}

func (t *sqliteTx) Rollback() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return err
	}
	t.done = true
	if err := t.tx.Rollback(); err != nil {
		return sqliteErr(DBErrTxFailed, err)
	}
	return nil
}

func sqliteQuery(queryFn func(string, ...any) (*sql.Rows, error), query string, args []any) ([]map[string]any, error) {
	conv, expected, countable := convertSQLitePlaceholders(query)
	if countable && expected != len(args) {
		return nil, dbErr(DBErrParamMismatch,
			fmt.Sprintf("sqlite: statement wants %d parameters, got %d", expected, len(args)))
	}
	rows, err := queryFn(conv, args...)
	if err != nil {
		return nil, sqliteErr(DBErrQueryFailed, err)
	}
	out, err := scanRows(rows)
	if err != nil {
		return nil, sqliteErr(DBErrQueryFailed, err)
	}
	return out, nil
}

func scanRows(rows *sql.Rows) ([]map[string]any, error) {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			row[c] = vals[i]
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func sqliteExec(execFn func(string, ...any) (sql.Result, error), query string, args []any) (int64, error) {
	conv, expected, countable := convertSQLitePlaceholders(query)
	if countable && expected != len(args) {
		return 0, dbErr(DBErrParamMismatch,
			fmt.Sprintf("sqlite: statement wants %d parameters, got %d", expected, len(args)))
	}
	res, err := execFn(conv, args...)
	if err != nil {
		return 0, sqliteErr(DBErrExecFailed, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, sqliteErr(DBErrExecFailed, err)
	}
	return affected, nil
}

func sqliteErr(defaultKind string, err error) *DBError {
	msg := err.Error()
	switch {
	case errors.Is(err, sql.ErrTxDone):
		return dbErr(DBErrTxDone, "sqlite: "+msg)
	case strings.Contains(msg, "database is closed"):
		return dbErr(DBErrClosed, "sqlite: "+msg)
	case strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "database is locked"):
		return dbErr(DBErrBusy, "sqlite: "+msg)
	case strings.Contains(msg, "expected") && strings.Contains(msg, "arguments"):
		return dbErr(DBErrParamMismatch, "sqlite: "+msg)
	}
	return dbErr(defaultKind, "sqlite: "+msg)
}

func convertSQLitePlaceholders(query string) (converted string, expected int, countable bool) {
	var b strings.Builder
	b.Grow(len(query))
	inString := false
	maxNumbered := 0
	bare := 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		if c == '\'' {
			inString = !inString
			b.WriteByte(c)
			continue
		}
		if inString {
			b.WriteByte(c)
			continue
		}
		if c == '$' && i+1 < len(query) && query[i+1] >= '1' && query[i+1] <= '9' {
			j := i + 1
			for j < len(query) && query[j] >= '0' && query[j] <= '9' {
				j++
			}
			n := 0
			for _, d := range query[i+1 : j] {
				n = n*10 + int(d-'0')
			}
			if n > maxNumbered {
				maxNumbered = n
			}
			b.WriteByte('?')
			b.WriteString(query[i+1 : j])
			i = j - 1
			continue
		}
		if c == '?' {
			bare++
		}
		b.WriteByte(c)
	}
	switch {
	case maxNumbered > 0 && bare == 0:
		return b.String(), maxNumbered, true
	case maxNumbered == 0 && bare > 0:
		return b.String(), bare, true
	case maxNumbered == 0 && bare == 0:
		return b.String(), 0, true
	default:
		return b.String(), 0, false
	}
}
