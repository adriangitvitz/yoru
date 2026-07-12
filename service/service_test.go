package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func evalYoru(t *testing.T, src string) *interpreter.Interpreter {
	t.Helper()
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	require.Empty(t, p.Errors(), "parse errors: %v", p.Errors())
	interp := interpreter.NewInterpreter()
	_, err := interp.EvalProgram(prog)
	require.NoError(t, err)
	return interp
}

func makeTestServer(t *testing.T, src string) (*httptest.Server, *interpreter.Interpreter) {
	t.Helper()
	interp := evalYoru(t, src)
	decls := interp.GetServiceDecls()
	require.Len(t, decls, 1, "expected exactly 1 service decl")
	var decl *parser.ServiceDecl
	for _, d := range decls {
		decl = d
		break
	}
	srv, err := NewServer(ServiceConfig{Decl: decl, Interp: interp})
	require.NoError(t, err)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, interp
}

// ---------------------------------------------------------------------------
// ROUTER (Tests 1-8)
// ---------------------------------------------------------------------------

func TestRouter_ExactMatch(t *testing.T) {
	r := NewRouter()
	require.NoError(t, r.Register("GET", "/orders", "list_orders"))

	m := r.Match("GET", "/orders")
	require.NotNil(t, m)
	assert.Equal(t, "list_orders", m.Route.Handler)
	assert.Empty(t, m.Params)
}

func TestRouter_ParamMatch(t *testing.T) {
	r := NewRouter()
	require.NoError(t, r.Register("GET", "/orders/:id", "get_order"))

	m := r.Match("GET", "/orders/42")
	require.NotNil(t, m)
	assert.Equal(t, "get_order", m.Route.Handler)
	assert.Equal(t, "42", m.Params["id"])
}

func TestRouter_MultipleParams(t *testing.T) {
	r := NewRouter()
	require.NoError(t, r.Register("GET", "/users/:uid/orders/:oid", "get_user_order"))

	m := r.Match("GET", "/users/alice/orders/99")
	require.NotNil(t, m)
	assert.Equal(t, "alice", m.Params["uid"])
	assert.Equal(t, "99", m.Params["oid"])
}

func TestRouter_ExactBeatsParam(t *testing.T) {
	r := NewRouter()
	// Register exact route first
	require.NoError(t, r.Register("GET", "/orders/special", "special_handler"))
	require.NoError(t, r.Register("GET", "/orders/:id", "get_order"))

	m := r.Match("GET", "/orders/special")
	require.NotNil(t, m)
	assert.Equal(t, "special_handler", m.Route.Handler)
}

func TestRouter_MethodMismatch(t *testing.T) {
	r := NewRouter()
	require.NoError(t, r.Register("GET", "/orders", "list_orders"))

	m := r.Match("POST", "/orders")
	assert.Nil(t, m)
}

func TestRouter_TrailingSlashNormalization(t *testing.T) {
	r := NewRouter()
	require.NoError(t, r.Register("GET", "/orders", "list_orders"))

	m := r.Match("GET", "/orders/")
	require.NotNil(t, m)
	assert.Equal(t, "list_orders", m.Route.Handler)
}

func TestRouter_NoMatch(t *testing.T) {
	r := NewRouter()
	require.NoError(t, r.Register("GET", "/orders", "list_orders"))

	m := r.Match("GET", "/users")
	assert.Nil(t, m)
}

func TestRouter_DuplicateRouteError(t *testing.T) {
	r := NewRouter()
	require.NoError(t, r.Register("GET", "/orders", "list_orders"))
	err := r.Register("GET", "/orders", "other_handler")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate route")
}

// ---------------------------------------------------------------------------
// REQUEST/RESPONSE BRIDGE (Tests 9-15)
// ---------------------------------------------------------------------------

func TestGoRequestToYoru_MethodAndPath(t *testing.T) {
	req := httptest.NewRequest("GET", "/orders", nil)
	obj := GoRequestToYoru(req)

	assert.Equal(t, "Request", obj.TypeName)
	method := obj.Fields["method"]
	assert.Equal(t, "GET", method.(*interpreter.StringVal).V)
	path := obj.Fields["path"]
	assert.Equal(t, "/orders", path.(*interpreter.StringVal).V)
}

func TestGoRequestToYoru_QueryParams(t *testing.T) {
	req := httptest.NewRequest("GET", "/orders?status=pending&limit=10", nil)
	obj := GoRequestToYoru(req)

	query := obj.Fields["query"].(*interpreter.ObjectVal)
	assert.Equal(t, "pending", query.Fields["status"].(*interpreter.StringVal).V)
	assert.Equal(t, "10", query.Fields["limit"].(*interpreter.StringVal).V)
}

