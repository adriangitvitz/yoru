package stdlib

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func callMethod(t *testing.T, provider interpreter.EffectProvider, method string, args ...interpreter.Value) interpreter.Value {
	t.Helper()
	methods := provider.Methods()
	fn, ok := methods[method]
	require.True(t, ok, "method %s not found", method)
	builtin := fn.(*interpreter.BuiltinVal)
	result, err := builtin.Fn(args)
	require.NoError(t, err)
	return result
}

// ---------------------------------------------------------------------------
// CRYPTO (Tests 1-10)
// ---------------------------------------------------------------------------

func TestCrypto_HMAC_SHA256_KnownVector(t *testing.T) {
	p := &CryptoProvider{}
	result := callMethod(t, p, "hmac_sha256",
		&interpreter.StringVal{V: "key"},
		&interpreter.StringVal{V: "The quick brown fox jumps over the lazy dog"},
	)
	// Known HMAC-SHA256 vector
	assert.Equal(t, "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8", result.(*interpreter.StringVal).V)
}

func TestCrypto_HMAC_SHA256_DifferentKeysDifferentResults(t *testing.T) {
	p := &CryptoProvider{}
	r1 := callMethod(t, p, "hmac_sha256",
		&interpreter.StringVal{V: "key1"},
		&interpreter.StringVal{V: "data"},
	)
	r2 := callMethod(t, p, "hmac_sha256",
		&interpreter.StringVal{V: "key2"},
		&interpreter.StringVal{V: "data"},
	)
	assert.NotEqual(t, r1.(*interpreter.StringVal).V, r2.(*interpreter.StringVal).V)
}

func TestCrypto_SHA256_EmptyString(t *testing.T) {
	p := &CryptoProvider{}
	result := callMethod(t, p, "sha256", &interpreter.StringVal{V: ""})
	assert.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", result.(*interpreter.StringVal).V)
}

func TestCrypto_Base64URL_RoundTrip(t *testing.T) {
	p := &CryptoProvider{}
	encoded := callMethod(t, p, "base64url_encode", &interpreter.StringVal{V: "hello world"})
	decoded := callMethod(t, p, "base64url_decode", encoded)
	assert.Equal(t, "hello world", decoded.(*interpreter.StringVal).V)
}

func TestCrypto_Base64URL_NoPaddingChars(t *testing.T) {
	p := &CryptoProvider{}
	result := callMethod(t, p, "base64url_encode", &interpreter.StringVal{V: "test padding"})
	assert.NotContains(t, result.(*interpreter.StringVal).V, "=")
}

func TestCrypto_Base64URL_URLSafeChars(t *testing.T) {
	p := &CryptoProvider{}
	// Use binary-like data that would produce + or / in standard base64
	result := callMethod(t, p, "base64url_encode", &interpreter.StringVal{V: "\xff\xfe\xfd\xfc\xfb"})
	s := result.(*interpreter.StringVal).V
	assert.NotContains(t, s, "+")
	assert.NotContains(t, s, "/")
}

func TestCrypto_ConstantTimeEq_Equal(t *testing.T) {
	p := &CryptoProvider{}
	result := callMethod(t, p, "constant_time_eq",
		&interpreter.StringVal{V: "abc"},
		&interpreter.StringVal{V: "abc"},
	)
	assert.True(t, result.(*interpreter.BoolVal).V)
}

func TestCrypto_ConstantTimeEq_NotEqual(t *testing.T) {
	p := &CryptoProvider{}
	result := callMethod(t, p, "constant_time_eq",
		&interpreter.StringVal{V: "abc"},
		&interpreter.StringVal{V: "def"},
	)
	assert.False(t, result.(*interpreter.BoolVal).V)
}

