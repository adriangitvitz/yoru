package stdlib

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/typechecker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func str(s string) *interpreter.StringVal { return &interpreter.StringVal{V: s} }
func num(n int64) *interpreter.IntVal     { return &interpreter.IntVal{V: n} }

func assertErrKindMsg(t *testing.T, v interpreter.Value, kind, msg string) {
	t.Helper()
	ev, ok := v.(*interpreter.EnumVal)
	require.True(t, ok && ev.Variant == "Err", "expected Result.Err, got %s", v.Inspect())
	e := ev.Fields["error"].(*interpreter.ObjectVal)
	assert.Equal(t, kind, e.Fields["kind"].(*interpreter.StringVal).V)
	assert.Equal(t, msg, e.Fields["message"].(*interpreter.StringVal).V)
}

func evalJSON(t *testing.T, decls, expr string) interpreter.Value {
	t.Helper()
	res, err := newInterpWithJSON(t, decls).EvalSourceInto(expr)
	require.NoError(t, err)
	return res.LastValue
}

func TestJSONDecode_InvalidJSON_IsErr(t *testing.T) {
	assertErrKindMsg(t, evalJSON(t, "", `JSON.decode("{bad")`), "json_decode_failed",
		"JSON.decode: invalid JSON: invalid character 'b' looking for beginning of object key string")
}

func TestJSONDecode_Typed_FieldOfWrongType_IsErr(t *testing.T) {
	v := evalJSON(t, `object User { id: Int, name: String }`, `JSON.decode("{\"id\":\"x\",\"name\":\"Ada\"}", "User")`)
	assertErrKindMsg(t, v, "json_decode_failed", "JSON.decode(User): field 'id': expected Int, got String")
}

func TestJSONDecode_Typed_IntWidensToFloatField(t *testing.T) {
	v := evalJSON(t, `object P { x: Float }`, "match JSON.decode(\"{\\\"x\\\":2}\", \"P\") {\n  Err(e) => e,\n  p => p.x\n}")
	assert.Equal(t, &interpreter.FloatVal{V: 2}, v)
}

func TestJSONDecode_Typed_OptionFieldMayBeMissing(t *testing.T) {
	v := evalJSON(t, `object U { name: String, nick: Option[String] }`, "match JSON.decode(\"{\\\"name\\\":\\\"Ada\\\"}\", \"U\") {\n  Err(e) => e,\n  u => u.nick ?? \"none\"\n}")
	assert.Equal(t, str("none"), v)
}

func TestJSONDecode_Typed_NestedObjectIsValidated(t *testing.T) {
	v := evalJSON(t, "object Addr { city: String }\nobject U { addr: Addr }", `JSON.decode("{\"addr\":{\"city\":5}}", "U")`)
	assertErrKindMsg(t, v, "json_decode_failed", "JSON.decode(U): field 'addr.city': expected String, got Int")
}

func TestJSONDecode_Typed_ListElementsAreValidated(t *testing.T) {
	v := evalJSON(t, "object U { tags: List[String] }", `JSON.decode("{\"tags\":[\"a\",2]}", "U")`)
	assertErrKindMsg(t, v, "json_decode_failed", "JSON.decode(U): field 'tags[1]': expected String, got Int")
}

func TestJSONEncode_Function_IsErr(t *testing.T) {
	assertErrKindMsg(t, evalJSON(t, "", `JSON.encode(fn(x: Int) => x)`), "json_encode_failed",
		"JSON.encode: a Function cannot be encoded as JSON")
}

func TestCrypto_Base64URLDecode_Invalid_IsErr(t *testing.T) {
	assertErrKindMsg(t, callMethod(t, &CryptoProvider{}, "base64url_decode", str("!!!")), "crypto_bad_input",
		"Crypto.base64url_decode: illegal base64 data at input byte 0")
}

func TestCrypto_RandomHex_OutOfRange_IsErr(t *testing.T) {
	assertErrKindMsg(t, callMethod(t, &CryptoProvider{}, "random_hex", num(-1)), "crypto_bad_input",
		"Crypto.random_hex: n must be between 0 and 1048576, got -1")
}

func TestTime_Parse_Invalid_IsErr(t *testing.T) {
	assertErrKindMsg(t, callMethod(t, &TimeProvider{}, "parse", str("2024-02-30"), str("2006-01-02")), "time_parse_failed",
		`Time.parse: parsing time "2024-02-30": day out of range`)
}

func TestFS_WriteWith_UnknownOption_IsBadArgs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	require.NoError(t, os.WriteFile(path, []byte("keep"), 0o644))
	opts := &interpreter.ObjectVal{Fields: map[string]interpreter.Value{"no_overwite": &interpreter.BoolVal{V: true}}}
	assertErrKindMsg(t, callMethod(t, &FSProvider{}, "write_with", str(path), str("x"), opts), "fs_bad_args",
		"unknown option 'no_overwite' — use backup, no_overwrite")
	b, _ := os.ReadFile(path)
	assert.Equal(t, "keep", string(b))
}

