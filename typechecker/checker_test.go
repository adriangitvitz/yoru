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

func TestChecker_CredEffect_NamespaceRecognized(t *testing.T) {
	checkOK(t, `fn mint(aud: String) -> String effect [Cred] { Cred.identity_token(aud) }`)
}

func TestChecker_CredEffect_UndeclaredUse_Errors(t *testing.T) {
	checkError(t, `fn mint(aud: String) -> String { Cred.identity_token(aud) }`,
		"effect 'Cred' used but not declared")
}

func TestChecker_CredEffect_ToolDeclaresCred_OK(t *testing.T) {
	checkOK(t, `
capability CloudRead { effect: [Cred, HTTP, JSON] }

tool FetchRun {
	description: "Fetch a run envelope."
	input { run_id: String }
	output: String
	capability: [.CloudRead]
	effect: [Cred, HTTP, JSON]
	fn run(self, i: FetchRun.Input) -> String {
		let tok = Cred.identity_token("https://svc.example.run.app")?
		let resp = HTTP.get("https://svc.example.run.app/runs/" + i.run_id, Map.of("Authorization", "Bearer " + tok))
		JSON.decode(resp.body, "RunEnvelope")
	}
}`)
}

func TestChecker_CredEffect_AgentToolEffectMismatch_Errors(t *testing.T) {
	checkError(t, `
tool FetchRun {
	description: "d"
	input { run_id: String }
	output: String
	effect: [HTTP]
	fn run(self, i: FetchRun.Input) -> String {
		let tok = Cred.identity_token("https://svc.example.run.app")?
		HTTP.get("https://svc.example.run.app/runs/" + i.run_id, Map.of("Authorization", "Bearer " + tok)).body
	}
}
agent A {
	model: "m"
	tools: [FetchRun]
	effect: [HTTP]
}`, "effect 'Cred' used but not declared")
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

func TestChecker_ToolRun_ExplicitlyUngoverned_IsNotEffectChecked(t *testing.T) {
	checkOK(t, `
tool T {
	description: "d"
	input { id: String }
	output: String
	ungoverned: "legacy DB shim"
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

func TestChecker_Agent_UngovernedToolBodyEffectNotDeclared_Errors(t *testing.T) {
	checkError(t, `
tool Peek {
	description: "d"
	input { url: String }
	output: String
	ungoverned: "test: effects inferred from the body"
	fn run(self, i: Peek.Input) -> String { HTTP.get(i.url) }
}
agent A {
	model: "m"
	tools: [Peek]
	effect: [JSON]
}`, "agent 'A': tool 'Peek' requires effect 'HTTP' not declared by the agent")
}

func TestChecker_Agent_UngovernedToolBodyEffectDeclared_Passes(t *testing.T) {
	checkOK(t, `
tool Peek {
	description: "d"
	input { url: String }
	output: String
	ungoverned: "test: effects inferred from the body"
	fn run(self, i: Peek.Input) -> String { HTTP.get(i.url) }
}
agent A {
	model: "m"
	tools: [Peek]
	effect: [HTTP]
}`)
}

func TestChecker_Agent_UngovernedToolHandledEffect_NotRequired(t *testing.T) {
	checkOK(t, `
tool Peek {
	description: "d"
	input { url: String }
	output: String
	ungoverned: "test: effects inferred from the body"
	fn run(self, i: Peek.Input) -> String {
		handle(HTTP) { using: MockHTTP.new() } in { HTTP.get(i.url) }
	}
}
agent A {
	model: "m"
	tools: [Peek]
	effect: [JSON]
}`)
}

func TestChecker_UngovernedToolBodyTypeErrors_StayUnreported(t *testing.T) {
	checkOK(t, `
tool Loose {
	description: "d"
	input { url: String }
	output: String
	ungoverned: "test: effects inferred from the body"
	fn run(self, i: Loose.Input) -> String {
		let x: Int = "s"
		HTTP.get(i.url)
	}
}
agent A {
	model: "m"
	tools: [Loose]
	effect: [HTTP]
}`)
}

func TestChecker_Capability_UnknownFlowLabel_Errors(t *testing.T) {
	checkError(t, `capability Publish { effect: [HTTP], allow_flow: [.secret] }`,
		"capability 'Publish': unknown flow label 'secret'")
}

func TestChecker_Capability_KnownFlowLabels_Pass(t *testing.T) {
	checkOK(t, `capability Publish { effect: [HTTP], allow_flow: [.untrusted, .private] }`)
}

func TestChecker_LabelEffect_UndeclaredUse_Errors(t *testing.T) {
	checkError(t, `
tool Relay {
	description: "d"
	input { s: String }
	output: String
	effect: [HTTP]
	fn run(self, i: Relay.Input) -> String { HTTP.post("x", Label.endorse(i.s, "checked")) }
}`, "tool 'Relay' run: effect 'Label' used but not declared")
}

func TestChecker_LabelEffect_Declared_Passes(t *testing.T) {
	checkOK(t, `
tool Relay {
	description: "d"
	input { s: String }
	output: String
	effect: [HTTP, Label]
	fn run(self, i: Relay.Input) -> String { HTTP.post("x", Label.endorse(i.s, "checked")) }
}`)
}

const trifectaTools = `
tool Lookup {
	description: "d"
	input { q: String }
	output: String
	effect: [DB]
	fn run(self, i: Lookup.Input) -> String { DB.query(i.q) }
}
tool Fetch {
	description: "d"
	input { url: String }
	output: String
	effect: [HTTP]
	fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
`

func TestChecker_Trifecta_PrivateUntrustedEgressWithoutGate_Errors(t *testing.T) {
	checkError(t, trifectaTools+`
agent A {
	model: "m"
	tools: [Lookup, Fetch]
	effect: [DB, HTTP]
}`, "agent 'A' combines private data (DB), untrusted input (HTTP) and egress (HTTP) via tool 'Fetch' without an approval gate")
}

func TestChecker_Trifecta_ApprovalOnEgressTool_Passes(t *testing.T) {
	checkOK(t, trifectaTools+`
agent A {
	model: "m"
	tools: [Lookup, Fetch]
	effect: [DB, HTTP]
	config {
		approval {
			on_tools: [Fetch]
			channel: .cli
		}
	}
}`)
}

func TestChecker_Trifecta_AllowFlowGrantOnEgressTool_Passes(t *testing.T) {
	checkOK(t, `
capability Web { effect: [HTTP], allow_flow: [.private, .untrusted] }
tool Lookup {
	description: "d"
	input { q: String }
	output: String
	effect: [DB]
	fn run(self, i: Lookup.Input) -> String { DB.query(i.q) }
}
tool Fetch {
	description: "d"
	input { url: String }
	output: String
	effect: [HTTP]
	capability: .Web
	fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
agent A {
	model: "m"
	tools: [Lookup, Fetch]
	effect: [DB, HTTP]
	capability: .Web
}`)
}

func TestChecker_Trifecta_TwoLegsWithoutEgress_Passes(t *testing.T) {
	checkOK(t, `
tool Lookup {
	description: "d"
	input { q: String }
	output: String
	effect: [DB]
	fn run(self, i: Lookup.Input) -> String { DB.query(i.q) }
}
tool Save {
	description: "d"
	input { s: String }
	output: String
	effect: [FS]
	fn run(self, i: Save.Input) -> String { FS.write("/tmp/x", i.s) }
}
agent A {
	model: "m"
	tools: [Lookup, Save]
	effect: [DB, FS]
}`)
}

func TestChecker_Trifecta_UngovernedToolCountedByInference_Errors(t *testing.T) {
	checkError(t, `
tool Lookup {
	description: "d"
	input { q: String }
	output: String
	effect: [DB]
	fn run(self, i: Lookup.Input) -> String { DB.query(i.q) }
}
tool Peek {
	description: "d"
	input { url: String }
	output: String
	ungoverned: "test: effects inferred from the body"
	fn run(self, i: Peek.Input) -> String { HTTP.get(i.url) }
}
agent A {
	model: "m"
	tools: [Lookup, Peek]
	effect: [DB, HTTP]
}`, "agent 'A' combines private data (DB), untrusted input (HTTP) and egress (HTTP) via tool 'Peek' without an approval gate")
}

func TestChecker_Trifecta_UngovernedAgent_IsNotChecked(t *testing.T) {
	checkOK(t, trifectaTools+`
agent A {
	model: "m"
	tools: [Lookup, Fetch]
}`)
}

func TestChecker_Trifecta_ReportsEachUngatedEgressTool(t *testing.T) {
	result := CheckSource(trifectaTools + `
tool Notify {
	description: "d"
	input { s: String }
	output: String
	effect: [HTTP]
	fn run(self, i: Notify.Input) -> String { HTTP.post("x", i.s) }
}
agent A {
	model: "m"
	tools: [Lookup, Fetch, Notify]
	effect: [DB, HTTP]
	config {
		approval {
			on_tools: [Fetch]
			channel: .cli
		}
	}
}`)
	require.Len(t, result.Errors, 1, "got %v", result.Errors)
	assert.Equal(t, "agent 'A' combines private data (DB), untrusted input (HTTP) and egress (HTTP) via tool 'Notify' without an approval gate", result.Errors[0])
}

func TestChecker_Tool_WithoutEffectClause_Errors(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { x: Int }
	output: Int
	fn run(self, i: T.Input) -> Int { i.x }
}`, `tool 'T' must declare its effects (effect: [...]) or opt out with ungoverned: "<reason>"`)
}

func TestChecker_Tool_EmptyEffectClause_IsGoverned(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { url: String }
	output: String
	effect: []
	fn run(self, i: T.Input) -> String { HTTP.get(i.url) }
}`, "tool 'T' run: effect 'HTTP' used but not declared")
}

func TestChecker_Tool_EmptyEffectClause_PureBody_Passes(t *testing.T) {
	checkOK(t, `
tool T {
	description: "d"
	input { x: Int }
	output: Int
	effect: []
	fn run(self, i: T.Input) -> Int { i.x + 1 }
}`)
}

func TestChecker_Tool_UngovernedWithReason_Passes(t *testing.T) {
	checkOK(t, `
tool T {
	description: "d"
	input { url: String }
	output: String
	ungoverned: "wraps a legacy client; tracked in OPS-12"
	fn run(self, i: T.Input) -> String { HTTP.get(i.url) }
}`)
}

func TestChecker_Tool_UngovernedWithEmptyReason_Errors(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { x: Int }
	output: Int
	ungoverned: ""
	fn run(self, i: T.Input) -> Int { i.x }
}`, "tool 'T': ungoverned requires a non-empty reason")
}

func TestChecker_Tool_UngovernedAndEffectClause_Errors(t *testing.T) {
	checkError(t, `
tool T {
	description: "d"
	input { x: Int }
	output: Int
	effect: []
	ungoverned: "why"
	fn run(self, i: T.Input) -> Int { i.x }
}`, "tool 'T' declares effect: and ungoverned: — choose one")
}

func TestChecker_ObjectFieldAsTailExpression_HasTheFieldType(t *testing.T) {
	checkOK(t, `
object Circle { radius: Int }
fn radius_of(c: Circle) -> Int { c.radius }`)
}

func TestChecker_ObjectFieldThroughLet_HasTheFieldType(t *testing.T) {
	checkOK(t, `
object Circle { radius: Int }
fn radius_of(c: Circle) -> Int {
	let r = c.radius
	r
}`)
}

func TestChecker_ObjectFieldOfWrongType_IsAReturnMismatch(t *testing.T) {
	checkError(t, `
object Circle { radius: Int }
fn label(c: Circle) -> String { c.radius }`, "return type mismatch: expected String, got Int")
}

func TestChecker_ObjectFieldUsedBeforeTheObjectIsDeclared_Resolves(t *testing.T) {
	checkOK(t, `
fn radius_of(c: Circle) -> Int { c.radius }
object Circle { radius: Int }`)
}

func TestChecker_ObjectFieldOfObjectType_Resolves(t *testing.T) {
	checkOK(t, `
object Point { x: Int }
object Circle { center: Point }
fn x_of(c: Circle) -> Int { c.center.x }`)
}

func TestChecker_Agent_BudgetTokens_WarnsDeprecated(t *testing.T) {
	result := CheckSource(`agent A { model: "m" system: "s" config { budget_tokens: 1024 } }`)
	assert.Empty(t, result.Errors)
	assert.Equal(t, []string{"agent 'A': budget_tokens is deprecated: it is the per-request max_tokens; use max_tokens, or budget { tokens: N } for a cumulative cap"}, result.Warnings)
}

func TestChecker_Agent_MaxTokens_NoWarning(t *testing.T) {
	result := CheckSource(`agent A { model: "m" system: "s" config { max_tokens: 1024 } }`)
	assert.Empty(t, result.Warnings)
}

func TestChecker_Agent_BudgetFallback_MustBeDeclaredAgent(t *testing.T) {
	checkError(t, `agent A { model: "m" system: "s" config { budget { tokens: 10 on_exceeded: .fallback(Nobody) } } }`,
		"agent 'A': budget fallback 'Nobody' is not a declared agent")
}

const evalAgentSrc = `
tool Fetch {
	description: "d"
	input { url: String }
	output: String
	effect: [HTTP]
	fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
agent Researcher {
	model: "m"
	system: "s"
	tools: [Fetch]
}
`

func TestChecker_Eval_WellFormed_Passes(t *testing.T) {
	checkOK(t, evalAgentSrc+`
eval Reads {
	agent: Researcher
	prompt: "go"
	script: [call(Fetch, url: "u"), reply("done")]
	expect { calls: [Fetch] reply: contains("done") trail: .verified }
}`)
}

func TestChecker_Eval_UnknownAgent_Errors(t *testing.T) {
	checkError(t, `eval E { agent: Nobody prompt: "go" script: [reply("x")] expect { reply: contains("x") } }`,
		"eval 'E': agent 'Nobody' is not declared")
}

func TestChecker_Eval_ScriptCallsToolTheAgentLacks_Errors(t *testing.T) {
	checkError(t, evalAgentSrc+`eval E { agent: Researcher prompt: "go" script: [call(Delete, id: "1"), reply("x")] expect { trail: .verified } }`,
		"eval 'E': script step 1: agent 'Researcher' has no tool 'Delete'")
}

func TestChecker_Eval_MalformedScriptStep_Errors(t *testing.T) {
	checkError(t, evalAgentSrc+`eval E { agent: Researcher prompt: "go" script: [shout("x")] expect { trail: .verified } }`,
		"eval 'E': script step 1 must be call(Tool, ...) or reply(\"...\")")
}

func TestChecker_Eval_UnknownExpectation_Errors(t *testing.T) {
	checkError(t, evalAgentSrc+`eval E { agent: Researcher prompt: "go" script: [reply("x")] expect { vibes: .good } }`,
		"eval 'E': unknown expectation 'vibes'")
}

func TestChecker_Eval_NeitherScriptNorLive_Errors(t *testing.T) {
	checkError(t, evalAgentSrc+`eval E { agent: Researcher prompt: "go" expect { trail: .verified } }`,
		"eval 'E': needs script: [...] or live: true")
}

func TestChecker_MCPImport_ToolWithoutEffect_Errors(t *testing.T) {
	checkError(t, `mcp_import Linear { command: ["linear-mcp"] tools { search_issues { returns: .untrusted } } }`,
		"mcp_import 'Linear': tool 'search_issues' must declare its effects")
}

func TestChecker_MCPImport_UnknownReturnLabel_Errors(t *testing.T) {
	checkError(t, `mcp_import Linear { command: ["linear-mcp"] tools { search_issues { effect: [HTTP], returns: .trusted } } }`,
		"mcp_import 'Linear': tool 'search_issues': unknown label 'trusted'")
}

func TestChecker_MCPImport_NeedsCommandOrURL(t *testing.T) {
	checkError(t, `mcp_import Linear { tools { search_issues { effect: [HTTP] } } }`,
		"mcp_import 'Linear': needs command: [...] or url: \"...\"")
}

func TestChecker_MCPImport_AuthMustBeACredCall(t *testing.T) {
	checkError(t, `mcp_import Notes { url: "https://n.example" auth: "hunter2" tools { append { effect: [HTTP] } } }`,
		"mcp_import 'Notes': auth must be a Cred call")
}

func TestChecker_MCPImport_AuthRequiresURL(t *testing.T) {
	checkError(t, `mcp_import Notes { command: ["notes"] auth: Cred.secret("t") tools { append { effect: [HTTP] } } }`,
		"mcp_import 'Notes': auth requires url")
}

func TestChecker_MCPImport_UnknownSink_Errors(t *testing.T) {
	checkError(t, `mcp_import Notes { command: ["notes"] tools { append { effect: [HTTP], sink: .print } } }`,
		"mcp_import 'Notes': tool 'append': unknown sink 'print'")
}

func TestChecker_MCPImport_ImportedToolCountsForAgentContainment(t *testing.T) {
	checkError(t, `
mcp_import Linear { command: ["linear-mcp"] tools { search_issues { effect: [HTTP] } } }
agent A {
	model: "m"
	system: "s"
	tools: [Linear.search_issues]
	effect: [JSON]
}`, "agent 'A': tool 'Linear.search_issues' requires effect 'HTTP' not declared by the agent")
}

func TestChecker_MCPImport_ImportedToolCountsForTheTrifecta(t *testing.T) {
	checkError(t, `
mcp_import Linear { command: ["linear-mcp"] tools { create_issue { effect: [HTTP] } } }
tool Lookup {
	description: "d"
	input { q: String }
	output: String
	effect: [DB]
	fn run(self, i: Lookup.Input) -> String { DB.query(i.q) }
}
agent A {
	model: "m"
	system: "s"
	tools: [Lookup, Linear.create_issue]
	effect: [DB, HTTP]
}`, "agent 'A' combines private data (DB), untrusted input (HTTP) and egress (HTTP) via tool 'Linear.create_issue' without an approval gate")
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
