package typechecker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func checkOK(t *testing.T, src string) {
	t.Helper()
	result := CheckSource(src)
	if len(result.Errors) > 0 {
		for _, e := range result.Errors {
			t.Errorf("unexpected error: %s", e)
		}
		t.FailNow()
	}
}

func checkError(t *testing.T, src string, expectedMsg string) {
	t.Helper()
	result := CheckSource(src)
	require.NotEmpty(t, result.Errors, "expected type error containing %q but got none", expectedMsg)
	for _, e := range result.Errors {
		if strings.Contains(e, expectedMsg) {
			return
		}
	}
	t.Errorf("expected error containing %q, got errors: %v", expectedMsg, result.Errors)
}

// ---------------------------------------------------------------------------
// Group B: Object/Enum registration (Tests 1–6)
// ---------------------------------------------------------------------------

func TestChecker_ObjectTypeRegistered(t *testing.T) {
	checkOK(t, `object User { id: String, email: String }`)
}

func TestChecker_ObjectFieldUnknownType(t *testing.T) {
	checkError(t, `object Broken { data: NonExistentType }`, "unknown type 'NonExistentType'")
}

func TestChecker_EnumTypeRegistered(t *testing.T) {
	checkOK(t, `enum Color { Red, Green, Blue }`)
}

func TestChecker_EnumVariantPayloadUnknownType(t *testing.T) {
	checkError(t, `enum Bad { Ghost(x: Phantom) }`, "unknown type 'Phantom'")
}

func TestChecker_ObjectReferencesSelf(t *testing.T) {
	checkOK(t, `object Node { next: Node }`)
}

func TestChecker_TwoObjectsSameNameError(t *testing.T) {
	checkError(t, `
object Dup { x: Int }
object Dup { y: String }
`, "type 'Dup' already declared")
}

// ---------------------------------------------------------------------------
// Group C: Let/Mut bindings (Tests 7–12)
// ---------------------------------------------------------------------------

func TestChecker_LetIntLiteral(t *testing.T) {
	checkOK(t, `fn main() { let x: Int = 42 }`)
}

func TestChecker_LetTypeMismatch(t *testing.T) {
	checkError(t, `fn main() { let x: Int = "hello" }`, "type mismatch: expected Int, got String")
}

func TestChecker_LetInferredType(t *testing.T) {
	checkOK(t, `fn main() { let x = 42 }`)
}

func TestChecker_MutBinding(t *testing.T) {
	checkOK(t, `fn main() { mut x: Int = 0; x = 1 }`)
}

func TestChecker_LetRebindingSameName(t *testing.T) {
	checkError(t, `fn main() { let x = 1; let x = 2 }`, "'x' already declared in this scope")
}

func TestChecker_LetUndeclaredVariable(t *testing.T) {
	checkError(t, `fn main() -> Int { x }`, "undefined variable 'x'")
}

// ---------------------------------------------------------------------------
// Group D: Capability tracking (Tests 13–20)
// ---------------------------------------------------------------------------

func TestChecker_IsoBindingValid(t *testing.T) {
	checkOK(t, `
object Msg { text: String }
fn main() { let m: iso Msg = Msg { text: "hi" } }
`)
}

func TestChecker_IsoCannotBeAliased(t *testing.T) {
	checkError(t, `
object Msg { text: String }
fn main() {
	let msg: iso Msg = Msg { text: "hi" }
	let alias = msg
}
`, "iso variable 'msg' cannot be aliased")
}

func TestChecker_IsoIsConsumedAfterSend(t *testing.T) {
	checkError(t, `
object Msg { text: String }
actor Worker {
	state data: String = ""
	receive Handle(m: Msg) { self.data = m.text }
}
fn main() {
	let w = spawn Worker()
	let msg: iso Msg = Msg { text: "hi" }
	w <- msg
	let x = msg
}
`, "iso variable 'msg' was already consumed")
}

func TestChecker_IsoCanBeSentOnce(t *testing.T) {
	checkOK(t, `
object Msg { text: String }
actor Worker {
	state data: String = ""
	receive Handle(m: Msg) { self.data = m.text }
}
fn main() {
	let w = spawn Worker()
	let msg: iso Msg = Msg { text: "hi" }
	w <- msg
}
`)
}

