package stdlib

import (
	"os"
	"strings"
)

// newDBDriverFromEnv selects the DB driver from DB_URL:
//
//	(unset)               → MemoryDriver (test-friendly, schemaless)
//	sqlite://<path>       → SQLite file database
//	sqlite://:memory:     → SQLite shared in-memory database
//
// A set-but-broken DB_URL must fail LOUDLY, not fall back to the in-memory
// mock: if the user asked for a real database, silently running against
// one that evaporates on restart is the worst possible outcome. Every
// operation on the returned driver surfaces the original open error.
func newDBDriverFromEnv() DBDriver {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		return NewMemoryDriver()
	}
	if path, ok := strings.CutPrefix(dbURL, "sqlite://"); ok {
		d, err := NewSQLiteDriver(path)
		if err != nil {
			return &failedDBDriver{err: dbErr(DBErrOpenFailed, "DB_URL "+dbURL+": "+err.Error())}
		}
		return d
	}
	if strings.HasPrefix(dbURL, "postgres://") || strings.HasPrefix(dbURL, "postgresql://") {
		d, err := NewPostgresDriver(dbURL)
		if err != nil {
			return &failedDBDriver{err: dbErr(DBErrOpenFailed, "DB_URL "+dbURL+": "+err.Error())}
		}
		return d
	}
	return &failedDBDriver{err: dbErr(DBErrOpenFailed, "unsupported DB_URL scheme: "+dbURL)}
}

// failedDBDriver carries a construction failure to every call site.
type failedDBDriver struct {
	err *DBError
}

func (d *failedDBDriver) Query(string, []any) ([]map[string]any, error) { return nil, d.err }
func (d *failedDBDriver) QueryRow(string, []any) (map[string]any, error) {
	return nil, d.err
}
func (d *failedDBDriver) Exec(string, []any) (int64, error) { return 0, d.err }
func (d *failedDBDriver) Begin() (Transaction, error)       { return nil, d.err }
func (d *failedDBDriver) Close() error                      { return nil }
