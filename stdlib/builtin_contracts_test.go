package stdlib

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/internal/testcert"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/typechecker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type contractCase struct {
	ns, op, src string
	outcome     string
}

func builtinObjectFields(t *testing.T) map[string]map[string]string {
	t.Helper()
	prog := parser.New(lexer.New(typechecker.BuiltinObjectSource())).ParseProgram()
	out := map[string]map[string]string{}
	for _, stmt := range prog.Statements {
		decl, ok := stmt.(*parser.ObjectDecl)
		require.True(t, ok)
		fields := map[string]string{}
		for _, f := range decl.Fields {
			fields[f.Name] = f.TypeExpr
		}
		out[decl.Name] = fields
	}
	return out
}

func valueConforms(v interpreter.Value, typ string, objects map[string]map[string]string) bool {
	switch {
	case typ == "Any":
		return true
	case typ == "String":
		_, ok := v.(*interpreter.StringVal)
		return ok
	case typ == "Int":
		_, ok := v.(*interpreter.IntVal)
		return ok
	case typ == "Bool":
		_, ok := v.(*interpreter.BoolVal)
		return ok
	case typ == "Bytes":
		_, ok := v.(*interpreter.BytesVal)
		return ok
	case typ == "Nil":
		_, ok := v.(*interpreter.NilVal)
		return ok
	case typ == "Object":
		_, ok := v.(*interpreter.ObjectVal)
		return ok
	case strings.HasPrefix(typ, "Map["):
		_, ok := v.(*interpreter.MapVal)
		return ok
	case strings.HasPrefix(typ, "Result["):
		ev, ok := v.(*interpreter.EnumVal)
		return ok && ev.TypeName == "Result"
	case strings.HasPrefix(typ, "[") && strings.HasSuffix(typ, "]"):
		list, ok := v.(*interpreter.ListVal)
		if !ok {
			return false
		}
		for _, el := range list.Elements {
			if !valueConforms(el, typ[1:len(typ)-1], objects) {
				return false
			}
		}
		return true
	}
	fields, known := objects[typ]
	obj, isObj := v.(*interpreter.ObjectVal)
	if !known || !isObj {
		return false
	}
	for name, ft := range fields {
		fv, present := obj.Fields[name]
		if !present || !valueConforms(fv, ft, objects) {
			return false
		}
	}
	return true
}

func outcomeOf(v interpreter.Value) string {
	if ev, ok := v.(*interpreter.EnumVal); ok && ev.TypeName == "Result" && ev.Variant == "Err" {
		return "err"
	}
	if _, ok := v.(*interpreter.NilVal); ok {
		return "nil"
	}
	return "value"
}

func conformsToContract(v interpreter.Value, contract string, objects map[string]map[string]string) bool {
	parts := strings.Split(contract, " | ")
	switch outcomeOf(v) {
	case "err":
		for _, p := range parts[1:] {
			if p == "Err" {
				return true
			}
		}
		return false
	case "nil":
		for _, p := range parts[1:] {
			if p == "nil" {
				return true
			}
		}
	}
	return valueConforms(v, parts[0], objects)
}