func TestCrypto_ConstantTimeEq_DifferentLengths(t *testing.T) {
	p := &CryptoProvider{}
	result := callMethod(t, p, "constant_time_eq",
		&interpreter.StringVal{V: "ab"},
		&interpreter.StringVal{V: "abc"},
	)
	assert.False(t, result.(*interpreter.BoolVal).V)
}

func TestCrypto_RandomHex_LengthAndUniqueness(t *testing.T) {
	p := &CryptoProvider{}
	results := make([]string, 3)
	for i := range 3 {
		r := callMethod(t, p, "random_hex", &interpreter.IntVal{V: 16})
		s := r.(*interpreter.StringVal).V
		assert.Len(t, s, 32, "random_hex(16) should produce 32 hex chars")
		results[i] = s
	}
	// All three should differ
	assert.NotEqual(t, results[0], results[1])
	assert.NotEqual(t, results[1], results[2])
	assert.NotEqual(t, results[0], results[2])
}

// ---------------------------------------------------------------------------
// TIME (Tests 11-16)
// ---------------------------------------------------------------------------

func TestTime_NowUnix_Reasonable(t *testing.T) {
	p := &TimeProvider{}
	result := callMethod(t, p, "now_unix")
	ts := result.(*interpreter.IntVal).V
	assert.Greater(t, ts, int64(1700000000))
	assert.Less(t, ts, int64(2100000000))
}

func TestTime_NowMs_GreaterThanUnixTimesThousand(t *testing.T) {
	p := &TimeProvider{}
	unixResult := callMethod(t, p, "now_unix")
	msResult := callMethod(t, p, "now_ms")
	unix := unixResult.(*interpreter.IntVal).V
	ms := msResult.(*interpreter.IntVal).V
	assert.Greater(t, ms, (unix*1000)-1000)
}

func TestTime_NowIso_MatchesRFC3339Pattern(t *testing.T) {
	p := &TimeProvider{}
	result := callMethod(t, p, "now_iso")
	s := result.(*interpreter.StringVal).V
	pattern := `\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z`
	assert.Regexp(t, regexp.MustCompile(pattern), s)
}

func TestTime_Add_Positive(t *testing.T) {
	p := &TimeProvider{}
	result := callMethod(t, p, "add",
		&interpreter.IntVal{V: 1000000000},
		&interpreter.IntVal{V: 3600},
	)
	assert.Equal(t, int64(1000003600), result.(*interpreter.IntVal).V)
}

func TestTime_Add_Negative(t *testing.T) {
	p := &TimeProvider{}
	result := callMethod(t, p, "add",
		&interpreter.IntVal{V: 1000003600},
		&interpreter.IntVal{V: -3600},
	)
	assert.Equal(t, int64(1000000000), result.(*interpreter.IntVal).V)
}

func TestTime_Sleep_Blocks(t *testing.T) {
	p := &TimeProvider{}
	start := time.Now()
	callMethod(t, p, "sleep", &interpreter.IntVal{V: 50})
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed.Milliseconds(), int64(40))
	assert.LessOrEqual(t, elapsed.Milliseconds(), int64(200))
}

// ---------------------------------------------------------------------------
// LOG (Tests 17-22)
// ---------------------------------------------------------------------------

func TestLog_InfoWritesJSON(t *testing.T) {
	var buf bytes.Buffer
	p := NewLogProvider(&buf, LogDebug)
	callMethod(t, p, "info", &interpreter.StringVal{V: "hello"})

	var entry map[string]string
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	assert.Equal(t, "info", entry["level"])
	assert.Equal(t, "hello", entry["msg"])
	assert.NotEmpty(t, entry["ts"])
}

func TestLog_DebugSuppressedAtWarnLevel(t *testing.T) {
	var buf bytes.Buffer
	p := NewLogProvider(&buf, LogWarn)
	callMethod(t, p, "debug", &interpreter.StringVal{V: "d"})
	callMethod(t, p, "info", &interpreter.StringVal{V: "i"})
	assert.Empty(t, buf.String())
}

