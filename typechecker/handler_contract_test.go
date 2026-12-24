package typechecker

import "testing"

const httpUser = "fn fetch() -> Int effect [HTTP] {\n  match HTTP.get(\"u\") {\n    Err(e) => 0,\n    r => r.status\n  }\n}\n"

func handled(ns, handler string) string {
	return httpUser + "fn main() {\n  handle(" + ns + ") { using: " + handler + " } in { 1 }\n}"
}

func TestHandlerContract_AnonymousLiteralWrongReturnIsRejected(t *testing.T) {
	checkErrorsExactly(t, handled("HTTP", "{ get: fn(u: String) -> String { \"x\" } }"),
		"handler for HTTP: 'get' returns String, but HTTP.get returns HttpResponse | Err")
}

func TestHandlerContract_NamedLiteralWrongReturnIsRejected(t *testing.T) {
	checkErrorsExactly(t, handled("HTTP", "HttpMock { get: fn(u: String) -> String { \"x\" } }"),
		"handler for HTTP: 'get' returns String, but HTTP.get returns HttpResponse | Err")
}

func TestHandlerContract_HandlerInVariableIsChecked(t *testing.T) {
	src := httpUser + "fn main() {\n  let m = HttpMock { get: fn(u: String) -> String { \"x\" } }\n  handle(HTTP) { using: m } in { 1 }\n}"
	checkErrorsExactly(t, src,
		"handler for HTTP: 'get' returns String, but HTTP.get returns HttpResponse | Err")
}

func TestHandlerContract_InferredLambdaReturnIsChecked(t *testing.T) {
	checkErrorsExactly(t, handled("HTTP", "{ get: fn(u: String) { \"x\" } }"),
		"handler for HTTP: 'get' returns String, but HTTP.get returns HttpResponse | Err")
}

func TestHandlerContract_ValueSubtypeIsAccepted(t *testing.T) {
	checkOK(t, handled("HTTP", "{ get: fn(u: String) -> HttpResponse { HttpResponse { status: 200, headers: Map.new(), body: \"x\" } } }"))
}

func TestHandlerContract_ErrOnlyMockIsAccepted(t *testing.T) {
	checkOK(t, handled("HTTP", "{ get: fn(u: String) { Err(Error { kind: \"http_request_failed\", message: \"down\" }) } }"))
}

func TestHandlerContract_PartialMockIsAccepted(t *testing.T) {
	checkOK(t, handled("DB", "{ exec: fn(sql: String, args: [String]) -> Int { 1 } }"))
}

func TestHandlerContract_UnknownOperationIsRejected(t *testing.T) {
	checkErrorsExactly(t, handled("HTTP", "{ gett: fn(u: String) -> HttpResponse { HttpResponse { status: 200, headers: Map.new(), body: \"\" } } }"),
		"HTTP has no operation 'gett' — use client, get, post")
}

func TestHandlerContract_TooFewParametersIsRejected(t *testing.T) {
	checkErrorsExactly(t, handled("DB", "{ exec: fn() -> Int { 1 } }"),
		"handler for DB: 'exec' takes 0 parameters, but DB.exec takes 1 to 2")
}

func TestHandlerContract_TooManyParametersIsRejected(t *testing.T) {
	checkErrorsExactly(t, handled("Crypto", "{ sha256: fn(a: String, b: String) -> String { a } }"),
		"handler for Crypto: 'sha256' takes 2 parameters, but Crypto.sha256 takes 1")
}

func TestHandlerContract_ParameterTypeIsChecked(t *testing.T) {
	checkErrorsExactly(t, handled("Crypto", "{ sha256: fn(s: Int) -> String { \"x\" } }"),
		"handler for Crypto: parameter 's' of 'sha256' is Int, but Crypto.sha256 passes String")
}

func TestHandlerContract_NonFunctionOperationIsRejected(t *testing.T) {
	checkErrorsExactly(t, handled("Crypto", "{ sha256: \"x\" }"),
		"handler for Crypto: 'sha256' must be a function")
}

func TestHandlerContract_VoidOperationMustNotReturnAValue(t *testing.T) {
	checkErrorsExactly(t, handled("Log", "{ info: fn(msg: String) -> String { msg } }"),
		"handler for Log: 'info' returns String, but Log.info returns Nil")
}

func TestHandlerContract_VoidOperationWithEmptyBodyIsAccepted(t *testing.T) {
	checkOK(t, handled("Log", "{ info: fn(msg: String) { } }"))
}

func TestHandlerContract_QueryRowsMustBeObjects(t *testing.T) {
	checkErrorsExactly(t, handled("DB", "{ query: fn(sql: String, args: [String]) -> [String] { [\"a\"] } }"),
		"handler for DB: 'query' returns [String], but DB.query returns [Object] | Err")
}

func TestHandlerContract_QueryRowsAsObjectsAreAccepted(t *testing.T) {
	checkOK(t, handled("DB", "{ query: fn(sql: String, args: [String]) { [{ id: \"1\" }] } }"))
}

func TestHandlerContract_QueryOneMayAlwaysReturnNil(t *testing.T) {
	checkOK(t, handled("DB", "{ query_one: fn(sql: String, args: [String]) { nil } }"))
}

func TestHandlerContract_HandlerFromCallIsNotInspected(t *testing.T) {
	checkOK(t, "fn make() { { get: fn(u: String) -> String { \"x\" } } }\n"+handled("HTTP", "make()"))
}

func TestHandlerContract_CustomEffectHandlersKeepTheirOwnCheck(t *testing.T) {
	checkErrorsExactly(t, metricsDecl+"fn main() {\n  handle(Metrics) { using: { bogus: fn() { 1 } } } in { 1 }\n}",
		"handler for 'Metrics' is missing operation 'count'",
		"handler for 'Metrics' is missing operation 'total'",
		"handler for 'Metrics' has no operation 'bogus'")
}
