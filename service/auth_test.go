package service

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func loadAuthInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	authSrc, err := os.ReadFile("auth.yr")
	require.NoError(t, err, "auth.yr must exist in service/")

	l := lexer.New(string(authSrc))
	p := parser.New(l)
	prog := p.ParseProgram()
	require.Empty(t, p.Errors(), "parse errors in auth.yr: %v", p.Errors())

	interp := interpreter.NewInterpreter()
	stdlib.InstallAll(interp, &bytes.Buffer{})
	_, err = interp.EvalProgram(prog)
	require.NoError(t, err)
	return interp
}

func callYoruFn(t *testing.T, interp *interpreter.Interpreter, fnName string, args map[string]interpreter.Value) interpreter.Value {
	t.Helper()
	fnVal, ok := interp.Env().Get(fnName)
	require.True(t, ok, "function %s not found", fnName)
	fn, ok := fnVal.(*interpreter.FunctionVal)
	require.True(t, ok, "%s is not a function", fnName)
	result, err := interp.CallFunctionWithValues(fn, args)
	require.NoError(t, err)
	return result
}

// ---------------------------------------------------------------------------
// JWT AUTH TESTS (Tests 31-39)
// ---------------------------------------------------------------------------

func TestJWT_Sign_ThreeParts(t *testing.T) {
	interp := loadAuthInterp(t)
	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "u1"},
		"email":       &interpreter.StringVal{V: "test@example.com"},
		"role":        &interpreter.StringVal{V: "admin"},
		"secret":      &interpreter.StringVal{V: "test-secret"},
		"ttl_seconds": &interpreter.IntVal{V: 3600},
	})
	s := token.(*interpreter.StringVal).V
	parts := strings.Split(s, ".")
	assert.Len(t, parts, 3, "JWT must have exactly 3 parts separated by dots")
}

func TestJWT_Sign_HeaderDecodesCorrectly(t *testing.T) {
	interp := loadAuthInterp(t)
	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "u1"},
		"email":       &interpreter.StringVal{V: "test@example.com"},
		"role":        &interpreter.StringVal{V: "admin"},
		"secret":      &interpreter.StringVal{V: "test-secret"},
		"ttl_seconds": &interpreter.IntVal{V: 3600},
	})
	s := token.(*interpreter.StringVal).V
	parts := strings.Split(s, ".")

	// Decode header using Crypto.base64url_decode through the interpreter
	cryptoProvider := &stdlib.CryptoProvider{}
	decodeFn := cryptoProvider.Methods()["base64url_decode"].(*interpreter.BuiltinVal)
	decoded, err := decodeFn.Fn([]interpreter.Value{&interpreter.StringVal{V: parts[0]}})
	require.NoError(t, err)
	headerJSON := decoded.(*interpreter.StringVal).V

	// Parse header JSON
	jsonProvider := &stdlib.JSONProvider{}
	decodJSONFn := jsonProvider.Methods()["decode"].(*interpreter.BuiltinVal)
	headerVal, err := decodJSONFn.Fn([]interpreter.Value{&interpreter.StringVal{V: headerJSON}})
	require.NoError(t, err)
	headerObj := headerVal.(*interpreter.ObjectVal)
	assert.Equal(t, "HS256", headerObj.Fields["alg"].(*interpreter.StringVal).V)
	assert.Equal(t, "JWT", headerObj.Fields["typ"].(*interpreter.StringVal).V)
}

func TestJWT_Sign_PayloadHasClaims(t *testing.T) {
	interp := loadAuthInterp(t)
	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "u1"},
		"email":       &interpreter.StringVal{V: "test@example.com"},
		"role":        &interpreter.StringVal{V: "admin"},
		"secret":      &interpreter.StringVal{V: "test-secret"},
		"ttl_seconds": &interpreter.IntVal{V: 3600},
	})
	s := token.(*interpreter.StringVal).V
	parts := strings.Split(s, ".")

	// Decode payload
	cryptoProvider := &stdlib.CryptoProvider{}
	decodeFn := cryptoProvider.Methods()["base64url_decode"].(*interpreter.BuiltinVal)
	decoded, err := decodeFn.Fn([]interpreter.Value{&interpreter.StringVal{V: parts[1]}})
	require.NoError(t, err)

	jsonProvider := &stdlib.JSONProvider{}
	decodeJSONFn := jsonProvider.Methods()["decode"].(*interpreter.BuiltinVal)
	payloadVal, err := decodeJSONFn.Fn([]interpreter.Value{decoded})
	require.NoError(t, err)
	payloadObj := payloadVal.(*interpreter.ObjectVal)

	assert.Equal(t, "u1", payloadObj.Fields["sub"].(*interpreter.StringVal).V)
	assert.Equal(t, "test@example.com", payloadObj.Fields["email"].(*interpreter.StringVal).V)
	assert.Equal(t, "admin", payloadObj.Fields["role"].(*interpreter.StringVal).V)
	assert.NotNil(t, payloadObj.Fields["exp"])
	assert.NotNil(t, payloadObj.Fields["iat"])
}

