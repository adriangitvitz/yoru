package stdlib

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Tier G — HTTP Effect Provider
//
// HTTP.get / HTTP.post return a Response object with status, headers, and
// body. Errors (timeout, bad URL, connection refused) come back as
// Result.Err so the `??` operator and pattern matching work uniformly.
// ---------------------------------------------------------------------------

func newHTTPInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	interp.InstallProvider(&HTTPProvider{Client: &http.Client{Timeout: 5 * time.Second}})
	return interp
}

func evalRaw(t *testing.T, interp *interpreter.Interpreter, src string) interpreter.Value {
	t.Helper()
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	require.NotNil(t, res)
	return res.LastValue
}

func responseStatus(t *testing.T, v interpreter.Value) int64 {
	t.Helper()
	obj, ok := v.(*interpreter.ObjectVal)
	require.True(t, ok, "expected ObjectVal Response, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Response", obj.TypeName)
	status, ok := obj.Fields["status"].(*interpreter.IntVal)
	require.True(t, ok, "expected status field to be IntVal")
	return status.V
}

func responseBody(t *testing.T, v interpreter.Value) string {
	t.Helper()
	obj, ok := v.(*interpreter.ObjectVal)
	require.True(t, ok)
	body, ok := obj.Fields["body"].(*interpreter.StringVal)
	require.True(t, ok, "expected body to be String")
	return body.V
}

func assertErrResult(t *testing.T, v interpreter.Value, wantKind string) {
	t.Helper()
	ev, ok := v.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result.Err EnumVal, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Result", ev.TypeName)
	require.Equal(t, "Err", ev.Variant)
	if wantKind != "" {
		errObj := ev.Fields["error"].(*interpreter.ObjectVal)
		kind := errObj.Fields["kind"].(*interpreter.StringVal).V
		assert.Equal(t, wantKind, kind)
	}
}

func Test_HTTP_Get_Returns200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"hello":"world"}`))
	}))
	defer srv.Close()

	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.get(url)`)
	assert.Equal(t, int64(200), responseStatus(t, v))
	assert.Equal(t, `{"hello":"world"}`, responseBody(t, v))
}

func Test_HTTP_Get_404_NoError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte("not found"))
	}))
	defer srv.Close()

	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.get(url)`)
	assert.Equal(t, int64(404), responseStatus(t, v))
	assert.Equal(t, "not found", responseBody(t, v))
}

func Test_HTTP_Get_SendsCustomHeaders(t *testing.T) {
	var receivedAuth string
	var receivedX string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAuth = r.Header.Get("Authorization")
		receivedX = r.Header.Get("X-Trace-Id")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.get(url, Map.of("Authorization", "Bearer abc", "X-Trace-Id", "tid-1"))`)
	assert.Equal(t, int64(200), responseStatus(t, v))
	assert.Equal(t, "Bearer abc", receivedAuth)
	assert.Equal(t, "tid-1", receivedX)
}

func Test_HTTP_Post_SendsHeadersAndBody(t *testing.T) {
	var receivedAuth string
	var receivedBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		receivedBody = string(b)
		w.WriteHeader(202)
		_, _ = w.Write([]byte("accepted"))
	}))
	defer srv.Close()

	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.post(url, "payload-text", Map.of("Authorization", "Bearer xyz"))`)
	assert.Equal(t, int64(202), responseStatus(t, v))
	assert.Equal(t, "Bearer xyz", receivedAuth)
	assert.Equal(t, "payload-text", receivedBody)
}

func Test_HTTP_Get_HeadersWrongShapeReturnsErr(t *testing.T) {
	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: "http://example.invalid"})
	v := evalRaw(t, interp, `HTTP.get(url, "not-a-map")`)
	assertErrResult(t, v, "http_bad_args")
}

func Test_HTTP_Post_SendsBody(t *testing.T) {
	var receivedBody string
	var receivedMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		receivedBody = string(b)
		w.WriteHeader(201)
		_, _ = w.Write([]byte("created"))
	}))
	defer srv.Close()

	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.post(url, "payload-text")`)
	assert.Equal(t, int64(201), responseStatus(t, v))
	assert.Equal(t, "POST", receivedMethod)
	assert.Equal(t, "payload-text", receivedBody)
}

func Test_HTTP_Get_HeaderEcho(t *testing.T) {
	// Test that the response carries headers back as a Map.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Custom", "from-server")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.get(url)`)
	obj := v.(*interpreter.ObjectVal)
	headers, ok := obj.Fields["headers"].(*interpreter.MapVal)
	require.True(t, ok, "headers should be a MapVal, got %T", obj.Fields["headers"])
	// Header keys in net/http are canonical; we expose them as-is.
	custom, ok := headers.Entries["X-Custom"]
	require.True(t, ok, "expected X-Custom header in response, got %v", headers.Order)
	assert.Equal(t, "from-server", custom.(*interpreter.StringVal).V)
}

func Test_HTTP_BadURL_ReturnsErrResult(t *testing.T) {
	interp := newHTTPInterp(t)
	v := evalRaw(t, interp, `HTTP.get("not a valid url")`)
	assertErrResult(t, v, "http_request_failed")
}

func Test_HTTP_ConnectionRefused_ReturnsErrResult(t *testing.T) {
	// Pick a port that's almost certainly not listening.
	interp := newHTTPInterp(t)
	v := evalRaw(t, interp, `HTTP.get("http://127.0.0.1:1/nope")`)
	assertErrResult(t, v, "http_request_failed")
}

func Test_HTTP_Timeout_ReturnsErrResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	interp := interpreter.NewInterpreter()
	// 50ms timeout — much shorter than the server's 500ms.
	interp.InstallProvider(&HTTPProvider{Client: &http.Client{Timeout: 50 * time.Millisecond}})
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.get(url)`)
	assertErrResult(t, v, "http_request_failed")
}

func Test_HTTP_Get_MissingArgsErr(t *testing.T) {
	interp := newHTTPInterp(t)
	v := evalRaw(t, interp, `HTTP.get()`)
	assertErrResult(t, v, "http_bad_args")
}

func Test_HTTP_NonStringURL_ReturnsErr(t *testing.T) {
	interp := newHTTPInterp(t)
	v := evalRaw(t, interp, `HTTP.get(42)`)
	assertErrResult(t, v, "http_bad_args")
}

func Test_HTTP_Post_DefaultsToEmptyBody(t *testing.T) {
	// Calling POST with only a URL should still work (empty body).
	var receivedBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		receivedBody = string(b)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	interp := newHTTPInterp(t)
	interp.Env().Set("url", &interpreter.StringVal{V: srv.URL})

	v := evalRaw(t, interp, `HTTP.post(url, "")`)
	assert.Equal(t, int64(200), responseStatus(t, v))
	assert.Equal(t, "", strings.TrimSpace(receivedBody))
}
