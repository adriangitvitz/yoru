package stdlib

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	pgDefaultMaxConns  = 8
	pgDefaultOpTimeout = 30 * time.Second
)

type PostgresDriver struct {
	db        *sql.DB
	opTimeout time.Duration
}

func NewPostgresDriver(url string) (*PostgresDriver, error) {
	return newPostgresDriverConfig(url, pgDefaultMaxConns, pgDefaultOpTimeout)
}

func newPostgresDriverConfig(url string, maxConns int, opTimeout time.Duration) (*PostgresDriver, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, dbErr(DBErrOpenFailed, "postgres: "+err.Error())
	}
	db.SetMaxOpenConns(maxConns)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		if kind, ok := pgErrKind(err); ok && kind == DBErrAuthFailed {
			return nil, dbErr(DBErrAuthFailed, "postgres: "+err.Error())
		}
		return nil, dbErr(DBErrOpenFailed, "postgres: "+err.Error())
	}
	return &PostgresDriver{db: db, opTimeout: opTimeout}, nil
}

func (d *PostgresDriver) opCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d.opTimeout)
}

func (d *PostgresDriver) Query(query string, args []any) ([]map[string]any, error) {
	if err := pgPreflight(query, args); err != nil {
		return nil, err
	}
	out, err := d.queryOnce(query, args)
	if derr, ok := err.(*DBError); ok && derr.Kind == DBErrConnLost {
		out, err = d.queryOnce(query, args)
	}
	return out, err
}

func (d *PostgresDriver) queryOnce(query string, args []any) ([]map[string]any, error) {
	ctx, cancel := d.opCtx()
	defer cancel()
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, pgErr(DBErrQueryFailed, err)
	}
	out, err := scanRows(rows)
	if err != nil {
		return nil, pgErr(DBErrQueryFailed, err)
	}
	return out, nil
}

func (d *PostgresDriver) QueryRow(query string, args []any) (map[string]any, error) {
	rows, err := d.Query(query, args)
	if err != nil {
		return nil, err
	}
	return rowFromRows(rows)
}

func (d *PostgresDriver) Exec(query string, args []any) (int64, error) {
	if err := pgPreflight(query, args); err != nil {
		return 0, err
	}
	ctx, cancel := d.opCtx()
	defer cancel()
	res, err := d.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, pgErr(DBErrExecFailed, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, pgErr(DBErrExecFailed, err)
	}
	return affected, nil
}

func (d *PostgresDriver) Begin() (Transaction, error) {
	tx, err := d.db.Begin()
	if err != nil {
		return nil, pgErr(DBErrTxFailed, err)
	}
	return &postgresTx{tx: tx, opTimeout: d.opTimeout}, nil
}

func (d *PostgresDriver) Close() error {
	if err := d.db.Close(); err != nil {
		return dbErr(DBErrClosed, "postgres: "+err.Error())
	}
	return nil
}

type postgresTx struct {
	mu        sync.Mutex
	tx        *sql.Tx
	opTimeout time.Duration
	done      bool
}

func (t *postgresTx) checkDone() error {
	if t.done {
		return dbErr(DBErrTxDone, "postgres: transaction already completed")
	}
	return nil
}

func (t *postgresTx) Query(query string, args []any) ([]map[string]any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return nil, err
	}
	if err := pgPreflight(query, args); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), t.opTimeout)
	defer cancel()
	rows, err := t.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, pgErr(DBErrQueryFailed, err)
	}
	out, err := scanRows(rows)
	if err != nil {
		return nil, pgErr(DBErrQueryFailed, err)
	}
	return out, nil
}

func (t *postgresTx) Exec(query string, args []any) (int64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return 0, err
	}
	if err := pgPreflight(query, args); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), t.opTimeout)
	defer cancel()
	res, err := t.tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, pgErr(DBErrExecFailed, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, pgErr(DBErrExecFailed, err)
	}
	return affected, nil
}

func (t *postgresTx) Commit() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return err
	}
	t.done = true
	if err := t.tx.Commit(); err != nil {
		return pgErr(DBErrTxFailed, err)
	}
	return nil
}

func (t *postgresTx) Rollback() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.checkDone(); err != nil {
		return err
	}
	t.done = true
	if err := t.tx.Rollback(); err != nil {
		return pgErr(DBErrTxFailed, err)
	}
	return nil
}

func pgErrKind(err error) (string, bool) {
	var pge *pgconn.PgError
	if errors.As(err, &pge) {
		switch {
		case pge.Code == "40001" || pge.Code == "40P01":
			return DBErrTxConflict, true
		case strings.HasPrefix(pge.Code, "28"):
			return DBErrAuthFailed, true
		case strings.HasPrefix(pge.Code, "08"), strings.HasPrefix(pge.Code, "57"):
			return DBErrConnLost, true
		}
		return "", false
	}
	switch {
	case errors.Is(err, sql.ErrTxDone):
		return DBErrTxDone, true
	case errors.Is(err, context.DeadlineExceeded):
		return DBErrBusy, true
	case strings.Contains(err.Error(), "database is closed"):
		return DBErrClosed, true
	}
	return "", false
}

func pgErr(defaultKind string, err error) *DBError {
	if kind, ok := pgErrKind(err); ok {
		return dbErr(kind, "postgres: "+err.Error())
	}
	return dbErr(defaultKind, "postgres: "+err.Error())
}

func pgPreflight(query string, args []any) error {
	maxN := 0
	inString := false
	for i := 0; i < len(query); i++ {
		c := query[i]
		if c == '\'' {
			inString = !inString
			continue
		}
		if inString || c != '$' || i+1 >= len(query) || query[i+1] < '1' || query[i+1] > '9' {
			continue
		}
		j := i + 1
		n := 0
		for j < len(query) && query[j] >= '0' && query[j] <= '9' {
			n = n*10 + int(query[j]-'0')
			j++
		}
		if n > maxN {
			maxN = n
		}
		i = j - 1
	}
	if maxN != len(args) {
		return dbErr(DBErrParamMismatch,
			fmt.Sprintf("postgres: statement wants %d parameters, got %d", maxN, len(args)))
	}
	return nil
}
