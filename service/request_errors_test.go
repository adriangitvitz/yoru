package service

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const orderSvc = `
fn get_order(req: Request, id: String) -> Response { ok(id) }
fn create_order(req: Request, body: Object) -> Response { created(body) }
fn ping(req: Request) -> Response { ok("pong") }
service OrderAPI {
  GET  "/orders/:id" -> get_order
  POST "/orders"     -> create_order
  POST "/ping"       -> ping
  transport: .http(port: 8080)
}
`

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(b)
}

func TestServer_WrongMethod_Is405WithAllow(t *testing.T) {
	ts, _ := makeTestServer(t, orderSvc)
	req, _ := http.NewRequest("DELETE", ts.URL+"/orders/7", nil)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	assert.Equal(t, 405, resp.StatusCode)
	assert.Equal(t, "GET", resp.Header.Get("Allow"))
	assert.Equal(t, `{"error":"method not allowed"}`, readAll(t, resp))
}

func TestServer_MalformedJSONBody_Is400(t *testing.T) {
	ts, _ := makeTestServer(t, orderSvc)
	resp, err := http.Post(ts.URL+"/orders", "application/json", strings.NewReader(`{bad`))
	require.NoError(t, err)
	assert.Equal(t, 400, resp.StatusCode)
	assert.Equal(t, `{"error":"invalid JSON body"}`, readAll(t, resp))
}

func TestServer_MissingBody_ForBodyHandler_Is400(t *testing.T) {
	ts, _ := makeTestServer(t, orderSvc)
	resp, err := http.Post(ts.URL+"/orders", "application/json", nil)
	require.NoError(t, err)
	assert.Equal(t, 400, resp.StatusCode)
	assert.Equal(t, `{"error":"request body is required"}`, readAll(t, resp))
}

func TestServer_MalformedBody_IgnoredWhenHandlerTakesNoBody(t *testing.T) {
	ts, _ := makeTestServer(t, orderSvc)
	resp, err := http.Post(ts.URL+"/ping", "application/json", strings.NewReader(`{bad`))
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
}

func newServerErr(t *testing.T, src string) error {
	t.Helper()
	interp := evalYoru(t, src)
	var decl *parser.ServiceDecl
	for _, d := range interp.GetServiceDecls() {
		decl = d
	}
	_, err := NewServer(ServiceConfig{Decl: decl, Interp: interp})
	return err
}

func TestServer_UnknownMiddleware_FailsAtStartup(t *testing.T) {
	err := newServerErr(t, "fn h(req: Request) -> Response { ok(1) }\nservice S {\n  middleware: [Lggr]\n  GET \"/\" -> h\n  transport: .http(port: 1)\n}")
	require.Error(t, err)
	assert.Equal(t, "service 'S': unknown middleware 'Lggr' — built-ins are CORS, JWT, Logger, Metrics, RateLimit, Recover, RequestID", err.Error())
}

func TestServer_UnknownMiddlewareMethod_FailsAtStartup(t *testing.T) {
	err := newServerErr(t, "fn h(req: Request) -> Response { ok(1) }\nservice S {\n  middleware: [CORS.allow(\"x\")]\n  GET \"/\" -> h\n  transport: .http(port: 1)\n}")
	require.Error(t, err)
	assert.Equal(t, "service 'S': middleware CORS.allow: unknown form — use CORS, CORS.allow_origin(String) or CORS.allow_origins([String])", err.Error())
}

func TestServer_JWTVerify_EmptySecret_FailsAtStartup(t *testing.T) {
	err := newServerErr(t, "fn h(req: Request) -> Response { ok(1) }\nservice S {\n  middleware: [JWT.verify(env(\"YORU_TEST_SURELY_UNSET\") ?? \"\")]\n  GET \"/\" -> h\n  transport: .http(port: 1)\n}")
	require.Error(t, err)
	assert.Equal(t, "service 'S': middleware JWT.verify needs a non-empty String secret", err.Error())
}

func TestServer_RateLimit_NonPositive_FailsAtStartup(t *testing.T) {
	err := newServerErr(t, "fn h(req: Request) -> Response { ok(1) }\nservice S {\n  middleware: [RateLimit.rps(0)]\n  GET \"/\" -> h\n  transport: .http(port: 1)\n}")
	require.Error(t, err)
	assert.Equal(t, "service 'S': middleware RateLimit.rps needs a positive Int, got 0", err.Error())
}

func TestServer_RateLimit_UnknownForm_FailsAtStartup(t *testing.T) {
	err := newServerErr(t, "fn h(req: Request) -> Response { ok(1) }\nservice S {\n  middleware: [RateLimit.per_key(5)]\n  GET \"/\" -> h\n  transport: .http(port: 1)\n}")
	require.Error(t, err)
	assert.Equal(t, "service 'S': middleware RateLimit.per_key: unknown form — use RateLimit.rps(Int) or RateLimit.per_ip(Int)", err.Error())
}

func TestServer_OkOfFailedQuery_Is500WithKindOnly(t *testing.T) {
	ts, _ := makeTestServer(t, "fn rows(req: Request) -> Response { ok(Err(Error { kind: \"db_query_failed\", message: \"relation nope does not exist\" })) }\nservice S {\n  GET \"/rows\" -> rows\n  transport: .http(port: 8080)\n}")
	resp, err := http.Get(ts.URL + "/rows")
	require.NoError(t, err)
	assert.Equal(t, 500, resp.StatusCode)
	assert.Equal(t, `{"error":"db_query_failed"}`, readAll(t, resp))
}