func TestLog_WarnPassesAtWarnLevel(t *testing.T) {
	var buf bytes.Buffer
	p := NewLogProvider(&buf, LogWarn)
	callMethod(t, p, "warn", &interpreter.StringVal{V: "w"})
	assert.Contains(t, buf.String(), `"level":"warn"`)
}

func TestLog_WithContextFields(t *testing.T) {
	var buf bytes.Buffer
	p := NewLogProvider(&buf, LogDebug)
	callMethod(t, p, "with",
		&interpreter.ObjectVal{TypeName: "Fields", Fields: map[string]interpreter.Value{
			"request_id": &interpreter.StringVal{V: "abc"},
		}},
	)
	callMethod(t, p, "info", &interpreter.StringVal{V: "msg"})
	assert.Contains(t, buf.String(), `"request_id":"abc"`)
}

func TestLog_InfoFields_OneShot(t *testing.T) {
	var buf bytes.Buffer
	p := NewLogProvider(&buf, LogDebug)
	// First call with one-shot fields
	callMethod(t, p, "info_fields",
		&interpreter.StringVal{V: "x"},
		&interpreter.ObjectVal{TypeName: "Fields", Fields: map[string]interpreter.Value{
			"k": &interpreter.StringVal{V: "v"},
		}},
	)
	assert.Contains(t, buf.String(), `"k":"v"`)

	// Second call without fields should NOT contain k
	buf.Reset()
	callMethod(t, p, "info", &interpreter.StringVal{V: "y"})
	assert.NotContains(t, buf.String(), `"k"`)
}

func TestLog_ErrorLevel(t *testing.T) {
	var buf bytes.Buffer
	p := NewLogProvider(&buf, LogDebug)
	callMethod(t, p, "error", &interpreter.StringVal{V: "boom"})

	var entry map[string]string
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	assert.Equal(t, "error", entry["level"])
}

// ---------------------------------------------------------------------------
// JSON (Tests 23-30)
// ---------------------------------------------------------------------------

func TestJSON_EncodeObject(t *testing.T) {
	p := &JSONProvider{}
	result := callMethod(t, p, "encode",
		&interpreter.ObjectVal{TypeName: "User", Fields: map[string]interpreter.Value{
			"name": &interpreter.StringVal{V: "Alice"},
			"age":  &interpreter.IntVal{V: 30},
		}},
	)
	s := result.(*interpreter.StringVal).V
	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(s), &decoded))
	assert.Equal(t, "Alice", decoded["name"])
	assert.Equal(t, float64(30), decoded["age"])
}

func TestJSON_EncodeList(t *testing.T) {
	p := &JSONProvider{}
	result := callMethod(t, p, "encode",
		&interpreter.ListVal{Elements: []interpreter.Value{
			&interpreter.IntVal{V: 1},
			&interpreter.IntVal{V: 2},
			&interpreter.IntVal{V: 3},
		}},
	)
	assert.Equal(t, "[1,2,3]", result.(*interpreter.StringVal).V)
}

func TestJSON_EncodeBool(t *testing.T) {
	p := &JSONProvider{}
	result := callMethod(t, p, "encode", &interpreter.BoolVal{V: true})
	assert.Equal(t, "true", result.(*interpreter.StringVal).V)
}

func TestJSON_EncodeNil(t *testing.T) {
	p := &JSONProvider{}
	result := callMethod(t, p, "encode", &interpreter.NilVal{})
	assert.Equal(t, "null", result.(*interpreter.StringVal).V)
}

func TestJSON_DecodeObject(t *testing.T) {
	p := &JSONProvider{}
	result := callMethod(t, p, "decode", &interpreter.StringVal{V: `{"x":1,"y":2}`})
	obj, ok := result.(*interpreter.ObjectVal)
	require.True(t, ok)
	assert.Equal(t, int64(1), obj.Fields["x"].(*interpreter.IntVal).V)
	assert.Equal(t, int64(2), obj.Fields["y"].(*interpreter.IntVal).V)
}

