# DB

The `DB` effect provides query, execute, and transaction operations.

## Choosing a driver — `DB_URL`

```bash
DB_URL=sqlite:///var/lib/myapp/data.db yoru run app.yr   # SQLite file (WAL, 5s busy timeout)
DB_URL=sqlite://:memory:               yoru run app.yr   # shared in-memory SQLite
DB_URL=postgres://user:pass@host:5432/db yoru run app.yr # Postgres (pgx)
yoru run app.yr                                          # unset → in-memory TEST driver
```

With `DB_URL` unset you get the in-memory test driver: schemaless,
fast, and gone on restart — fine for prototyping and tests, never for
data you want to keep. A set-but-broken `DB_URL` does **not** fall back
to the test driver: every DB call fails with
`Result.Err{kind: "db_open_failed"}` so a misconfigured service can't
silently run against a database that evaporates.

All drivers pass one conformance contract, so the same program runs
unchanged against any of them (`examples/showcase/sqlite_todos.yr`
demonstrates byte-identical output on the test driver and real SQLite).

## Operations

| Function | Purpose |
|----------|---------|
| `DB.query(sql, args?)`     | Execute a `SELECT`. Returns a list of rows. |
| `DB.query_one(sql, args?)` | Execute a `SELECT`, return the first row or `nil`. |
| `DB.exec(sql, args?)`      | Execute an `INSERT` / `UPDATE` / `DELETE`. Returns affected row count. |
| `DB.transaction(fn)`      | Run `fn` inside a transaction — see below. |

`args` is a `List` of parameter values and may be left out when the
statement has no placeholders. Anything other than a `List` is
`db_param_mismatch` (`DB.query: args must be a List, got String`).

The in-memory test driver understands a small dialect: `SELECT * | col,
col FROM t [WHERE col = $1]`, single-row `INSERT`, `UPDATE ... SET col =
$1 WHERE col = $2` and `DELETE`. Anything else — functions, aliases,
joins, `CREATE TABLE` — returns `db_query_failed`/`db_exec_failed`
instead of guessing; use `DB_URL=sqlite://:memory:` for real SQL.

Failures are values, never crashes: every operation returns
`Result.Err{kind: "db_*", message: ...}` on error. The kinds are API:
`db_query_failed`, `db_exec_failed`, `db_param_mismatch`,
`db_multiple_rows`, `db_open_failed`, `db_closed`, `db_busy`,
`db_tx_done`, `db_tx_failed`, `db_transaction_panic`, and on Postgres
additionally `db_auth_failed`, `db_conn_lost`, and the retryable
`db_tx_conflict` (serialization failure / deadlock).

## Examples

```yoru,ignore
let orders = DB.query("SELECT * FROM orders WHERE email = $1 LIMIT $2",
                      [email, to_string(limit)])

let one = DB.query_one("SELECT * FROM users WHERE id = $1", [id])

let n = DB.exec("UPDATE users SET active = false WHERE id = $1", [id])
```

## `DB.transaction(fn(tx) => ...)` — transactional closures

`DB.transaction` runs a **Yoru closure** inside a fresh transaction.
Declare a parameter and you receive the transaction handle — `tx.exec`,
`tx.query`, and `tx.query_one` route through the transaction:

```yoru
object CreateOrder { item: String }

fn create_order(req: Request, body: CreateOrder) -> Response effect [DB, Crypto] {
  let result = DB.transaction(fn(tx) => {
    let id = Crypto.random_hex(8)
    tx.exec("INSERT INTO orders (id, item) VALUES ($1, $2)", [id, body.item])
    tx.exec("INSERT INTO audit (action, ref) VALUES ($1, $2)", ["create_order", id])
    Result.Ok(id)
  })
  match result {
    Ok(id) => created({ id: id })
    Err(_) => internal_error("could not create order")
  }
}
```

The return shape is always a `Result`:

- Closure returns a non-`Result` value → wrapped as `Result.Ok(v)` and
  the transaction commits.
- Closure returns `Result.Ok(v)` → passed through, transaction commits.
- Closure returns `Result.Err(...)` → the same `Err` propagates back and
  **every `tx.*` write rolls back**.
- Closure panics (Go-side runtime fault) → rollback, and the caller sees
  `Result.Err{kind: "db_transaction_panic"}`.

A leaked `tx` handle used after the transaction completes fails with
`db_tx_done`.

> **Zero-param closures are not transactional.** `DB.transaction(fn() =>
> ...)` is still accepted for pure bodies and backward compatibility,
> but any `DB.exec` / `DB.query` calls inside it go **directly to the
> database, outside the transaction** — they will not roll back on
> `Err` or panic. If the body touches the database, take the `tx`
> parameter and use it.

Closures capture surrounding lexical scope, so `body` and any helper
functions in the request handler are visible inside the transaction
body.

### Closures vs. plain BEGIN/COMMIT

`DB.transaction(fn(tx) => ...)` is the canonical way to be atomic. The
old `DB.exec("BEGIN", []) ... DB.exec("COMMIT", [])` workaround still
works for drivers that support raw BEGIN/COMMIT, but you lose
rollback-on-error and rollback-on-panic for free with the closure form.

## Custom providers

`DB_URL` covers SQLite and Postgres. For anything else, install a
driver in Go before launching the interpreter:

```go
interp := interpreter.NewInterpreter()
interp.InstallProvider(stdlib.NewDBProvider(myDriver).WithInterp(interp))
stdlib.InstallAll(interp, os.Stderr)
interp.EvalSourceInto(source)
```

`WithInterp(interp)` is required for the Yoru-closure form of
`DB.transaction` to work — without it the provider rejects
`*FunctionVal` with a clear error message. `stdlib.InstallAll` wires
it automatically for the `DB_URL`-selected driver.

The contract is in `stdlib/db.go` (`DBDriver`: `Query`, `QueryRow`,
`Exec`, `Begin`, `Close`), and the conformance suite in
`stdlib/db_conformance_test.go` is the spec a new driver must pass —
including the `db_*` error taxonomy in `stdlib/db_error.go`.
