package typechecker

import "testing"

func TestBuiltinReturn_StableOperationIsTyped(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> Int effect [Crypto] { Crypto.sha256(\"a\") }",
		"return type mismatch: expected Int, got String")
}

func TestBuiltinReturn_StableOperationBindsToItsType(t *testing.T) {
	checkOK(t, "fn f() -> Int effect [Time] {\n  let now: Int = Time.now_unix()\n  now + 1\n}")
}

func TestBuiltinReturn_FallibleOperationIsValueOrErr(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> String effect [FS] { FS.read(\"p\") }",
		"return type mismatch: expected String, got String | Err")
}

func TestBuiltinReturn_FallibleBindingToPlainTypeIsRejected(t *testing.T) {
	checkErrorsExactly(t, "fn f() effect [FS] {\n  let s: String = FS.read(\"p\")\n  s\n}",
		"type mismatch: expected String, got String | Err")
}

func TestBuiltinReturn_FieldAccessBeforeHandlingErrIsRejected(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> String effect [HTTP] { HTTP.get(\"u\").body }",
		"cannot access field 'body' on HttpResponse | Err — handle the Err first (match, ? or ??)")
}

func TestBuiltinReturn_IndexBeforeHandlingErrIsRejected(t *testing.T) {
	checkErrorsExactly(t, "fn f() effect [DB] { DB.query(\"SELECT * FROM t\")[0] }",
		"cannot index [Object] | Err — handle the Err first (match, ? or ??)")
}

func TestBuiltinReturn_ForInBeforeHandlingErrIsRejected(t *testing.T) {
	checkErrorsExactly(t, "fn f() effect [DB] {\n  for row in DB.query(\"SELECT * FROM t\") { println(row) }\n}",
		"for-in requires a list, got [Object] | Err")
}

func TestBuiltinReturn_MatchNarrowsErrAndValue(t *testing.T) {
	checkOK(t, "fn f() -> Int effect [HTTP] {\n  match HTTP.get(\"u\") {\n    Err(e) => 0,\n    r => r.status + 1\n  }\n}")
}

func TestBuiltinReturn_MatchNarrowedValueKeepsItsFieldTypes(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> Int effect [HTTP] {\n  match HTTP.get(\"u\") {\n    Err(e) => 0,\n    r => r.body\n  }\n}",
		"match arms have different types: Int and String")
}

func TestBuiltinReturn_OkPatternNeverMatchesUnwrappedSuccess(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> String effect [FS] {\n  match FS.read(\"p\") {\n    Ok(s) => s,\n    Err(e) => \"\"\n  }\n}",
		"pattern 'Ok' never matches String | Err — the success value is not wrapped in Ok")
}

func TestBuiltinReturn_QuestionUnwrapsToTheValue(t *testing.T) {
	checkOK(t, "fn f() -> Result[Int, Error] effect [HTTP] {\n  let r = HTTP.get(\"u\")?\n  Ok(r.status)\n}")
}

func TestBuiltinReturn_QuestionNeedsResultReturningFunction(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> String effect [FS] { FS.read(\"p\")? }",
		"'?' needs 'f' to return Result or Option, but it returns String")
}

func TestBuiltinReturn_CoalesceRemovesErr(t *testing.T) {
	checkOK(t, "fn f() -> String effect [FS] { FS.read(\"p\") ?? \"\" }")
}

func TestBuiltinReturn_CoalesceFallbackMustMatchValue(t *testing.T) {
	checkErrorsExactly(t, "fn f() effect [FS] { FS.read(\"p\") ?? 1 }",
		"fallback of '??' must be String, got Int")
}

func TestBuiltinReturn_QueryOneKeepsNilAfterQuestion(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> Result[String, Error] effect [DB] {\n  let row = DB.query_one(\"SELECT * FROM t\")?\n  Ok(row.id)\n}",
		"cannot access field 'id' on Object | nil — handle nil first (match or ??)")
}

func TestBuiltinReturn_QueryOneMatchNarrowsNilAndErr(t *testing.T) {
	checkOK(t, "fn f() -> String effect [DB] {\n  match DB.query_one(\"SELECT * FROM t\") {\n    Err(e) => \"error\",\n    nil => \"none\",\n    row => to_string(row.id)\n  }\n}")
}

func TestBuiltinReturn_TypedJSONDecodeReturnsTheNamedType(t *testing.T) {
	checkErrorsExactly(t, "object U { id: String }\nfn f() -> Result[Int, Error] effect [JSON] {\n  let u = JSON.decode(\"{}\", \"U\")?\n  let n: Int = u.id\n  Ok(n)\n}",
		"type mismatch: expected Int, got String")
}

func TestBuiltinReturn_UntypedJSONDecodeIsAnyOrErr(t *testing.T) {
	checkErrorsExactly(t, "fn f() effect [JSON] {\n  let v: String = JSON.decode(\"{}\")\n  v\n}",
		"type mismatch: expected String, got Any | Err")
}

func TestBuiltinReturn_CheckpointKeepsItsResultContract(t *testing.T) {
	checkOK(t, "fn f() -> Result[Nil, Error] effect [Checkpoint] { Checkpoint.save(\"p\", 1) }")
}

func TestBuiltinReturn_CustomEffectOperationsKeepTheirOwnContract(t *testing.T) {
	checkOK(t, "effect Store {\n  get(k: String) -> String\n}\nfn f() -> String effect [Store] { Store.get(\"k\") }")
}

func TestBuiltinReturn_HttpResponseIsAReservedTypeName(t *testing.T) {
	checkErrorsExactly(t, "object HttpResponse { status: Int }",
		"type 'HttpResponse' already declared")
}

func TestBuiltinReturn_CoalesceOnAnyStaysUntyped(t *testing.T) {
	checkOK(t, "fn f() effect [DB] {\n  let tx = DB.transaction(fn(t) => Ok(t)) ?? nil\n  tx.exec(\"x\")\n}")
}

func TestBuiltinReturn_OkPatternOnTransactionResultIsAllowed(t *testing.T) {
	checkOK(t, "fn f() effect [DB] {\n  match DB.transaction(fn(tx) => Ok(1)) {\n    Ok(n) => println(n),\n    Err(e) => println(e)\n  }\n}")
}

func TestChecker_AnonymousObjectFieldIsUntypedNotVoid(t *testing.T) {
	checkOK(t, "fn a() -> String {\n  let o = { a: \"x\" }\n  o.a\n}")
}

func TestBuiltinReturn_ObjectResultFieldIsUntyped(t *testing.T) {
	checkOK(t, "fn a(c: String) -> String effect [Fuzzy] {\n  match Fuzzy.find_replace(c, \"a\", \"b\", 1) {\n    Err(e) => c,\n    out => out.result\n  }\n}")
}