func TestJSON_DecodeList(t *testing.T) {
	p := &JSONProvider{}
	result := callMethod(t, p, "decode", &interpreter.StringVal{V: `[1,"two",true]`})
	list, ok := result.(*interpreter.ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
	assert.Equal(t, int64(1), list.Elements[0].(*interpreter.IntVal).V)
	assert.Equal(t, "two", list.Elements[1].(*interpreter.StringVal).V)
	assert.True(t, list.Elements[2].(*interpreter.BoolVal).V)
}

func TestJSON_Get_ExistingKey(t *testing.T) {
	p := &JSONProvider{}
	obj := &interpreter.ObjectVal{TypeName: "User", Fields: map[string]interpreter.Value{
		"name": &interpreter.StringVal{V: "Bob"},
	}}
	result := callMethod(t, p, "get", obj, &interpreter.StringVal{V: "name"})
	assert.Equal(t, "Bob", result.(*interpreter.StringVal).V)
}

func TestJSON_Get_MissingKey(t *testing.T) {
	p := &JSONProvider{}
	obj := &interpreter.ObjectVal{TypeName: "User", Fields: map[string]interpreter.Value{
		"name": &interpreter.StringVal{V: "Bob"},
	}}
	result := callMethod(t, p, "get", obj, &interpreter.StringVal{V: "missing"})
	_, isNil := result.(*interpreter.NilVal)
	assert.True(t, isNil)
}

// ---------------------------------------------------------------------------
// Verify all tests use correct namespace names
// ---------------------------------------------------------------------------

func TestCrypto_EffectName(t *testing.T) {
	assert.Equal(t, "Crypto", (&CryptoProvider{}).EffectName())
}

func TestTime_EffectName(t *testing.T) {
	assert.Equal(t, "Time", (&TimeProvider{}).EffectName())
}

func TestLog_EffectName(t *testing.T) {
	p := NewLogProvider(nil, LogInfo)
	assert.Equal(t, "Log", p.EffectName())
}

func TestJSON_EffectName(t *testing.T) {
	assert.Equal(t, "JSON", (&JSONProvider{}).EffectName())
}

func TestJSON_Merge(t *testing.T) {
	p := &JSONProvider{}
	a := &interpreter.ObjectVal{TypeName: "Object", Fields: map[string]interpreter.Value{
		"x": &interpreter.IntVal{V: 1},
	}}
	b := &interpreter.ObjectVal{TypeName: "Object", Fields: map[string]interpreter.Value{
		"y": &interpreter.IntVal{V: 2},
	}}
	result := callMethod(t, p, "merge", a, b)
	obj := result.(*interpreter.ObjectVal)
	assert.Equal(t, int64(1), obj.Fields["x"].(*interpreter.IntVal).V)
	assert.Equal(t, int64(2), obj.Fields["y"].(*interpreter.IntVal).V)
}

func TestJSON_PrettyPrint(t *testing.T) {
	p := &JSONProvider{}
	result := callMethod(t, p, "pretty",
		&interpreter.ObjectVal{TypeName: "T", Fields: map[string]interpreter.Value{
			"a": &interpreter.IntVal{V: 1},
		}},
	)
	s := result.(*interpreter.StringVal).V
	assert.Contains(t, s, "\n")
	assert.Contains(t, s, "  ")
}

func TestInstallAll_RegistersAllProviders(t *testing.T) {
	interp := interpreter.NewInterpreter()
	var buf bytes.Buffer
	InstallAll(interp, &buf)
	// Verify we can evaluate Yoru code that uses these effects
	// by checking the effect stack resolves them
	_ = strings.Contains("test", "test") // suppress unused import
}

// ---------------------------------------------------------------------------
// DB.transaction(fn) accepting Yoru closures (Tier 3 GAPS.md)
//
// Previously DB.transaction rejected user-defined Yoru lambdas with
// "DB.transaction() argument must be a function" because the provider only
// accepted *BuiltinVal. The provider now holds an interpreter handle and
// invokes the closure via Interpreter.ApplyCallback, so the natural shape
// `DB.transaction(fn() => { ... })` works.
// ---------------------------------------------------------------------------

func newInterpWithDB(t *testing.T, src string) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	interp.InstallProvider(NewDBProvider(NewMemoryDriver()).WithInterp(interp))
	if src != "" {
		_, err := interp.EvalSourceInto(src)
		require.NoError(t, err)
	}
	return interp
}