func TestChecker_IsoCannotBeSentTwice(t *testing.T) {
	checkError(t, `
object Msg { text: String }
actor Worker {
	state data: String = ""
	receive Handle(m: Msg) { self.data = m.text }
}
fn main() {
	let w = spawn Worker()
	let msg: iso Msg = Msg { text: "hi" }
	w <- msg
	w <- msg
}
`, "iso variable 'msg' was already consumed")
}

func TestChecker_ValIsFreelySharable(t *testing.T) {
	checkOK(t, `
object Cfg { host: String }
fn main() {
	let c: val Cfg = Cfg { host: "localhost" }
	let a = c
	let b = c
}
`)
}

func TestChecker_RefCannotBeSentToActor(t *testing.T) {
	checkError(t, `
object Msg { text: String }
actor Worker {
	state data: String = ""
	receive Handle(m: Msg) { self.data = m.text }
}
fn main() {
	let w = spawn Worker()
	let msg: ref Msg = Msg { text: "hi" }
	w <- msg
}
`, "cannot send ref capability across actor boundary")
}

func TestChecker_DefaultCapabilityIsRef(t *testing.T) {
	checkOK(t, `
object Msg { text: String }
fn main() {
	let msg = Msg { text: "hi" }
	let alias = msg
}
`)
}

// ---------------------------------------------------------------------------
// Group E: Actor boundaries (Tests 21–24)
// ---------------------------------------------------------------------------

func TestChecker_ActorStateIsPrivate(t *testing.T) {
	checkError(t, `
actor Counter {
	state count: Int = 0
	receive Increment { self.count += 1 }
}
fn main() {
	let c = spawn Counter()
	c.count
}
`, "cannot access actor state from outside: 'count'")
}

func TestChecker_ActorTagHasNoReadAccess(t *testing.T) {
	// Accessing a tag-capability actor reference is fine — you just can't read state
	checkOK(t, `
actor Worker {
	state data: String = ""
	receive Ping { self.data }
}
fn main() {
	let w = spawn Worker()
	w <- Ping
}
`)
}

func TestChecker_SpawnReturnsTagCapability(t *testing.T) {
	checkOK(t, `
actor Worker {
	state data: String = ""
	receive Ping { self.data }
}
fn main() {
	let w = spawn Worker()
}
`)
}

func TestChecker_CannotMutateValBinding(t *testing.T) {
	checkError(t, `fn main() { let x: val Int = 42; x = 10 }`, "cannot assign to val binding 'x'")
}

// ---------------------------------------------------------------------------
// Group F: Effect declaration (Tests 25–32)
// ---------------------------------------------------------------------------

func TestChecker_PureFunctionNoEffects(t *testing.T) {
	checkOK(t, `fn add(a: Int, b: Int) -> Int { a + b }`)
}

func TestChecker_FunctionDeclaredEffectValid(t *testing.T) {
	checkOK(t, `fn fetch(url: String) -> String effect [HTTP] { HTTP.get(url) }`)
}

func TestChecker_UndeclaredEffectUsed(t *testing.T) {
	checkError(t, `fn fetch(url: String) -> String { HTTP.get(url) }`, "effect 'HTTP' used but not declared")
}

func TestChecker_EffectPropagatesFromCallee(t *testing.T) {
	checkOK(t, `
fn fetch(url: String) -> String effect [HTTP] { HTTP.get(url) }
fn get_user(id: String) -> String effect [HTTP] { fetch("/users/" + id) }
`)
}

func TestChecker_MissingEffectPropagation(t *testing.T) {
	checkError(t, `
fn fetch(url: String) -> String effect [HTTP] { HTTP.get(url) }
fn get_user(id: String) -> String { fetch("/users/" + id) }
`, "effect 'HTTP' used but not declared")
}

func TestChecker_MultipleEffectsAllRequired(t *testing.T) {
	checkOK(t, `
fn save(data: String) -> Bool effect [HTTP, DB] {
	HTTP.post(data)
	DB.insert(data)
}
`)
}

func TestChecker_ExtraEffectDeclaredButUnused(t *testing.T) {
	checkError(t, `
fn pure(x: Int) -> Int effect [HTTP] { x + 1 }
`, "effect 'HTTP' declared but never used")
}

func TestChecker_EffectSetUnionInBlock(t *testing.T) {
	checkOK(t, `
fn both(x: String) -> String effect [HTTP, DB] {
	let a = HTTP.get(x)
	DB.insert(a)
}
`)
}

