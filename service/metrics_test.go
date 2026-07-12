package service

// /metrics endpoint + Metrics middleware tests (Sprint 34, T7).
//
// Cardinality rule under test everywhere: the `route` label is always the
// ROUTE PATTERN (/users/:id), never the raw path (/users/42) — raw paths
// would mint one series per distinct URL and blow the cardinality cap.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// metricsTestServer builds a server whose interp has the full stdlib
// (Metric provider included) installed.
func metricsTestServer(t *testing.T, src string) (*httptest.Server, *Server) {
	t.Helper()
	interp := interpreter.NewInterpreter()
	stdlib.InstallAll(interp, &strings.Builder{})
	_, err := interp.EvalSourceInto(src)
	require.NoError(t, err)

	decls := interp.GetServiceDecls()
	require.Len(t, decls, 1)
	var decl *parser.ServiceDecl
	for _, d := range decls {
		decl = d
	}
	srv, err := NewServer(ServiceConfig{Decl: decl, Interp: interp})
	require.NoError(t, err)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, srv
}

func get(t *testing.T, url string) (int, string, http.Header) {
	t.Helper()
	resp, err := http.Get(url)
	require.NoError(t, err)
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, sb.String(), resp.Header
}

func TestMetricsEndpoint_AutoRegistered(t *testing.T) {
	ts, _ := metricsTestServer(t, `
fn root(req: Request) -> String { "ok" }

service API {
  GET "/" -> root
  transport: .http(port: 8080)
}
`)
	status, body, headers := get(t, ts.URL+"/metrics")
	assert.Equal(t, 200, status)
	assert.Contains(t, headers.Get("Content-Type"), "text/plain",
		"Prometheus scrapers expect the text exposition content type")
	_ = body // empty registry is a valid (empty) exposition
}

func TestMetricsEndpoint_DisabledByDeclKey(t *testing.T) {
	ts, _ := metricsTestServer(t, `
fn root(req: Request) -> String { "ok" }

service API {
  metrics: false
  GET "/" -> root
  transport: .http(port: 8080)
}
`)
	status, _, _ := get(t, ts.URL+"/metrics")
	assert.Equal(t, 404, status, "metrics: false must remove the endpoint")
}

func TestMetricsEndpoint_UserDeclaredRouteWins(t *testing.T) {
	ts, srv := metricsTestServer(t, `
fn my_metrics(req: Request) -> String { "mine, not prometheus" }

service API {
  GET "/metrics" -> my_metrics
  transport: .http(port: 8080)
}
`)
	status, body, _ := get(t, ts.URL+"/metrics")
	assert.Equal(t, 200, status)
	assert.Contains(t, body, "mine, not prometheus")
	require.Len(t, srv.Warnings, 1)
	assert.Equal(t,
		"service 'API': user-declared GET /metrics overrides the auto metrics endpoint",
		srv.Warnings[0])
}

func TestMetricsMiddleware_CountsByRoutePattern_NeverRawPath(t *testing.T) {
	ts, _ := metricsTestServer(t, `
fn show(req: Request) -> String { "user" }
fn root(req: Request) -> String { "ok" }

service API {
  middleware: [Metrics]
  GET "/" -> root
  GET "/users/:id" -> show
  transport: .http(port: 8080)
}
`)
	for _, p := range []string{"/users/1", "/users/2", "/"} {
		status, _, _ := get(t, ts.URL+p)
		require.Equal(t, 200, status)
	}
	status, _, _ := get(t, ts.URL+"/nope")
	require.Equal(t, 404, status)

	_, body, _ := get(t, ts.URL+"/metrics")
	assert.Contains(t, body, `requests_total{method="GET",route="/users/:id",status="200"} 2`)
	assert.Contains(t, body, `requests_total{method="GET",route="/",status="200"} 1`)
	assert.Contains(t, body, `requests_total{method="GET",route="unmatched",status="404"} 1`)
	assert.NotContains(t, body, "/users/1", "raw paths must NEVER become label values")
	assert.Contains(t, body, `request_duration_seconds_count{method="GET",route="/users/:id"} 2`)
}

func TestMetricsMiddleware_PanicStillCounted_As500(t *testing.T) {
	// A middleware below Metrics panics. Metrics must record the 500 on
	// the way out (defer + re-panic) and Recover must still produce the
	// HTTP 500 — ordering [Recover, Metrics, Bomb].
	RegisterMiddleware("Bomb", func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/explode" {
					panic("bomb middleware")
				}
				next.ServeHTTP(w, r)
			})
		}
	})
	t.Cleanup(func() { UnregisterMiddleware("Bomb") })

	ts, _ := metricsTestServer(t, `
fn root(req: Request) -> String { "ok" }

service API {
  middleware: [Recover, Metrics, Bomb]
  GET "/" -> root
  GET "/explode" -> root
  transport: .http(port: 8080)
}
`)
	status, _, _ := get(t, ts.URL+"/explode")
	assert.Equal(t, 500, status, "Recover must turn the panic into a 500")

	_, body, _ := get(t, ts.URL+"/metrics")
	assert.Contains(t, body, `status="500"} 1`,
		"a panicking request must still be counted")
}

func TestRequestID_FlowsIntoHandlerContext(t *testing.T) {
	ts, _ := metricsTestServer(t, `
fn whoami(req: Request) -> String {
  req.context.get("request_id") ?? "missing"
}

service API {
  middleware: [RequestID]
  GET "/id" -> whoami
  transport: .http(port: 8080)
}
`)
	status, body, headers := get(t, ts.URL+"/id")
	require.Equal(t, 200, status)
	headerID := headers.Get("X-Request-ID")
	require.NotEmpty(t, headerID)
	assert.Contains(t, body, headerID,
		"handler-visible request_id must match the X-Request-ID response header")
	assert.NotContains(t, body, "missing")
}