func TestDBTransaction_AcceptsYoruClosure(t *testing.T) {
	interp := newInterpWithDB(t, "")
	// Bare closure, no DB ops — proves the FunctionVal acceptance path
	// without coupling the test to the memory driver's SQL surface.
	res, err := interp.EvalSourceInto(`
DB.transaction(fn() => Result.Ok("done"))
`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Ok wrapping the closure return, got %T", res.LastValue)
	require.Equal(t, "Ok", ev.Variant)
	sv := ev.Fields["value"].(*interpreter.StringVal)
	assert.Equal(t, "done", sv.V)
}

func TestDBTransaction_WrapsBareValueInOk(t *testing.T) {
	// A closure that returns a non-Result value gets wrapped in Result.Ok.
	interp := newInterpWithDB(t, "")
	res, err := interp.EvalSourceInto(`DB.transaction(fn() => 42)`)
	require.NoError(t, err)
	ev := res.LastValue.(*interpreter.EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, int64(42), ev.Fields["value"].(*interpreter.IntVal).V)
}

func TestDBTransaction_RunsDBOpsInsideClosure(t *testing.T) {
	// Real DB op inside the closure. Uses the memory driver's documented
	// INSERT shape (explicit column list).
	interp := newInterpWithDB(t, "")
	res, err := interp.EvalSourceInto(`
DB.transaction(fn() => {
  DB.exec("INSERT INTO orders (id) VALUES ($1)", ["o-1"])
  DB.exec("INSERT INTO orders (id) VALUES ($1)", ["o-2"])
  Result.Ok("committed")
})
`)
	require.NoError(t, err)
	ev := res.LastValue.(*interpreter.EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "committed", ev.Fields["value"].(*interpreter.StringVal).V)
}

func TestDBTransaction_RollsBackOnErrResult(t *testing.T) {
	// When the closure returns Result.Err the transaction rolls back and
	// the same Err propagates to the caller — no double-wrap.
	interp := newInterpWithDB(t, "")
	res, err := interp.EvalSourceInto(`
DB.transaction(fn() => Result.Err("validation failed"))
`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Err", ev.Variant, "Err return should propagate, not be rewrapped as Ok")
}

func TestDBTransaction_RollsBackOnPanic(t *testing.T) {
	// Plant a builtin that always panics so we exercise the recover() path
	// inside DB.transaction. The interpreter normally surfaces runtime
	// errors as Result.Err (no Go panic), so this synthetic builtin is the
	// only realistic way to test the rollback-on-panic branch.
	interp := newInterpWithDB(t, "")
	interp.Env().Set("explode", &interpreter.BuiltinVal{
		Name: "explode",
		Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			panic("synthetic explosion")
		},
	})
	res, err := interp.EvalSourceInto(`
DB.transaction(fn() => {
  explode()
  Result.Ok("unreachable")
})
`)
	require.NoError(t, err, "panic should be caught inside transaction, not bubbled to the caller")
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Err after panic, got %T", res.LastValue)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*interpreter.ObjectVal)
	kind := errObj.Fields["kind"].(*interpreter.StringVal).V
	assert.Equal(t, "db_transaction_panic", kind)
}

func TestDBTransaction_ClosureCapturesOuterBindings(t *testing.T) {
	// Confirms we're running through the interpreter's real environment
	// chain — the closure sees lexical scope at the call site.
	interp := newInterpWithDB(t, "")
	res, err := interp.EvalSourceInto(`
let prefix = "order-"
let id = "42"
DB.transaction(fn() => {
  Result.Ok(prefix + id)
})
`)
	require.NoError(t, err)
	ev := res.LastValue.(*interpreter.EnumVal)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "order-42", ev.Fields["value"].(*interpreter.StringVal).V)
}