func TestFS_WriteWith_NonBoolOption_IsBadArgs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	opts := &interpreter.ObjectVal{Fields: map[string]interpreter.Value{"backup": str("yes")}}
	assertErrKindMsg(t, callMethod(t, &FSProvider{}, "write_with", str(path), str("x"), opts), "fs_bad_args",
		"option 'backup' must be a Bool, got String")
}

func TestFS_ReadLines_NegativeOffset_IsBadArgs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	require.NoError(t, os.WriteFile(path, []byte("a\n"), 0o644))
	assertErrKindMsg(t, callMethod(t, &FSProvider{}, "read_lines", str(path), num(-5), num(1)), "fs_bad_args",
		"offset and limit must not be negative")
}

func TestFS_ListRecursive_NegativeDepth_IsBadArgs(t *testing.T) {
	assertErrKindMsg(t, callMethod(t, &FSProvider{}, "list_recursive", str(t.TempDir()), num(-1)), "fs_bad_args",
		"max_depth must not be negative")
}

func TestFS_Delete_NonEmptyDir_IsNotEmpty(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "f"), nil, 0o644))
	v := callMethod(t, &FSProvider{}, "delete", str(dir))
	ev := v.(*interpreter.EnumVal)
	assert.Equal(t, "fs_not_empty", ev.Fields["error"].(*interpreter.ObjectVal).Fields["kind"].(*interpreter.StringVal).V)
}

func TestDiff_TrailingNewline_NoPhantomLine(t *testing.T) {
	v := callMethod(t, &DiffProvider{}, "unified", str("a\nb\n"), str("a\nc\n"))
	assert.Equal(t, "--- a/file\n+++ b/file\n@@ -1,2 +1,2 @@\n a\n-b\n+c\n", v.(*interpreter.StringVal).V)
}

func TestDB_ArgsNotAList_IsParamMismatch(t *testing.T) {
	v := callMethod(t, NewDBProvider(NewMemoryDriver()), "query", str("SELECT * FROM t"), str("x"))
	assertErrKindMsg(t, v, "db_param_mismatch", "DB.query: args must be a List, got String")
}

func TestDB_ArgsOmitted_MeansNoParameters(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO t (id) VALUES (?)", []any{"1"})
	v := callMethod(t, NewDBProvider(d), "query", str("SELECT * FROM t"))
	assert.Equal(t, 1, len(v.(*interpreter.ListVal).Elements))
}

func TestDB_Memory_UnsupportedSelectList_IsErr(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO t (id) VALUES (?)", []any{"1"})
	_, err := d.Query("SELECT count(*) AS n FROM t", nil)
	require.Error(t, err)
	assert.Equal(t, "db_query_failed: MemoryDriver: unsupported query: SELECT count(*) AS n FROM t", err.Error())
}

func TestDB_Memory_SelectColumns_Projects(t *testing.T) {
	d := NewMemoryDriver()
	_, _ = d.Exec("INSERT INTO t (id, name) VALUES (?, ?)", []any{"1", "a"})
	rows, err := d.Query("SELECT name FROM t", nil)
	require.NoError(t, err)
	assert.Equal(t, []map[string]any{{"name": "a"}}, rows)
}

func TestLog_NonStringMessage_IsAnError(t *testing.T) {
	fn := (&LogProvider{}).Methods()["info"].(*interpreter.BuiltinVal)
	_, err := fn.Fn([]interpreter.Value{num(5)})
	require.Error(t, err)
	assert.Equal(t, "Log.info() message must be a String, got Int", err.Error())
}

func TestBuiltinOperationTable_MatchesProviders(t *testing.T) {
	providers := map[string]interpreter.EffectProvider{
		"Crypto": &CryptoProvider{}, "JSON": &JSONProvider{}, "Time": &TimeProvider{}, "Log": &LogProvider{},
		"FS": &FSProvider{}, "Path": &PathProvider{}, "DB": NewDBProvider(NewMemoryDriver()), "HTTP": &HTTPProvider{},
		"Fuzzy": &FuzzyProvider{}, "Diff": &DiffProvider{}, "Checkpoint": &CheckpointProvider{},
	}
	assert.ElementsMatch(t, typechecker.BuiltinOperationNamespaces(), mapsKeys(providers))
	for ns, prov := range providers {
		var names []string
		for k := range prov.Methods() {
			names = append(names, k)
		}
		assert.ElementsMatch(t, typechecker.BuiltinOperationNames(ns), names, ns)
	}
}

func mapsKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
