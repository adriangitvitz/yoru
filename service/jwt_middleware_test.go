package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func signTokenForTest(t *testing.T, secret string, claims map[string]any) string {
	t.Helper()
	header := map[string]string{"alg": "HS256", "typ": "JWT"}
	hJSON, _ := json.Marshal(header)
	pJSON, _ := json.Marshal(claims)
	h := base64.RawURLEncoding.EncodeToString(hJSON)
	p := base64.RawURLEncoding.EncodeToString(pJSON)
	signingInput := h + "." + p
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signingInput))
	hexSig := hex.EncodeToString(mac.Sum(nil))
	sig := base64.RawURLEncoding.EncodeToString([]byte(hexSig))
	return signingInput + "." + sig
}

func TestJWT_Verify_ValidToken_Passes_StampsClaims(t *testing.T) {
	secret := "test-secret"
	token := signTokenForTest(t, secret, map[string]any{
		"sub":   "u-42",
		"email": "ada@example.com",
		"role":  "admin",
		"exp":   time.Now().Unix() + 3600,
		"iat":   time.Now().Unix(),
	})

	src := `
fn me(req: Request) -> Response {
  let claims = req.context.get("jwt_claims") ?? "missing"
  ok(claims)
}
service Api {
  middleware: [JWT.verify("test-secret")]
  GET "/me" -> me
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), `"sub":"u-42"`)
	assert.Contains(t, string(body), `"role":"admin"`)
}

func TestJWT_Verify_MissingHeader_Returns401(t *testing.T) {
	src := `
fn me(req: Request) -> Response { ok("hi") }
service Api {
  middleware: [JWT.verify("s")]
  GET "/me" -> me
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/me")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 401, resp.StatusCode)
}

func TestJWT_Verify_BadSignature_Returns401(t *testing.T) {
	token := signTokenForTest(t, "wrong-secret", map[string]any{
		"sub": "u-1", "email": "x", "role": "y",
		"exp": time.Now().Unix() + 3600, "iat": time.Now().Unix(),
	})
	src := `
fn me(req: Request) -> Response { ok("hi") }
service Api {
  middleware: [JWT.verify("real-secret")]
  GET "/me" -> me
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 401, resp.StatusCode)
}

func TestJWT_Verify_ExpiredToken_Returns401(t *testing.T) {
	secret := "s"
	token := signTokenForTest(t, secret, map[string]any{
		"sub": "u-1", "email": "x", "role": "y",
		"exp": time.Now().Unix() - 60,
		"iat": time.Now().Unix() - 3600,
	})
	src := `
fn me(req: Request) -> Response { ok("hi") }
service Api {
  middleware: [JWT.verify("s")]
  GET "/me" -> me
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 401, resp.StatusCode)
}

func TestJWT_Verify_MalformedToken_Returns401(t *testing.T) {
	src := `
fn me(req: Request) -> Response { ok("hi") }
service Api {
  middleware: [JWT.verify("s")]
  GET "/me" -> me
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/me", nil)
	req.Header.Set("Authorization", "Bearer not-a-valid-token")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 401, resp.StatusCode)
}

func TestJWT_Verify_NonBearerPrefix_Returns401(t *testing.T) {
	src := `
fn me(req: Request) -> Response { ok("hi") }
service Api {
  middleware: [JWT.verify("s")]
  GET "/me" -> me
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/me", nil)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 401, resp.StatusCode)
}

func TestJWT_Verify_NoArg_FailsClosed(t *testing.T) {
	src := `
fn me(req: Request) -> Response { ok("hi") }
service Api {
  middleware: [JWT.verify]
  GET "/me" -> me
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/me")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 401, resp.StatusCode)
}

func TestJWT_Verify_ClaimsAccessibleByName(t *testing.T) {
	secret := "s"
	token := signTokenForTest(t, secret, map[string]any{
		"sub": "u-99", "email": "x", "role": "y",
		"exp": time.Now().Unix() + 3600, "iat": time.Now().Unix(),
	})
	src := `
fn whoami(req: Request) -> Response {
  let claims = req.context.get("jwt_claims") ?? Map.new()
  ok(claims.get("sub") ?? "anon")
}
service Api {
  middleware: [JWT.verify("s")]
  GET "/me" -> whoami
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), "u-99")
}

func TestJWT_Verify_TestHelperRoundTrips(t *testing.T) {
	secret := "k"
	token := signTokenForTest(t, secret, map[string]any{
		"sub": "x", "email": "x", "role": "x",
		"exp": time.Now().Unix() + 60, "iat": time.Now().Unix(),
	})
	claims, ok := jwtVerifyForTest(t, token, secret)
	require.True(t, ok, "round-trip should verify")
	assert.Equal(t, "x", claims["sub"])
}

func jwtVerifyForTest(t *testing.T, token, secret string) (map[string]any, bool) {
	t.Helper()
	claims, ok := verifyJWT(token, secret)
	if !ok || claims == nil {
		return nil, false
	}
	out := make(map[string]any)
	for k, v := range claims.Fields {
		if s, ok := v.(*interpreter.StringVal); ok {
			out[k] = s.V
		}
	}
	return out, true
}