// ---------------------------------------------------------------------------
// Group G: Handle blocks (Tests 33–38)
// ---------------------------------------------------------------------------

func TestChecker_HandleEliminatesEffect(t *testing.T) {
	checkOK(t, `
fn fetch(url: String) -> String effect [HTTP] { HTTP.get(url) }
fn main() {
	let result = handle(HTTP) { using: MockHTTP.new() } in { fetch("/test") }
}
`)
}

func TestChecker_HandleUnknownEffectError(t *testing.T) {
	checkError(t, `
fn main() {
	let result = handle(NONEXISTENT) { using: Mock.new() } in { 42 }
}
`, "unknown effect 'NONEXISTENT'")
}

func TestChecker_HandleDoesNotEliminateOtherEffects(t *testing.T) {
	checkError(t, `
fn both(x: String) -> String effect [HTTP, DB] {
	HTTP.get(x)
	DB.query(x)
}
fn main() {
	let result = handle(HTTP) { using: MockHTTP.new() } in { both("test") }
}
`, "unhandled effect 'DB'")
}

func TestChecker_NestedHandleBlocks(t *testing.T) {
	checkOK(t, `
fn both(x: String) -> String effect [HTTP, DB] {
	HTTP.get(x)
	DB.query(x)
}
fn main() {
	let result = handle(HTTP) { using: MockHTTP.new() } in {
		handle(DB) { using: MockDB.new() } in {
			both("test")
		}
	}
}
`)
}

func TestChecker_HandleInFunctionStillPropagates(t *testing.T) {
	checkOK(t, `
fn fetch(url: String) -> String effect [HTTP] { HTTP.get(url) }
fn safe_fetch(url: String) -> String {
	handle(HTTP) { using: MockHTTP.new() } in { fetch(url) }
}
fn main() {
	safe_fetch("/test")
}
`)
}

func TestChecker_MainMustHaveNoEffects(t *testing.T) {
	checkError(t, `
fn main() {
	HTTP.get("/test")
}
`, "main() must have no unhandled effects")
}

// ---------------------------------------------------------------------------
// Group H: Function return types (Tests 39–43)
// ---------------------------------------------------------------------------

func TestChecker_ReturnTypeMismatch(t *testing.T) {
	checkError(t, `fn bad() -> String { 42 }`, "return type mismatch: expected String, got Int")
}

func TestChecker_ReturnTypeMatchesBody(t *testing.T) {
	checkOK(t, `fn greet() -> String { "hello" }`)
}

func TestChecker_MissingReturnInNonVoidFunction(t *testing.T) {
	checkError(t, `fn bad() -> Int { let x = 42 }`, "must return Int but body may not return a value")
}

func TestChecker_VoidFunctionNoReturn(t *testing.T) {
	checkOK(t, `fn noop() { let x = 42 }`)
}

func TestChecker_RecursiveFunction(t *testing.T) {
	checkOK(t, `fn fib(n: Int) -> Int {
		if n < 2 { n } else { fib(n - 1) + fib(n - 2) }
	}`)
}

// ---------------------------------------------------------------------------
// Group I: Actor type checking (Tests 44–49)
// ---------------------------------------------------------------------------

func TestChecker_ActorStateTyped(t *testing.T) {
	checkOK(t, `actor Counter {
		state count: Int = 0
		receive Increment { self.count += 1 }
	}`)
}

func TestChecker_ActorStateTypeMismatch(t *testing.T) {
	checkError(t, `actor Bad {
		state count: Int = "zero"
		receive Noop { self.count }
	}`, "type mismatch in state 'count': expected Int, got String")
}

func TestChecker_ActorReceiveBodyTyped(t *testing.T) {
	checkOK(t, `actor Counter {
		state count: Int = 0
		receive GetCount -> Int { self.count }
	}`)
}

func TestChecker_ActorReceiveReturnMismatch(t *testing.T) {
	checkError(t, `actor Bad {
		state count: Int = 0
		receive GetCount -> String { self.count }
	}`, "receive 'GetCount' return type mismatch: expected String, got Int")
}

func TestChecker_ActorSelfReferenceValid(t *testing.T) {
	checkOK(t, `actor Counter {
		state count: Int = 0
		receive Increment { self.count += 1 }
		receive GetCount -> Int { self.count }
	}`)
}

func TestChecker_SpawnUndeclaredActor(t *testing.T) {
	checkError(t, `fn main() { let a = spawn NonExistentActor() }`, "undefined actor 'NonExistentActor'")
}