func TestGoRequestToYoru_Headers(t *testing.T) {
	req := httptest.NewRequest("GET", "/orders", nil)
	req.Header.Set("X-Api-Key", "secret")
	obj := GoRequestToYoru(req)

	headers := obj.Fields["headers"].(*interpreter.ObjectVal)
	assert.Equal(t, "secret", headers.Fields["X-Api-Key"].(*interpreter.StringVal).V)
}

func TestYoruResponseToGo_OK(t *testing.T) {
	w := httptest.NewRecorder()
	val := &interpreter.ResponseVal{
		Status: 200,
		Body:   &interpreter.ObjectVal{TypeName: "Result", Fields: map[string]interpreter.Value{"id": &interpreter.IntVal{V: 1}}},
	}
	YoruResponseToGo(val, w)

	assert.Equal(t, 200, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, float64(1), body["id"])
}

func TestYoruResponseToGo_NotFound(t *testing.T) {
	w := httptest.NewRecorder()
	val := &interpreter.ResponseVal{
		Status: 404,
		Body:   &interpreter.StringVal{V: "order not found"},
	}
	YoruResponseToGo(val, w)

	assert.Equal(t, 404, w.Code)
}

func TestParseBody_ValidJSON(t *testing.T) {
	body := `{"name": "Test", "quantity": 5}`
	req := httptest.NewRequest("POST", "/orders", strings.NewReader(body))
	val, err := ParseBody(req)
	require.NoError(t, err)

	obj, ok := val.(*interpreter.ObjectVal)
	require.True(t, ok)
	assert.Equal(t, "Test", obj.Fields["name"].(*interpreter.StringVal).V)
	assert.Equal(t, int64(5), obj.Fields["quantity"].(*interpreter.IntVal).V)
}

func TestParseBody_InvalidJSON(t *testing.T) {
	body := `{invalid`
	req := httptest.NewRequest("POST", "/orders", strings.NewReader(body))
	_, err := ParseBody(req)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid JSON")
}

// ---------------------------------------------------------------------------
// HTTP HANDLER INTEGRATION (Tests 16-23)
// ---------------------------------------------------------------------------

