package typechecker

import "testing"

func TestChecker_BuiltinOp_UnknownOperation(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> Int effect [DB] { DB.execute(\"DELETE FROM t\", []) }",
		"DB has no operation 'execute' — use exec, query, query_one, transaction")
}

func TestChecker_BuiltinOp_WrongArgumentType(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> String effect [Crypto] { Crypto.sha256(5) }",
		"argument 1 of 'Crypto.sha256': expected String, got Int")
}

func TestChecker_BuiltinOp_WrongArity(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> String effect [Time] { Time.format(0) }",
		"operation 'Time.format' expects 2 arguments, got 1")
}

func TestChecker_BuiltinOp_OptionalArgsAccepted(t *testing.T) {
	checkOK(t, "fn f() effect [DB, HTTP, JSON] {\n  DB.query(\"SELECT * FROM t\")\n  HTTP.get(\"https://x\")\n  JSON.decode(\"{}\", \"Object\")\n}")
}

func TestChecker_BuiltinOp_AnyTypedParamsAcceptAnything(t *testing.T) {
	checkOK(t, "fn f() effect [JSON, Log] {\n  JSON.encode([1, 2])\n  Log.info(\"x\")\n}")
}