func TestJWT_Verify_ValidToken(t *testing.T) {
	interp := loadAuthInterp(t)
	secret := "test-secret-valid"

	// Sign
	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "u1"},
		"email":       &interpreter.StringVal{V: "a@b.com"},
		"role":        &interpreter.StringVal{V: "user"},
		"secret":      &interpreter.StringVal{V: secret},
		"ttl_seconds": &interpreter.IntVal{V: 3600},
	})

	// Verify
	result := callYoruFn(t, interp, "jwt_verify", map[string]interpreter.Value{
		"token":  token,
		"secret": &interpreter.StringVal{V: secret},
	})

	ev, ok := result.(*interpreter.EnumVal)
	require.True(t, ok, "jwt_verify should return Option enum, got %T", result)
	assert.Equal(t, "Option", ev.TypeName)
	assert.Equal(t, "Some", ev.Variant)
}

func TestJWT_Verify_WrongSecret(t *testing.T) {
	interp := loadAuthInterp(t)

	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "u1"},
		"email":       &interpreter.StringVal{V: "a@b.com"},
		"role":        &interpreter.StringVal{V: "user"},
		"secret":      &interpreter.StringVal{V: "secret1"},
		"ttl_seconds": &interpreter.IntVal{V: 3600},
	})

	result := callYoruFn(t, interp, "jwt_verify", map[string]interpreter.Value{
		"token":  token,
		"secret": &interpreter.StringVal{V: "secret2"},
	})

	ev, ok := result.(*interpreter.EnumVal)
	require.True(t, ok)
	assert.Equal(t, "None", ev.Variant)
}

func TestJWT_Verify_TamperedPayload(t *testing.T) {
	interp := loadAuthInterp(t)
	secret := "tamper-test"

	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "u1"},
		"email":       &interpreter.StringVal{V: "a@b.com"},
		"role":        &interpreter.StringVal{V: "user"},
		"secret":      &interpreter.StringVal{V: secret},
		"ttl_seconds": &interpreter.IntVal{V: 3600},
	})

	// Tamper with the payload (change one char)
	s := token.(*interpreter.StringVal).V
	parts := strings.Split(s, ".")
	if len(parts[1]) > 0 {
		runes := []rune(parts[1])
		runes[0] = 'X'
		parts[1] = string(runes)
	}
	tampered := strings.Join(parts, ".")

	result := callYoruFn(t, interp, "jwt_verify", map[string]interpreter.Value{
		"token":  &interpreter.StringVal{V: tampered},
		"secret": &interpreter.StringVal{V: secret},
	})

	ev, ok := result.(*interpreter.EnumVal)
	require.True(t, ok)
	assert.Equal(t, "None", ev.Variant)
}

func TestJWT_Verify_ExpiredToken(t *testing.T) {
	interp := loadAuthInterp(t)

	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "u1"},
		"email":       &interpreter.StringVal{V: "a@b.com"},
		"role":        &interpreter.StringVal{V: "user"},
		"secret":      &interpreter.StringVal{V: "exp-test"},
		"ttl_seconds": &interpreter.IntVal{V: -1},
	})

	result := callYoruFn(t, interp, "jwt_verify", map[string]interpreter.Value{
		"token":  token,
		"secret": &interpreter.StringVal{V: "exp-test"},
	})

	ev, ok := result.(*interpreter.EnumVal)
	require.True(t, ok)
	assert.Equal(t, "None", ev.Variant)
}

func TestJWT_Verify_ClaimsAccessible(t *testing.T) {
	interp := loadAuthInterp(t)
	secret := "claims-test"

	token := callYoruFn(t, interp, "jwt_make", map[string]interpreter.Value{
		"sub":         &interpreter.StringVal{V: "user123"},
		"email":       &interpreter.StringVal{V: "user@test.com"},
		"role":        &interpreter.StringVal{V: "admin"},
		"secret":      &interpreter.StringVal{V: secret},
		"ttl_seconds": &interpreter.IntVal{V: 3600},
	})

	result := callYoruFn(t, interp, "jwt_verify", map[string]interpreter.Value{
		"token":  token,
		"secret": &interpreter.StringVal{V: secret},
	})

	ev := result.(*interpreter.EnumVal)
	require.Equal(t, "Some", ev.Variant)

	claims := ev.Fields["value"].(*interpreter.ObjectVal)
	assert.Equal(t, "user123", claims.Fields["sub"].(*interpreter.StringVal).V)
	assert.Equal(t, "user@test.com", claims.Fields["email"].(*interpreter.StringVal).V)
	assert.Equal(t, "admin", claims.Fields["role"].(*interpreter.StringVal).V)
}

func TestJWT_UsesConstantTimeEq(t *testing.T) {
	authSrc, err := os.ReadFile("auth.yr")
	require.NoError(t, err)
	assert.Contains(t, string(authSrc), "constant_time_eq",
		"auth.yr MUST use constant_time_eq for signature comparison (security requirement)")
}