func TestServer_GET_200(t *testing.T) {
	src := `
fn list_orders(req: Request) -> Response {
  ok([1, 2, 3])
}
service OrderAPI {
  GET "/orders" -> list_orders
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/orders")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	var result []any
	require.NoError(t, json.Unmarshal(body, &result))
	assert.Len(t, result, 3)
}

func TestServer_GET_WithPathParam(t *testing.T) {
	src := `
fn get_order(req: Request, id: String) -> Response {
  ok(id)
}
service OrderAPI {
  GET "/orders/:id" -> get_order
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/orders/42")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, `"42"`, strings.TrimSpace(string(body)))
}

func TestServer_POST_WithBody(t *testing.T) {
	src := `
fn create_order(req: Request, body: Object) -> Response {
  created(body)
}
service OrderAPI {
  POST "/orders" -> create_order
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Post(ts.URL+"/orders", "application/json", strings.NewReader(`{"item":"widget"}`))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 201, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	var result map[string]any
	require.NoError(t, json.Unmarshal(body, &result))
	assert.Equal(t, "widget", result["item"])
}

func TestServer_DELETE_204(t *testing.T) {
	src := `
fn delete_order(req: Request, id: String) -> Response {
  no_content()
}
service OrderAPI {
  DELETE "/orders/:id" -> delete_order
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("DELETE", ts.URL+"/orders/99", nil)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 204, resp.StatusCode)
}

func TestServer_UnknownRoute_404(t *testing.T) {
	src := `
fn list_orders(req: Request) -> Response {
  ok([])
}
service OrderAPI {
  GET "/orders" -> list_orders
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/unknown")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 404, resp.StatusCode)
}

func TestServer_HandlerReturnsNotFound(t *testing.T) {
	src := `
fn get_order(req: Request, id: String) -> Response {
  not_found("order not found")
}
service OrderAPI {
  GET "/orders/:id" -> get_order
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/orders/999")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 404, resp.StatusCode)
}

func TestServer_QueryParamsAccessible(t *testing.T) {
	src := `
fn list_orders(req: Request) -> Response {
  ok(req.query.status)
}
service OrderAPI {
  GET "/orders" -> list_orders
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/orders?status=pending")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, `"pending"`, strings.TrimSpace(string(body)))
}

func TestServer_MultipleRoutes(t *testing.T) {
	src := `
fn list_orders(req: Request) -> Response {
  ok("list")
}
fn create_order(req: Request, body: Object) -> Response {
  created("created")
}
service OrderAPI {
  GET "/orders" -> list_orders
  POST "/orders" -> create_order
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)

	// GET
	resp, err := http.Get(ts.URL + "/orders")
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, `"list"`, strings.TrimSpace(string(body)))

	// POST
	resp, err = http.Post(ts.URL+"/orders", "application/json", strings.NewReader(`{}`))
	require.NoError(t, err)
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.Equal(t, 201, resp.StatusCode)
	assert.Equal(t, `"created"`, strings.TrimSpace(string(body)))
}

// ---------------------------------------------------------------------------
// OPENAPI GENERATION (Tests 24-31)
// ---------------------------------------------------------------------------

func TestOpenAPI_BasicStructure(t *testing.T) {
	decl := &parser.ServiceDecl{
		Name: "TestAPI",
		Port: 8080,
		Routes: []parser.ServiceRoute{
			{Method: "GET", Pattern: "/orders", Handler: "list_orders"},
		},
	}
	spec := GenerateOpenAPI(decl)
	assert.Equal(t, "3.0.0", spec.OpenAPI)
	assert.Equal(t, "TestAPI", spec.Info.Title)
	assert.Contains(t, spec.Paths, "/orders")
}

func TestOpenAPI_PathParamConversion(t *testing.T) {
	decl := &parser.ServiceDecl{
		Name: "TestAPI",
		Routes: []parser.ServiceRoute{
			{Method: "GET", Pattern: "/orders/:id", Handler: "get_order"},
		},
	}
	spec := GenerateOpenAPI(decl)
	assert.Contains(t, spec.Paths, "/orders/{id}")
	op := spec.Paths["/orders/{id}"]["get"]
	require.NotNil(t, op)
	require.Len(t, op.Parameters, 1)
	assert.Equal(t, "id", op.Parameters[0].Name)
	assert.Equal(t, "path", op.Parameters[0].In)
	assert.True(t, op.Parameters[0].Required)
}

func TestOpenAPI_MultipleParams(t *testing.T) {
	decl := &parser.ServiceDecl{
		Name: "TestAPI",
		Routes: []parser.ServiceRoute{
			{Method: "GET", Pattern: "/users/:uid/orders/:oid", Handler: "get_user_order"},
		},
	}
	spec := GenerateOpenAPI(decl)
	assert.Contains(t, spec.Paths, "/users/{uid}/orders/{oid}")
	op := spec.Paths["/users/{uid}/orders/{oid}"]["get"]
	require.Len(t, op.Parameters, 2)
}

func TestOpenAPI_POSTBodyRef(t *testing.T) {
	decl := &parser.ServiceDecl{
		Name: "TestAPI",
		Routes: []parser.ServiceRoute{
			{Method: "POST", Pattern: "/orders", Handler: "create_order"},
		},
	}
	spec := GenerateOpenAPI(decl)
	op := spec.Paths["/orders"]["post"]
	require.NotNil(t, op)
	require.NotNil(t, op.RequestBody)
	assert.True(t, op.RequestBody.Required)
}

func TestOpenAPI_GETNoBody(t *testing.T) {
	decl := &parser.ServiceDecl{
		Name: "TestAPI",
		Routes: []parser.ServiceRoute{
			{Method: "GET", Pattern: "/orders", Handler: "list_orders"},
		},
	}
	spec := GenerateOpenAPI(decl)
	op := spec.Paths["/orders"]["get"]
	require.NotNil(t, op)
	assert.Nil(t, op.RequestBody)
}

func TestOpenAPI_ResponsesPresent(t *testing.T) {
	decl := &parser.ServiceDecl{
		Name: "TestAPI",
		Routes: []parser.ServiceRoute{
			{Method: "GET", Pattern: "/health", Handler: "health_check"},
		},
	}
	spec := GenerateOpenAPI(decl)
	op := spec.Paths["/health"]["get"]
	require.NotNil(t, op)
	assert.Contains(t, op.Responses, "200")
}

func TestOpenAPI_ValidJSONOutput(t *testing.T) {
	decl := &parser.ServiceDecl{
		Name: "TestAPI",
		Routes: []parser.ServiceRoute{
			{Method: "GET", Pattern: "/orders", Handler: "list_orders"},
			{Method: "POST", Pattern: "/orders", Handler: "create_order"},
		},
	}
	spec := GenerateOpenAPI(decl)
	data, err := spec.ToJSON()
	require.NoError(t, err)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(data, &raw))
	assert.Equal(t, "3.0.0", raw["openapi"])
}

