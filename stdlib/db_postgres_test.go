package stdlib

// Postgres driver tests (Sprint 34, T3). Env-gated like the Redis/Kafka
// providers: every test skips unless POSTGRES_URL is set, e.g.
//
//	docker run -d --rm -e POSTGRES_PASSWORD=yoru -p 5499:5432 postgres:16-alpine
//	POSTGRES_URL='postgres://postgres:yoru@localhost:5499/postgres?sslmode=disable' \
//	  go test ./stdlib/ -run Postgres -race
//
// The conformance factory gives each subtest its own schema (search_path)
// so subtests cannot see each other's tables — the same isolation a fresh
// MemoryDriver or temp-file SQLite database provides.

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var pgSchemaCounter atomic.Int64

func postgresURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("POSTGRES_URL")
	if url == "" {
		t.Skip("POSTGRES_URL not set; skipping Postgres integration tests")
	}
	return url
}

// postgresFactory builds a driver pinned to a fresh schema per call.
func postgresFactory(t *testing.T) DBDriver {
	t.Helper()
	url := postgresURL(t)
	schema := fmt.Sprintf("yoru_conf_%d_%d", os.Getpid(), pgSchemaCounter.Add(1))

	admin, err := NewPostgresDriver(url)
	require.NoError(t, err)
	_, err = admin.Exec("CREATE SCHEMA "+schema, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP SCHEMA "+schema+" CASCADE", nil)
		_ = admin.Close()
	})

	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	d, err := NewPostgresDriver(url + sep + "search_path=" + schema)
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestDBConformance_PostgresDriver(t *testing.T) {
	postgresURL(t)
	RunDBDriverConformance(t, postgresFactory)
	RunDBProviderConformance(t, postgresFactory)
}

// DB_URL=postgres://... must select this driver through InstallAll, same
// as the sqlite:// path pinned in db_env_test.go.
func TestInstallAll_DBURL_Postgres_UsesRealDriver(t *testing.T) {
	url := postgresURL(t)
	t.Setenv("DB_URL", url)

	interp := installAllInterp(t)
	v := evalLast(t, interp, `
DB.exec("CREATE TABLE IF NOT EXISTS env_probe (id TEXT)", [])
DB.exec("INSERT INTO env_probe (id) VALUES ($1)", ["from-env"])
len(DB.query("SELECT * FROM env_probe WHERE id = $1", ["from-env"]))
`)
	count, ok := v.(*interpreter.IntVal)
	require.True(t, ok, "expected IntVal, got %T (%v)", v, v)
	assert.GreaterOrEqual(t, count.V, int64(1))

	// Cleanup the shared database.
	d, err := NewPostgresDriver(url)
	require.NoError(t, err)
	defer d.Close()
	_, _ = d.Exec("DROP TABLE IF EXISTS env_probe", nil)
}

// ---------------------------------------------------------------------------
// Postgres-specific behavior
// ---------------------------------------------------------------------------

func TestPostgres_UnreachableHost_db_open_failed_Bounded(t *testing.T) {
	postgresURL(t)
	start := time.Now()
	// Non-routable RFC 5737 address: connection must time out, not hang.
	_, err := NewPostgresDriver("postgres://yoru:nope@192.0.2.1:5432/db?connect_timeout=2")
	elapsed := time.Since(start)
	requireDBErrKind(t, err, DBErrOpenFailed)
	assert.Less(t, elapsed, 15*time.Second, "open failure must be bounded, not a hang")
}

func TestPostgres_AuthFailure_db_auth_failed(t *testing.T) {
	url := postgresURL(t)
	// Same server, wrong password: rewrite the userinfo.
	at := strings.Index(url, "@")
	require.Greater(t, at, 0, "POSTGRES_URL must contain credentials for this test")
	scheme := strings.Index(url, "://")
	user := url[scheme+3 : at]
	if i := strings.Index(user, ":"); i >= 0 {
		user = user[:i]
	}
	badURL := url[:scheme+3] + user + ":definitely-wrong-password" + url[at:]
	_, err := NewPostgresDriver(badURL)
	requireDBErrKind(t, err, DBErrAuthFailed)
}

func TestPostgres_ConnectionKilledMidSession_RecoversViaPool(t *testing.T) {
	d := postgresFactory(t)
	_, err := d.Exec(`CREATE TABLE IF NOT EXISTS survivors (id TEXT)`, nil)
	require.NoError(t, err)
	_, err = d.Exec("INSERT INTO survivors (id) VALUES ($1)", []any{"s1"})
	require.NoError(t, err)

	// Kill every backend except our own admin connection.
	admin, err := NewPostgresDriver(postgresURL(t))
	require.NoError(t, err)
	defer admin.Close()
	_, err = admin.Query(
		"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND datname = current_database()", nil)
	require.NoError(t, err)

	// database/sql discards broken pooled connections and retries; the
	// driver must come back without the caller doing anything.
	rows, err := d.Query("SELECT * FROM survivors", nil)
	require.NoError(t, err, "pool must recover after backends are terminated")
	assert.Len(t, rows, 1)
}

func TestPostgres_PoolExhaustion_BoundedNotDeadlocked(t *testing.T) {
	url := postgresURL(t)
	d, err := newPostgresDriverConfig(url, 1, 2*time.Second) // 1 conn, 2s op timeout
	require.NoError(t, err)
	defer d.Close()

	// The transaction pins the pool's only connection.
	tx, err := d.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	start := time.Now()
	_, err = d.Query("SELECT 1", nil)
	elapsed := time.Since(start)
	requireDBErrKind(t, err, DBErrBusy)
	assert.Less(t, elapsed, 10*time.Second, "pool wait must be bounded by the op timeout")
}

func TestPostgres_SerializationConflict_db_tx_conflict(t *testing.T) {
	d := postgresFactory(t)
	_, err := d.Exec(`CREATE TABLE IF NOT EXISTS counters (id TEXT, n INTEGER)`, nil)
	require.NoError(t, err)
	_, err = d.Exec("INSERT INTO counters (id, n) VALUES ($1, $2)", []any{"c", int64(0)})
	require.NoError(t, err)

	// Deterministic conflict under SERIALIZABLE: both transactions take
	// their snapshot (the SELECT), tx1 updates and commits, then tx2
	// updates the same row from its now-stale snapshot — Postgres raises
	// SQLSTATE 40001 ("could not serialize access due to concurrent
	// update"), which must surface as the retryable db_tx_conflict.
	tx1, err := d.Begin()
	require.NoError(t, err)
	tx2, err := d.Begin()
	require.NoError(t, err)
	defer func() { _ = tx2.Rollback() }()

	for _, tx := range []Transaction{tx1, tx2} {
		_, err = tx.Exec("SET TRANSACTION ISOLATION LEVEL SERIALIZABLE", nil)
		require.NoError(t, err)
		_, err = tx.Query("SELECT n FROM counters WHERE id = $1", []any{"c"})
		require.NoError(t, err)
	}

	_, err = tx1.Exec("UPDATE counters SET n = $1 WHERE id = $2", []any{int64(1), "c"})
	require.NoError(t, err)
	require.NoError(t, tx1.Commit())

	_, err = tx2.Exec("UPDATE counters SET n = $1 WHERE id = $2", []any{int64(2), "c"})
	requireDBErrKind(t, err, DBErrTxConflict)
}