func contractCases(t *testing.T) (*interpreter.Interpreter, []contractCase) {
	t.Helper()
	t.Setenv("DB_URL", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	require.NoError(t, os.WriteFile(file, []byte("hello\nworld\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "doomed.txt"), []byte("x"), 0o644))
	missing := filepath.Join(dir, "missing.txt")
	under := filepath.Join(file, "under")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	t.Cleanup(srv.Close)
	ca, err := testcert.NewCA("contract-ca")
	require.NoError(t, err)
	caPath, err := ca.WriteCert(dir)
	require.NoError(t, err)

	q := func(s string) string { return fmt.Sprintf("%q", s) }
	j := func(name string) string { return q(filepath.Join(dir, name)) }
	cases := []contractCase{
		{"Crypto", "sha256", `Crypto.sha256("a")`, "value"},
		{"Crypto", "hmac_sha256", `Crypto.hmac_sha256("k", "m")`, "value"},
		{"Crypto", "random_hex", `Crypto.random_hex(8)`, "value"},
		{"Crypto", "random_hex", `Crypto.random_hex(-1)`, "err"},
		{"Crypto", "base64url_encode", `Crypto.base64url_encode("a")`, "value"},
		{"Crypto", "base64url_decode", `Crypto.base64url_decode("YQ")`, "value"},
		{"Crypto", "base64url_decode", `Crypto.base64url_decode("@@")`, "err"},
		{"Crypto", "constant_time_eq", `Crypto.constant_time_eq("a", "b")`, "value"},
		{"JSON", "encode", `JSON.encode({ a: 1 })`, "value"},
		{"JSON", "encode", `JSON.encode(fn(x) => x)`, "err"},
		{"JSON", "decode", `JSON.decode("{\"a\":1}")`, "value"},
		{"JSON", "decode", `JSON.decode("{bad")`, "err"},
		{"JSON", "get", `JSON.get({ a: 1 }, "a")`, "value"},
		{"JSON", "get", `JSON.get({ a: 1 }, "b")`, "nil"},
		{"JSON", "merge", `JSON.merge({ a: 1 }, { b: 2 })`, "value"},
		{"JSON", "pretty", `JSON.pretty({ a: 1 })`, "value"},
		{"JSON", "pretty", `JSON.pretty(fn(x) => x)`, "err"},
		{"Time", "now_unix", `Time.now_unix()`, "value"},
		{"Time", "now_ms", `Time.now_ms()`, "value"},
		{"Time", "now_iso", `Time.now_iso()`, "value"},
		{"Time", "sleep", `Time.sleep(1)`, "nil"},
		{"Time", "add", `Time.add(1, 2)`, "value"},
		{"Time", "format", `Time.format(0, "2006")`, "value"},
		{"Time", "parse", `Time.parse("2020", "2006")`, "value"},
		{"Time", "parse", `Time.parse("x", "2006")`, "err"},
		{"Log", "debug", `Log.debug("m")`, "nil"},
		{"Log", "info", `Log.info("m")`, "nil"},
		{"Log", "warn", `Log.warn("m")`, "nil"},
		{"Log", "error", `Log.error("m")`, "nil"},
		{"Log", "with", `Log.with({ a: 1 })`, "nil"},
		{"Log", "info_fields", `Log.info_fields("m", { a: 1 })`, "nil"},
		{"Log", "error_fields", `Log.error_fields("m", { a: 1 })`, "nil"},
		{"FS", "read", `FS.read(` + q(file) + `)`, "value"},
		{"FS", "read", `FS.read(` + q(missing) + `)`, "err"},
		{"FS", "read_bytes", `FS.read_bytes(` + q(file) + `)`, "value"},
		{"FS", "read_bytes", `FS.read_bytes(` + q(missing) + `)`, "err"},
		{"FS", "read_lines", `FS.read_lines(` + q(file) + `, 0, 10)`, "value"},
		{"FS", "read_lines", `FS.read_lines(` + q(missing) + `, 0, 10)`, "err"},
		{"FS", "write", `FS.write(` + j("b.txt") + `, "x")`, "value"},
		{"FS", "write", `FS.write(` + q(under) + `, "x")`, "err"},
		{"FS", "write_bytes", `FS.write_bytes(` + j("c.bin") + `, FS.read_bytes(` + q(file) + `))`, "value"},
		{"FS", "write_bytes", `FS.write_bytes(` + q(under) + `, FS.read_bytes(` + q(file) + `))`, "err"},
		{"FS", "write_with", `FS.write_with(` + j("d.txt") + `, "x", { backup: false })`, "value"},
		{"FS", "write_with", `FS.write_with(` + q(file) + `, "x", { no_overwrite: true })`, "err"},
		{"FS", "write_tracked", `FS.with_session(fn() => {
  FS.read(` + j("b.txt") + `)
  FS.write_tracked(` + j("b.txt") + `, "y")
})`, "value"},
		{"FS", "write_tracked", `FS.write_tracked(` + q(file) + `, "x")`, "err"},
		{"FS", "write_tracked_with", `FS.with_session(fn() => {
  FS.read(` + j("d.txt") + `)
  FS.write_tracked_with(` + j("d.txt") + `, "y", { backup: false })
})`, "value"},
		{"FS", "write_tracked_with", `FS.with_session(fn() => FS.write_tracked_with(` + q(file) + `, "x", { backup: false }))`, "err"},
		{"FS", "with_session", `FS.with_session(fn() => 1)`, "value"},
		{"FS", "exists", `FS.exists(` + q(missing) + `)`, "value"},
		{"FS", "stat", `FS.stat(` + q(file) + `)`, "value"},
		{"FS", "stat", `FS.stat(` + q(missing) + `)`, "err"},
		{"FS", "is_binary", `FS.is_binary(` + q(file) + `)`, "value"},
		{"FS", "is_binary", `FS.is_binary(` + q(missing) + `)`, "err"},
		{"FS", "list", `FS.list(` + q(dir) + `)`, "value"},
		{"FS", "list", `FS.list(` + q(missing) + `)`, "err"},
		{"FS", "list_recursive", `FS.list_recursive(` + q(dir) + `, 2)`, "value"},
		{"FS", "list_recursive", `FS.list_recursive(` + q(missing) + `, 2)`, "err"},
		{"FS", "delete", `FS.delete(` + j("doomed.txt") + `)`, "nil"},
		{"FS", "delete", `FS.delete(` + q(missing) + `)`, "err"},
		{"FS", "mkdir", `FS.mkdir(` + j("sub") + `)`, "nil"},
		{"FS", "mkdir", `FS.mkdir(` + q(under) + `)`, "err"},
		{"FS", "copy", `FS.copy(` + q(file) + `, ` + j("copy.txt") + `)`, "value"},
		{"FS", "copy", `FS.copy(` + q(missing) + `, ` + j("copy2.txt") + `)`, "err"},
		{"Path", "join", `Path.join(["a", "b"])`, "value"},
		{"Path", "resolve", `Path.resolve(` + q(dir) + `)`, "value"},
		{"Path", "dirname", `Path.dirname("/a/b")`, "value"},
		{"Path", "basename", `Path.basename("/a/b")`, "value"},
		{"Path", "extname", `Path.extname("/a/b.txt")`, "value"},
		{"Path", "is_within", `Path.is_within("/a/b", "/a")`, "value"},
		{"DB", "exec", `DB.exec("INSERT INTO t (id, name) VALUES ($1, $2)", ["1", "Ada"])`, "value"},
		{"DB", "exec", `DB.exec("BOGUS", [])`, "err"},
		{"DB", "query", `DB.query("SELECT * FROM t", [])`, "value"},
		{"DB", "query", `DB.query("NOT SQL", [])`, "err"},
		{"DB", "query_one", `DB.query_one("SELECT * FROM t WHERE id = $1", ["1"])`, "value"},
		{"DB", "query_one", `DB.query_one("SELECT * FROM t WHERE id = $1", ["zz"])`, "nil"},
		{"DB", "query_one", `DB.query_one("NOT SQL", [])`, "err"},
		{"DB", "transaction", `DB.transaction(fn(tx) => Result.Ok(1))`, "value"},
		{"DB", "transaction", `DB.transaction(fn(tx) => Result.Err("no"))`, "err"},
		{"HTTP", "get", `HTTP.get(` + q(srv.URL) + `)`, "value"},
		{"HTTP", "get", `HTTP.get("http://127.0.0.1:1/x")`, "err"},
		{"HTTP", "post", `HTTP.post(` + q(srv.URL) + `, "b")`, "value"},
		{"HTTP", "post", `HTTP.post("http://127.0.0.1:1/x", "b")`, "err"},
		{"HTTP", "client", `HTTP.client({ ca: ` + q(caPath) + ` })`, "value"},
		{"HTTP", "client", `HTTP.client({ ca: "/nonexistent/ca.pem" })`, "err"},
		{"Fuzzy", "find_replace", `Fuzzy.find_replace("hello world", "hello world", "bye", 1)`, "value"},
		{"Fuzzy", "find_replace", `Fuzzy.find_replace("abc", "zz", "x", 1)`, "err"},
		{"Diff", "unified", `Diff.unified("a\n", "b\n")`, "value"},
		{"Diff", "unified_named", `Diff.unified_named("a\n", "b\n", "f.txt")`, "value"},
		{"Checkpoint", "save", `Checkpoint.save(` + j("cp.json") + `, 1)`, "value"},
		{"Checkpoint", "load", `Checkpoint.load(` + j("cp.json") + `)`, "value"},
	}

	interp := interpreter.NewInterpreter()
	InstallAll(interp, io.Discard)
	_, err = interp.EvalSourceInto(`DB.exec("CREATE TABLE IF NOT EXISTS t (id TEXT, name TEXT)", [])`)
	require.NoError(t, err)
	return interp, cases
}

func TestBuiltinContracts_RealProvidersReturnWhatTheContractDeclares(t *testing.T) {
	interp, cases := contractCases(t)
	objects := builtinObjectFields(t)
	for _, c := range cases {
		contract, known := typechecker.BuiltinReturnContract(c.ns, c.op)
		require.True(t, known, "%s.%s has no contract", c.ns, c.op)
		res, err := interp.EvalSourceInto(c.src)
		require.NoError(t, err, c.src)
		v := res.LastValue
		assert.Equal(t, c.outcome, outcomeOf(v), "%s.%s: %s returned %s", c.ns, c.op, c.src, v.Inspect())
		assert.True(t, conformsToContract(v, contract, objects), "%s.%s returned %s, outside its contract %q", c.ns, c.op, v.Inspect(), contract)
	}
}

func TestBuiltinContracts_EveryOperationHasACase(t *testing.T) {
	_, cases := contractCases(t)
	covered := map[string]bool{}
	for _, c := range cases {
		covered[c.ns+"."+c.op] = true
	}
	for _, ns := range typechecker.BuiltinOperationNamespaces() {
		for _, op := range typechecker.BuiltinOperationNames(ns) {
			assert.True(t, covered[ns+"."+op], "%s.%s has no contract case", ns, op)
		}
	}
}

func TestBuiltinContracts_ErrOnlyAppearsWhereDeclared(t *testing.T) {
	_, cases := contractCases(t)
	for _, c := range cases {
		contract, _ := typechecker.BuiltinReturnContract(c.ns, c.op)
		if c.outcome == "err" {
			assert.Contains(t, contract, "| Err", "%s.%s fails at run time but its contract %q has no Err", c.ns, c.op, contract)
		}
	}
}