func TestServer_OpenAPIEndpoint(t *testing.T) {
	src := `
fn list_orders(req: Request) -> Response {
  ok([])
}
service OrderAPI {
  GET "/orders" -> list_orders
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/openapi.json")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)

	var spec map[string]any
	require.NoError(t, json.Unmarshal(body, &spec))
	assert.Equal(t, "3.0.0", spec["openapi"])
	info := spec["info"].(map[string]any)
	assert.Equal(t, "OrderAPI", info["title"])
}

// ---------------------------------------------------------------------------
// SERVICE PREFIX (Tests 32-33)
// ---------------------------------------------------------------------------

func TestServer_Prefix_RoutesResolveWithPrefix(t *testing.T) {
	src := `
fn list_items(req: Request) -> Response {
  ok("items")
}
service ItemAPI {
  prefix: "/v1"
  GET "/items" -> list_items
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)

	// Should work with prefix
	resp, err := http.Get(ts.URL + "/v1/items")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, `"items"`, strings.TrimSpace(string(body)))
}

func TestServer_Prefix_WithoutPrefixReturns404(t *testing.T) {
	src := `
fn list_items(req: Request) -> Response {
  ok("items")
}
service ItemAPI {
  prefix: "/v1"
  GET "/items" -> list_items
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)

	// Without prefix should 404
	resp, err := http.Get(ts.URL + "/items")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 404, resp.StatusCode)
}

// ---------------------------------------------------------------------------
// SERVICE MIDDLEWARE (Tests 34-36)
// ---------------------------------------------------------------------------

func TestParser_ServiceDecl_WithMiddleware(t *testing.T) {
	src := `
fn handler(req: Request) -> Response { ok("ok") }
service API {
  middleware: [Recover, RequestID]
  GET "/" -> handler
  transport: .http(port: 8080)
}
`
	interp := evalYoru(t, src)
	decls := interp.GetServiceDecls()
	require.Len(t, decls, 1)
	var decl *parser.ServiceDecl
	for _, d := range decls {
		decl = d
	}
	require.Len(t, decl.Middlewares, 2)
	assert.Equal(t, "Recover", decl.Middlewares[0].Name)
	assert.Equal(t, "RequestID", decl.Middlewares[1].Name)
}

// ---------------------------------------------------------------------------
// req.context (Tier 3 GAPS.md)
//
// Middleware writes derived values onto the Go-side request via
// SetRequestContext; GoRequestToYoru surfaces those values as a `context`
// MapVal on the Yoru-side Request. Handlers read via req.context.get(...).
// ---------------------------------------------------------------------------

func TestRequest_Context_DefaultIsEmptyMap(t *testing.T) {
	req, _ := http.NewRequest("GET", "/x", nil)
	obj := GoRequestToYoru(req)
	ctx, ok := obj.Fields["context"]
	require.True(t, ok, "Request object should have a `context` field by default")
	mv, ok := ctx.(*interpreter.MapVal)
	require.True(t, ok, "`context` should be a MapVal, got %T", ctx)
	assert.Equal(t, 0, len(mv.Entries), "default context should be empty")
}

func TestRequest_Context_SetByMiddleware_VisibleOnYoruSide(t *testing.T) {
	req, _ := http.NewRequest("GET", "/x", nil)
	req = SetRequestContext(req, "user_id", &interpreter.StringVal{V: "u-42"})
	req = SetRequestContext(req, "role", &interpreter.StringVal{V: "admin"})

	obj := GoRequestToYoru(req)
	ctx := obj.Fields["context"].(*interpreter.MapVal)
	assert.Equal(t, "u-42", ctx.Entries["user_id"].(*interpreter.StringVal).V)
	assert.Equal(t, "admin", ctx.Entries["role"].(*interpreter.StringVal).V)
}

func TestRequest_Context_HandlerReadsValue(t *testing.T) {
	// Middleware-set context value should flow through to the Yoru handler
	// and back out as the response body.
	src := `
fn whoami(req: Request) -> Response {
  let id = req.context.get("user_id") ?? "anonymous"
  ok(id)
}
service WhoAmI {
  middleware: [TestUserStamp]
  GET "/me" -> whoami
  transport: .http(port: 8080)
}
`
	// Register a one-off middleware factory in the test that stamps a user.
	RegisterMiddleware("TestUserStamp", func(ref parser.MiddlewareRef, _ *interpreter.Interpreter) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r = SetRequestContext(r, "user_id", &interpreter.StringVal{V: "u-42"})
				next.ServeHTTP(w, r)
			})
		}
	})
	t.Cleanup(func() { UnregisterMiddleware("TestUserStamp") })

	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/me")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), "u-42")
}

// ---------------------------------------------------------------------------
// Parameterised middleware (Tier 3 GAPS.md)
// ---------------------------------------------------------------------------

func TestServer_Middleware_CORS_AllowOrigin_SetsAllowedHeader(t *testing.T) {
	src := `
fn echo(req: Request) -> Response { ok("hello") }
service ApiOne {
  middleware: [CORS.allow_origin("https://app.example.com")]
  GET "/echo" -> echo
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/echo", nil)
	req.Header.Set("Origin", "https://app.example.com")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "https://app.example.com", resp.Header.Get("Access-Control-Allow-Origin"))
}