// ---------------------------------------------------------------------------
// Group J: Scope isolation (Tests 50–53)
// ---------------------------------------------------------------------------

func TestChecker_InnerScopeVariable(t *testing.T) {
	checkError(t, `fn main() {
		if true { let y = 42 }
		y
	}`, "undefined variable 'y'")
}

func TestChecker_InnerScopeCanAccessOuter(t *testing.T) {
	checkOK(t, `fn main() {
		let x = 42
		if true { x + 1 }
	}`)
}

func TestChecker_FunctionScopeIsolated(t *testing.T) {
	checkError(t, `
fn helper() { let local = 42 }
fn main() -> Int { local }
`, "undefined variable 'local'")
}

func TestChecker_MatchBindingScoped(t *testing.T) {
	checkError(t, `
enum Option { Some(x: Int), None }
fn main() {
	match Option.Some(1) { Some(v) => v, None => 0 }
	v
}
`, "undefined variable 'v'")
}

// ---------------------------------------------------------------------------
// Group K: Integration (Tests 54–55)
// ---------------------------------------------------------------------------

func TestChecker_ValidFullProgram(t *testing.T) {
	checkOK(t, `
object User { id: String, name: String }
enum Role { Admin, Member }

fn greet(u: User) -> String { "Hello " + u.name }

actor Greeter {
	state greeting: String = ""
	receive SetGreeting(g: String) { self.greeting = g }
	receive GetGreeting -> String { self.greeting }
}

fn main() {
	let u = User { id: "1", name: "Alice" }
	let msg = greet(u)
	let g = spawn Greeter()
	g <- SetGreeting
}
`)
}

func TestChecker_InvalidFullProgram_MultipleErrors(t *testing.T) {
	result := CheckSource(`
fn main() {
	let x: Int = "wrong"
	y + 1
	HTTP.get("/fail")
}
`)
	assert.GreaterOrEqual(t, len(result.Errors), 3, "expected at least 3 errors, got %d: %v", len(result.Errors), result.Errors)
}

// ---------------------------------------------------------------------------
// Session 35: effect checking across the governed surface (Item 1c)
// ---------------------------------------------------------------------------

func TestChecker_ToolRun_UndeclaredEffect_Errors(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	effect: [HTTP]
	fn run(self, i: T.Input) -> String { DB.query("x") }
}`, "tool 'T' run: effect 'DB' used but not declared")
}

func TestChecker_ToolRun_DeclaredButUnused_Errors(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	effect: [DB, HTTP]
	fn run(self, i: T.Input) -> String { DB.query("x") }
}`, "tool 'T' run: effect 'HTTP' declared but never used")
}

func TestChecker_ToolRun_WithinDeclared_OK(t *testing.T) {
	checkOK(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	effect: [DB]
	fn run(self, i: T.Input) -> String { DB.query("x") }
}`)
}

func TestChecker_ToolRun_NoEffectDecl_Ungoverned_OK(t *testing.T) {
	// A tool with no `effect:` clause is legacy/ungoverned — not checked.
	checkOK(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	fn run(self, i: T.Input) -> String { DB.query("x") }
}`)
}

func TestChecker_ToolRun_SuffixMatchesDeclared_OK(t *testing.T) {
	checkOK(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	effect: [DB]
	fn run(self, i: T.Input) -> String effect [DB] { DB.query("x") }
}`)
}

func TestChecker_ToolRun_SuffixDiffersFromDeclared_Errors(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	effect: [DB]
	fn run(self, i: T.Input) -> String effect [HTTP] { DB.query("x") }
}`, "tool 'T' run effect set differs from declared")
}

func TestChecker_Agent_ToolEffectNotDeclared_Errors(t *testing.T) {
	checkError(t, `
tool Fetch {
	description: "d"
	input { id: String }
	output: String
	effect: [DB]
	fn run(self, i: Fetch.Input) -> String { DB.query("x") }
}
agent A {
	model: "m"
	tools: [Fetch]
	effect: [HTTP]
}`, "agent 'A': tool 'Fetch' requires effect 'DB' not declared by the agent")
}

func TestChecker_Agent_ToolEffectDeclared_OK(t *testing.T) {
	checkOK(t, `
tool Fetch {
	description: "d"
	input { id: String }
	output: String
	effect: [DB]
	fn run(self, i: Fetch.Input) -> String { DB.query("x") }
}
agent A {
	model: "m"
	tools: [Fetch]
	effect: [DB]
}`)
}

