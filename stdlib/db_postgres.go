package stdlib

// Postgres DBDriver (Sprint 34, T3) backed by pgx/v5 through database/sql.
// Passes the same conformance suite as MemoryDriver and SQLite; all
// failures map onto the *DBError taxonomy in db_error.go via SQLSTATE.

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

// PostgresDriver wraps database/sql + pgx as a DBDriver.
type PostgresDriver struct {
	db        *sql.DB
	opTimeout time.Duration
}

// NewPostgresDriver connects to a Postgres URL
// (postgres://user:pass@host:port/db?sslmode=...). Construction pings the
// server so a bad URL fails here, not on first query.
func NewPostgresDriver(url string) (*PostgresDriver, error) {
	return newPostgresDriverConfig(url, pgDefaultMaxConns, pgDefaultOpTimeout)
}

// newPostgresDriverConfig exposes pool size and per-operation timeout for
// tests (e.g. forcing pool exhaustion deterministically).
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
		// A pooled connection died server-side (e.g. pg_terminate_backend)
		// and surfaced on first use. Reads are safe to retry once on a
		// fresh connection. Writes are NOT auto-retried: an Exec may have
		// applied before the connection dropped, so db_conn_lost surfaces
		// and the application decides.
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
	// Deliberately NOT the op-timeout context: sql.BeginTx ties the
	// context to the whole transaction lifetime and would roll it back
	// mid-flight after opTimeout. Statement-level timeouts still apply
	// inside the transaction.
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

// ---------------------------------------------------------------------------
// Transaction
// ---------------------------------------------------------------------------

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

// ---------------------------------------------------------------------------
// Error mapping & placeholder pre-flight
// ---------------------------------------------------------------------------

// pgErrKind maps SQLSTATE classes onto the DBError taxonomy.
func pgErrKind(err error) (string, bool) {
	var pge *pgconn.PgError
	if errors.As(err, &pge) {
		switch {
		case pge.Code == "40001" || pge.Code == "40P01":
			// serialization_failure / deadlock_detected — retryable.
			return DBErrTxConflict, true
		case strings.HasPrefix(pge.Code, "28"):
			// invalid_authorization_specification / invalid_password
			return DBErrAuthFailed, true
		case strings.HasPrefix(pge.Code, "08"), strings.HasPrefix(pge.Code, "57"):
			// connection_exception family / operator_intervention
			// (57P01 = backend terminated by administrator)
			return DBErrConnLost, true
		}
		return "", false
	}
	switch {
	case errors.Is(err, sql.ErrTxDone):
		return DBErrTxDone, true
	case errors.Is(err, context.DeadlineExceeded):
		// Statement or pool-acquire timed out — contention, not corruption.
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

// pgPreflight validates the $N placeholder count against the args.
// Postgres placeholders are exclusively $N — bare ? is an operator
// (e.g. JSONB existence), so unlike SQLite it is never counted.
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
