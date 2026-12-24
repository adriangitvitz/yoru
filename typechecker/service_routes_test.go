package typechecker

import "testing"

func TestChecker_Service_UndefinedHandler(t *testing.T) {
	checkErrorsExactly(t, "service S {\n  GET \"/x\" -> missing_handler\n  transport: .http(port: 1)\n}",
		"service 'S' route 'GET /x': handler 'missing_handler' is not defined")
}

func TestChecker_Service_HandlerParamNotBoundByRoute(t *testing.T) {
	checkErrorsExactly(t, "fn two(req: Request, a: String, b: String) -> Response { ok(a) }\nservice S {\n  GET \"/y/:a\" -> two\n  transport: .http(port: 1)\n}",
		"service 'S' route 'GET /y/:a': handler 'two' parameter 'b' is not bound — a handler takes req, the route's path parameters and, on POST/PUT/PATCH, body")
}

func TestChecker_Service_BodyOnGetIsNotBound(t *testing.T) {
	checkErrorsExactly(t, "fn h(req: Request, body: Object) -> Response { ok(1) }\nservice S {\n  GET \"/h\" -> h\n  transport: .http(port: 1)\n}",
		"service 'S' route 'GET /h': handler 'h' parameter 'body' is not bound — a handler takes req, the route's path parameters and, on POST/PUT/PATCH, body")
}

func TestChecker_Service_RequestParamMustBeNamedReq(t *testing.T) {
	checkErrorsExactly(t, "fn h(r: Request) -> Response { ok(1) }\nservice S {\n  GET \"/h\" -> h\n  transport: .http(port: 1)\n}",
		"service 'S' route 'GET /h': handler 'h' parameter 'r' is not bound — a handler takes req, the route's path parameters and, on POST/PUT/PATCH, body")
}

func TestChecker_Service_WellFormedRoutes(t *testing.T) {
	checkOK(t, "fn get(req: Request, id: String) -> Response { ok(id) }\nfn make(req: Request, body: Object) -> Response { created(body) }\nfn list() -> Response { ok(1) }\nservice S {\n  GET \"/o/:id\" -> get\n  POST \"/o\" -> make\n  GET \"/o\" -> list\n  transport: .http(port: 1)\n}")
}