func TestChecker_Agent_NoEffectDecl_Ungoverned_OK(t *testing.T) {
	// Agent without an effect clause is legacy — its tools are not checked.
	checkOK(t, `
tool Fetch {
	description: "d"
	input { id: String }
	output: String
	effect: [DB]
	fn run(self, i: Fetch.Input) -> String { DB.query("x") }
}
agent A {
	model: "m"
	tools: [Fetch]
}`)
}

func TestChecker_Pipeline_StageUndeclaredEffect_Errors(t *testing.T) {
	checkError(t, `
pipeline P {
	effect: [DB]
	source: List.of([1, 2, 3])
	|> transform: fn(x: Int) -> String { HTTP.get("u") }
	|> sink: Collector.collect()
}`, "pipeline 'P' stage 'transform': effect 'HTTP' used but not declared")
}

func TestChecker_Pipeline_NoEffectDecl_Ungoverned_OK(t *testing.T) {
	checkOK(t, `
pipeline P {
	source: List.of([1, 2, 3])
	|> transform: fn(x: Int) -> String { HTTP.get("u") }
	|> sink: Collector.collect()
}`)
}

func TestChecker_Service_HandlerUndeclaredEffect_Errors(t *testing.T) {
	checkError(t, `
service S {
	effect: [DB]
	GET "/x" -> fn(req: Request) -> String { HTTP.get("u") }
}`, "service 'S' route 'GET /x': effect 'HTTP' used but not declared")
}

func TestChecker_Service_NoEffectDecl_Ungoverned_OK(t *testing.T) {
	checkOK(t, `
service S {
	GET "/x" -> fn(req: Request) -> String { HTTP.get("u") }
}`)
}

// ---------------------------------------------------------------------------
// Session 35: permission-capability authorization (Item 2b)
// ---------------------------------------------------------------------------

func TestChecker_Perm_ToolEffectNotAuthorized_Errors(t *testing.T) {
	checkError(t, `
capability ReadOnly { effect: [DB] }
tool T {
	description: "d"
	input { id: String }
	output: String
	capability: [.ReadOnly]
	effect: [DB, HTTP]
	fn run(self, i: T.Input) -> String { DB.query(HTTP.get("u")) }
}`, "tool 'T': effect 'HTTP' not authorized by its declared capabilities")
}

func TestChecker_Perm_ToolAuthorized_OK(t *testing.T) {
	checkOK(t, `
capability Web { effect: [DB, HTTP] }
tool T {
	description: "d"
	input { id: String }
	output: String
	capability: [.Web]
	effect: [DB, HTTP]
	fn run(self, i: T.Input) -> String { DB.query(HTTP.get("u")) }
}`)
}

func TestChecker_Perm_UndeclaredCapability_Errors(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	capability: [.Ghost]
	effect: [DB]
	fn run(self, i: T.Input) -> String { DB.query("x") }
}`, "tool 'T': capability 'Ghost' is not declared")
}

func TestChecker_Perm_ToolNoCapability_Ungoverned_OK(t *testing.T) {
	checkOK(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	effect: [DB]
	fn run(self, i: T.Input) -> String { DB.query("x") }
}`)
}

func TestChecker_Perm_AgentLacksToolCapability_Errors(t *testing.T) {
	checkError(t, `
capability Secret { effect: [DB] }
tool Fetch {
	description: "d"
	input { id: String }
	output: String
	capability: [.Secret]
	effect: [DB]
	fn run(self, i: Fetch.Input) -> String { DB.query("x") }
}
capability Other { effect: [HTTP] }
agent A {
	model: "m"
	tools: [Fetch]
	effect: [DB]
	capability: [.Other]
}`, "agent 'A': tool 'Fetch' requires capability 'Secret' the agent does not hold")
}

func TestChecker_Perm_AgentHoldsToolCapability_OK(t *testing.T) {
	checkOK(t, `
capability Secret { effect: [DB] }
tool Fetch {
	description: "d"
	input { id: String }
	output: String
	capability: [.Secret]
	effect: [DB]
	fn run(self, i: Fetch.Input) -> String { DB.query("x") }
}
agent A {
	model: "m"
	tools: [Fetch]
	effect: [DB]
	capability: [.Secret]
}`)
}