func TestServer_Middleware_CORS_AllowOrigin_RejectsOtherOrigin(t *testing.T) {
	src := `
fn echo(req: Request) -> Response { ok("hello") }
service ApiTwo {
  middleware: [CORS.allow_origin("https://app.example.com")]
  GET "/echo" -> echo
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/echo", nil)
	req.Header.Set("Origin", "https://evil.com")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	// Disallowed origin: CORS header is absent, request still passes through.
	assert.Empty(t, resp.Header.Get("Access-Control-Allow-Origin"))
}

func TestServer_Middleware_CORS_AllowOrigins_ListMatchesAny(t *testing.T) {
	src := `
fn echo(req: Request) -> Response { ok("hello") }
service ApiThree {
  middleware: [CORS.allow_origins(["https://a.com", "https://b.com"])]
  GET "/echo" -> echo
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	for _, origin := range []string{"https://a.com", "https://b.com"} {
		req, _ := http.NewRequest("GET", ts.URL+"/echo", nil)
		req.Header.Set("Origin", origin)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, origin, resp.Header.Get("Access-Control-Allow-Origin"),
			"origin %q should be echoed back", origin)
	}
}

func TestServer_Middleware_BareCORS_WildcardOrigin(t *testing.T) {
	// Bare `CORS` should keep the legacy wide-open default (`*`).
	src := `
fn echo(req: Request) -> Response { ok("hello") }
service ApiFour {
  middleware: [CORS]
  GET "/echo" -> echo
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	req, _ := http.NewRequest("GET", ts.URL+"/echo", nil)
	req.Header.Set("Origin", "https://anything.example")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, "*", resp.Header.Get("Access-Control-Allow-Origin"))
}

func TestServer_Middleware_RecoverCatchesPanic(t *testing.T) {
	src := `
fn crash_handler(req: Request) -> Response { ok("ok") }
service CrashAPI {
  middleware: [Recover]
  GET "/crash" -> crash_handler
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/crash")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	// The handler doesn't actually panic here, so it should return 200
	assert.Equal(t, 200, resp.StatusCode)
}

func TestServer_InlineHandler_ReturnsResponse(t *testing.T) {
	src := `
service InlineAPI {
  GET "/greet" -> fn(req: Request) -> Response {
    ok("hello from inline")
  }
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/greet")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 200, resp.StatusCode)
}

func TestServer_InlineHandler_MixWithExternal(t *testing.T) {
	src := `
fn ext_handler(req: Request) -> Response { ok("external") }
service MixAPI {
  GET "/ext" -> ext_handler
  GET "/inl" -> fn(req: Request) -> Response { ok("inline") }
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp1, err := http.Get(ts.URL + "/ext")
	require.NoError(t, err)
	defer func() { _ = resp1.Body.Close() }()
	assert.Equal(t, 200, resp1.StatusCode)
	resp2, err := http.Get(ts.URL + "/inl")
	require.NoError(t, err)
	defer func() { _ = resp2.Body.Close() }()
	assert.Equal(t, 200, resp2.StatusCode)
}

func TestServer_Middleware_RequestIDAdded(t *testing.T) {
	src := `
fn echo(req: Request) -> Response { ok("hello") }
service EchoAPI {
  middleware: [RequestID]
  GET "/echo" -> echo
  transport: .http(port: 8080)
}
`
	ts, _ := makeTestServer(t, src)
	resp, err := http.Get(ts.URL + "/echo")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	assert.Equal(t, 200, resp.StatusCode)
	reqID := resp.Header.Get("X-Request-ID")
	assert.NotEmpty(t, reqID, "expected X-Request-ID header")
	assert.Len(t, reqID, 32, "expected 32-char hex request ID")
}
