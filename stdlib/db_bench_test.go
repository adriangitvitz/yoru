package stdlib

// DB driver benchmarks (Sprint 34, T8). Correctness is asserted inside
// every loop — see benchmarks/README.md for recorded baselines.
//
// Run: go test ./stdlib/ -bench BenchmarkDB -run ^$

import (
	"fmt"
	"path/filepath"
	"testing"
)

func benchSQLite(b *testing.B) DBDriver {
	b.Helper()
	d, err := NewSQLiteDriver(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = d.Close() })
	if _, err := d.Exec(`CREATE TABLE IF NOT EXISTS items (id TEXT, n BIGINT)`, nil); err != nil {
		b.Fatal(err)
	}
	return d
}

func BenchmarkDB_SQLite_ExecInsert(b *testing.B) {
	d := benchSQLite(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		affected, err := d.Exec("INSERT INTO items (id, n) VALUES ($1, $2)",
			[]any{fmt.Sprintf("id-%d", i), int64(i)})
		if err != nil {
			b.Fatal(err)
		}
		if affected != 1 {
			b.Fatalf("insert affected %d rows, want 1", affected)
		}
	}
}

func BenchmarkDB_SQLite_QueryByID(b *testing.B) {
	d := benchSQLite(b)
	for i := 0; i < 1000; i++ {
		if _, err := d.Exec("INSERT INTO items (id, n) VALUES ($1, $2)",
			[]any{fmt.Sprintf("id-%d", i), int64(i)}); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := d.Query("SELECT * FROM items WHERE id = $1",
			[]any{fmt.Sprintf("id-%d", i%1000)})
		if err != nil {
			b.Fatal(err)
		}
		if len(rows) != 1 {
			b.Fatalf("query returned %d rows, want 1", len(rows))
		}
	}
}

func BenchmarkDB_SQLite_TransactionInsertCommit(b *testing.B) {
	d := benchSQLite(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tx, err := d.Begin()
		if err != nil {
			b.Fatal(err)
		}
		if _, err := tx.Exec("INSERT INTO items (id, n) VALUES ($1, $2)",
			[]any{fmt.Sprintf("tx-%d", i), int64(i)}); err != nil {
			b.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	rows, err := d.Query("SELECT * FROM items", nil)
	if err != nil {
		b.Fatal(err)
	}
	if len(rows) != b.N {
		b.Fatalf("committed %d rows, found %d", b.N, len(rows))
	}
}

func BenchmarkDB_Memory_ExecInsert(b *testing.B) {
	d := NewMemoryDriver()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		affected, err := d.Exec("INSERT INTO items (id, n) VALUES ($1, $2)",
			[]any{fmt.Sprintf("id-%d", i), int64(i)})
		if err != nil {
			b.Fatal(err)
		}
		if affected != 1 {
			b.Fatalf("insert affected %d rows, want 1", affected)
		}
	}
}