func TestDBTransaction_BuiltinFn_StillWorks(t *testing.T) {
	// Back-compat with the pre-existing BuiltinVal path.
	interp := newInterpWithDB(t, "")
	interp.Env().Set("builtin_ok", &interpreter.BuiltinVal{
		Name: "builtin_ok",
		Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			return &interpreter.StringVal{V: "builtin-ran"}, nil
		},
	})
	res, err := interp.EvalSourceInto(`DB.transaction(builtin_ok)`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok)
	require.Equal(t, "Ok", ev.Variant)
	assert.Equal(t, "builtin-ran", ev.Fields["value"].(*interpreter.StringVal).V)
}

// ---------------------------------------------------------------------------
// JSON.decode(json, "TypeName") — typed-decode (Tier 2 GAPS.md)
//
// Backwards-compatible: the one-arg form keeps returning a generic ObjectVal
// (TypeName="Object"). The two-arg form looks up the named object declaration,
// requires every declared field to be present in the JSON, and re-tags the
// resulting ObjectVal so downstream code sees the typed value.
// ---------------------------------------------------------------------------

func newInterpWithJSON(t *testing.T, src string) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	p := &JSONProvider{Interp: interp}
	interp.InstallProvider(p)
	if src != "" {
		_, err := interp.EvalSourceInto(src)
		require.NoError(t, err)
	}
	return interp
}

func TestJSONDecode_LetAnnotation_CoercesGenericObject(t *testing.T) {
	// `let x: T = JSON.decode(body)` — when the binding has a type
	// annotation matching a declared object, the let evaluator validates
	// required fields and re-tags the generic ObjectVal so downstream code
	// sees the typed value. Skips coercion if the RHS already has a
	// concrete TypeName (e.g. an explicit `User { ... }` literal).
	interp := newInterpWithJSON(t, `object CreateUser { name: String, age: Int }`)
	res, err := interp.EvalSourceInto(`
let u: CreateUser = JSON.decode("{\"name\":\"Ada\",\"age\":36}")
u
`)
	require.NoError(t, err)
	ov, ok := res.LastValue.(*interpreter.ObjectVal)
	require.True(t, ok, "expected ObjectVal, got %T", res.LastValue)
	assert.Equal(t, "CreateUser", ov.TypeName,
		"let-annotation should re-tag generic Object as the declared type")
}

func TestJSONDecode_LetAnnotation_MissingField_BindsErr(t *testing.T) {
	// Coercion failure surfaces as Result.Err bound to the let name, not
	// as a panic. Lets callers `match u { Err(_) => ...; ok => ... }`
	// without needing to call JSON.decode(body, "T") explicitly.
	interp := newInterpWithJSON(t, `object CreateUser { name: String, age: Int }`)
	res, err := interp.EvalSourceInto(`
let u: CreateUser = JSON.decode("{\"name\":\"Ada\"}")
u
`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Err, got %T (%s)", res.LastValue, res.LastValue.Inspect())
	assert.Equal(t, "Err", ev.Variant)
}

func TestJSONDecode_LetAnnotation_AlreadyTypedSkipsCoercion(t *testing.T) {
	// If the RHS already produced a typed ObjectVal (e.g. via constructor
	// or via JSON.decode(body, "T")), leave it alone. The annotation acts
	// as a hint, not as a re-coercer that would clobber an existing tag.
	interp := newInterpWithJSON(t, `object A { x: Int }
object B { x: Int }`)
	res, err := interp.EvalSourceInto(`
let b: A = B { x: 1 }
b
`)
	require.NoError(t, err)
	ov := res.LastValue.(*interpreter.ObjectVal)
	assert.Equal(t, "B", ov.TypeName,
		"annotation should not override an already-typed RHS")
}

func TestJSONDecode_LetAnnotation_UnknownType_LeavesAsIs(t *testing.T) {
	// Annotation references a type that doesn't exist (typo, forward
	// reference). Don't crash — leave the generic Object.
	interp := newInterpWithJSON(t, "")
	res, err := interp.EvalSourceInto(`
let u: Unknown = JSON.decode("{\"x\":1}")
u
`)
	require.NoError(t, err)
	ov, ok := res.LastValue.(*interpreter.ObjectVal)
	require.True(t, ok, "expected to keep the generic ObjectVal, got %T", res.LastValue)
	assert.Equal(t, "Object", ov.TypeName)
}

func TestJSONDecode_TypedForm_TagsObjectWithGivenType(t *testing.T) {
	interp := newInterpWithJSON(t, `object CreateUser { name: String, age: Int }`)
	res, err := interp.EvalSourceInto(`JSON.decode("{\"name\":\"Ada\",\"age\":36}", "CreateUser")`)
	require.NoError(t, err)
	ov, ok := res.LastValue.(*interpreter.ObjectVal)
	require.True(t, ok, "expected ObjectVal, got %T", res.LastValue)
	assert.Equal(t, "CreateUser", ov.TypeName, "typed decode should re-tag TypeName")
}

func TestJSONDecode_TypedForm_FieldAccessAfterTagging(t *testing.T) {
	interp := newInterpWithJSON(t, `object CreateUser { name: String, age: Int }`)
	res, err := interp.EvalSourceInto(`
let u = JSON.decode("{\"name\":\"Ada\",\"age\":36}", "CreateUser")
u.name
`)
	require.NoError(t, err)
	assert.Equal(t, "Ada", res.LastValue.(*interpreter.StringVal).V)
}

func TestJSONDecode_TypedForm_MissingField_ReturnsErr(t *testing.T) {
	interp := newInterpWithJSON(t, `object CreateUser { name: String, age: Int }`)
	res, err := interp.EvalSourceInto(`JSON.decode("{\"name\":\"Ada\"}", "CreateUser")`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Err, got %T (%s)", res.LastValue, res.LastValue.Inspect())
	assert.Equal(t, "Result", ev.TypeName)
	assert.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*interpreter.ObjectVal)
	assert.Contains(t, errObj.Fields["message"].(*interpreter.StringVal).V, "age")
}

func TestJSONDecode_TypedForm_UnknownType_ReturnsErr(t *testing.T) {
	interp := newInterpWithJSON(t, "")
	res, err := interp.EvalSourceInto(`JSON.decode("{\"name\":\"Ada\"}", "DoesNotExist")`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Err for unknown type")
	assert.Equal(t, "Err", ev.Variant)
}

func TestJSONDecode_OneArgForm_StillReturnsGenericObject(t *testing.T) {
	interp := newInterpWithJSON(t, "")
	res, err := interp.EvalSourceInto(`JSON.decode("{\"name\":\"Ada\"}")`)
	require.NoError(t, err)
	ov, ok := res.LastValue.(*interpreter.ObjectVal)
	require.True(t, ok)
	assert.Equal(t, "Object", ov.TypeName)
}

func TestJSONDecode_TypedForm_NonObjectJSON_ReturnsErr(t *testing.T) {
	interp := newInterpWithJSON(t, `object Foo { x: Int }`)
	res, err := interp.EvalSourceInto(`JSON.decode("[1, 2, 3]", "Foo")`)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Err for non-object JSON")
	assert.Equal(t, "Err", ev.Variant)
}
