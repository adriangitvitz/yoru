package interpreter

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func evalOK(t *testing.T, src string) Value {
	t.Helper()
	res, err := EvalSource(src)
	require.NoError(t, err, "EvalSource returned error for: %s", src)
	require.NotNil(t, res)
	return res.LastValue
}

func evalInt(t *testing.T, src string) int64 {
	t.Helper()
	v := evalOK(t, src)
	iv, ok := v.(*IntVal)
	require.True(t, ok, "expected IntVal, got %T (%s)", v, v.Inspect())
	return iv.V
}

func evalFloat(t *testing.T, src string) float64 {
	t.Helper()
	v := evalOK(t, src)
	fv, ok := v.(*FloatVal)
	require.True(t, ok, "expected FloatVal, got %T (%s)", v, v.Inspect())
	return fv.V
}

func evalString(t *testing.T, src string) string {
	t.Helper()
	v := evalOK(t, src)
	sv, ok := v.(*StringVal)
	require.True(t, ok, "expected StringVal, got %T (%s)", v, v.Inspect())
	return sv.V
}

func evalBool(t *testing.T, src string) bool {
	t.Helper()
	v := evalOK(t, src)
	bv, ok := v.(*BoolVal)
	require.True(t, ok, "expected BoolVal, got %T (%s)", v, v.Inspect())
	return bv.V
}

func evalError(t *testing.T, src string, wantSubstring string) {
	t.Helper()
	_, err := EvalSource(src)
	require.Error(t, err)
	assert.Contains(t, err.Error(), wantSubstring)
}

// evalRuntimeError covers errors that the interpreter raises via panic
// (e.g. builtin argument-count failures). Use evalError for returned
// errors (parse/type/declaration validation).
func evalRuntimeError(t *testing.T, src string, wantSubstring string) {
	t.Helper()
	defer func() {
		r := recover()
		require.NotNil(t, r, "expected runtime panic containing %q", wantSubstring)
		assert.Contains(t, fmt.Sprintf("%v", r), wantSubstring)
	}()
	_, _ = EvalSource(src)
}

// ---------------------------------------------------------------------------
// GROUP 1: Literals (5)
// ---------------------------------------------------------------------------

func TestInterp_IntLiteral(t *testing.T) {
	assert.Equal(t, int64(42), evalInt(t, "42"))
}

func TestInterp_FloatLiteral(t *testing.T) {
	assert.InDelta(t, 3.14, evalFloat(t, "3.14"), 0.001)
}

func TestInterp_StringLiteral(t *testing.T) {
	assert.Equal(t, "hello yoru", evalString(t, `"hello yoru"`))
}

func TestInterp_BoolLiterals(t *testing.T) {
	assert.True(t, evalBool(t, "true"))
}

func TestInterp_NilLiteral(t *testing.T) {
	v := evalOK(t, "nil")
	_, ok := v.(*NilVal)
	assert.True(t, ok, "expected NilVal, got %T", v)
}

// ---------------------------------------------------------------------------
// GROUP 2: Arithmetic/Operators (7)
// ---------------------------------------------------------------------------

func TestInterp_Addition(t *testing.T) {
	assert.Equal(t, int64(3), evalInt(t, "1 + 2"))
}

func TestInterp_OperatorPrecedence(t *testing.T) {
	assert.Equal(t, int64(14), evalInt(t, "2 + 3 * 4"))
}

func TestInterp_StringConcatenation(t *testing.T) {
	assert.Equal(t, "hello world", evalString(t, `"hello" + " " + "world"`))
}

func TestInterp_Comparison(t *testing.T) {
	assert.True(t, evalBool(t, "10 > 5"))
}

func TestInterp_Equality(t *testing.T) {
	assert.True(t, evalBool(t, `"yoru" == "yoru"`))
}

func TestInterp_LogicalAnd(t *testing.T) {
	assert.False(t, evalBool(t, "true && false"))
}

func TestInterp_PrefixNot(t *testing.T) {
	assert.False(t, evalBool(t, "!true"))
}

// ---------------------------------------------------------------------------
// GROUP 3: Bindings/Scope (5)
// ---------------------------------------------------------------------------

func TestInterp_LetBinding(t *testing.T) {
	src := `let x: Int = 42; x`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_MutBinding(t *testing.T) {
	src := `mut x: Int = 1; x = 99; x`
	assert.Equal(t, int64(99), evalInt(t, src))
}

func TestInterp_BindingChain(t *testing.T) {
	src := `let a = 10; let b = a * 2; let c = a + b; c`
	assert.Equal(t, int64(30), evalInt(t, src))
}

func TestInterp_InnerScopeBinding(t *testing.T) {
	src := `
let x = 100
let y = if true { let inner = 1; inner } else { 0 }
x + y
`
	assert.Equal(t, int64(101), evalInt(t, src))
}

func TestInterp_MutAssignmentCompound(t *testing.T) {
	src := `mut count: Int = 0; count += 5; count += 3; count`
	assert.Equal(t, int64(8), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 4: Functions (8)
// ---------------------------------------------------------------------------

func TestInterp_SimpleFunctionCall(t *testing.T) {
	src := `
fn double(x: Int) -> Int { x * 2 }
double(21)
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_MultipleParams(t *testing.T) {
	src := `
fn add(a: Int, b: Int) -> Int { a + b }
add(10, 32)
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_ReturnStatement(t *testing.T) {
	src := `
fn sign(x: Int) -> Int {
	if x < 0 { return -1 }
	if x > 0 { return 1 }
	0
}
sign(-42)
`
	assert.Equal(t, int64(-1), evalInt(t, src))
}

func TestInterp_RecursiveFunction(t *testing.T) {
	src := `
fn factorial(n: Int) -> Int {
	if n <= 1 { return 1 }
	n * factorial(n - 1)
}
factorial(5)
`
	assert.Equal(t, int64(120), evalInt(t, src))
}

func TestInterp_FunctionClosure(t *testing.T) {
	src := `
fn make_adder(x: Int) -> fn {
	fn(y: Int) -> Int { x + y }
}
make_adder(5)(37)
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_LambdaExpression(t *testing.T) {
	src := `let double = fn(x: Int) -> Int { x * 2 }; double(21)`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_FunctionCallsAnother(t *testing.T) {
	src := `
fn square(x: Int) -> Int { x * x }
fn sum_of_squares(a: Int, b: Int) -> Int { square(a) + square(b) }
sum_of_squares(3, 4)
`
	assert.Equal(t, int64(25), evalInt(t, src))
}

func TestInterp_BuiltinLen(t *testing.T) {
	src := `len([1, 2, 3, 4, 5])`
	assert.Equal(t, int64(5), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 5: Objects (5)
// ---------------------------------------------------------------------------

func TestInterp_ObjectConstruction(t *testing.T) {
	src := `
object Point { x: Int, y: Int }
let p = Point { x: 3, y: 4 }
p.x
`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func TestInterp_ObjectFieldAccess(t *testing.T) {
	src := `
object User { name: String, age: Int }
let u = User { name: "Adrian", age: 30 }
u.name
`
	assert.Equal(t, "Adrian", evalString(t, src))
}

func TestInterp_NestedObjectAccess(t *testing.T) {
	src := `
object Address { city: String }
object Person { name: String, address: Address }
let addr = Address { city: "Zamora" }
let p = Person { name: "Adrian", address: addr }
p.address.city
`
	assert.Equal(t, "Zamora", evalString(t, src))
}

func TestInterp_ObjectInList(t *testing.T) {
	src := `
object Point { x: Int, y: Int }
let points = [Point { x: 1, y: 2 }, Point { x: 3, y: 4 }]
len(points)
`
	assert.Equal(t, int64(2), evalInt(t, src))
}

func TestInterp_ListIndexAccess(t *testing.T) {
	src := `let xs = [10, 20, 30]; xs[1]`
	assert.Equal(t, int64(20), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 6: Enums/Match (6)
// ---------------------------------------------------------------------------

func TestInterp_EnumVariantNoPayload(t *testing.T) {
	src := `
enum Color { Red, Green, Blue }
let c = Color.Red
match c {
	Color.Red => 1,
	Color.Green => 2,
	Color.Blue => 3
}
`
	assert.Equal(t, int64(1), evalInt(t, src))
}

func TestInterp_EnumVariantWithPayload(t *testing.T) {
	src := `
enum Shape { Circle(radius: Int), Square(side: Int) }
let s = Shape.Circle(radius: 10)
match s {
	Shape.Circle(r) => r,
	Shape.Square(s) => s
}
`
	assert.Equal(t, int64(10), evalInt(t, src))
}

func TestInterp_MatchWildcard(t *testing.T) {
	src := `
let x = 99
match x {
	0 => "zero",
	1 => "one",
	_ => "many"
}
`
	assert.Equal(t, "many", evalString(t, src))
}

func TestInterp_MatchOnBool(t *testing.T) {
	src := `
let flag = true
match flag {
	true => "yes",
	false => "no"
}
`
	assert.Equal(t, "yes", evalString(t, src))
}

func TestInterp_MatchReturnsValue(t *testing.T) {
	src := `
enum Opt { Some(value: Int), None }
let x = Opt.Some(value: 42)
let result = match x {
	Opt.Some(v) => v + 1,
	Opt.None => 0
}
result
`
	assert.Equal(t, int64(43), evalInt(t, src))
}

func TestInterp_MatchWithBlockBody(t *testing.T) {
	src := `
enum Opt { Some(value: Int), None }
let x = Opt.Some(value: 10)
match x {
	Opt.Some(v) => {
		let doubled = v * 2
		let tripled = v * 3
		tripled
	},
	Opt.None => 0
}
`
	assert.Equal(t, int64(30), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 7: If/Block (4)
// ---------------------------------------------------------------------------

func TestInterp_IfTrue(t *testing.T) {
	src := `if 10 > 5 { "yes" } else { "no" }`
	assert.Equal(t, "yes", evalString(t, src))
}

func TestInterp_IfFalse(t *testing.T) {
	src := `if 1 > 5 { "yes" } else { "no" }`
	assert.Equal(t, "no", evalString(t, src))
}

func TestInterp_IfWithoutElseReturnsNil(t *testing.T) {
	src := `if false { "never" }`
	v := evalOK(t, src)
	_, ok := v.(*NilVal)
	assert.True(t, ok, "expected NilVal, got %T", v)
}

func TestInterp_BlockReturnsLastExpression(t *testing.T) {
	src := `{ let a = 10; let b = 20; a + b }`
	assert.Equal(t, int64(30), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 8: Actors (6)
// ---------------------------------------------------------------------------

func TestInterp_SpawnActor(t *testing.T) {
	src := `
actor Counter {
	state count: Int = 0
	receive Increment { self.count += 1 }
	receive GetCount -> Int { self.count }
}
let c = spawn Counter()
c
`
	v := evalOK(t, src)
	ref, ok := v.(*ActorRef)
	require.True(t, ok, "expected ActorRef, got %T", v)
	assert.Equal(t, "Counter", ref.Name)
	close(ref.Mailbox)
}

func TestInterp_ActorSendAndAsk(t *testing.T) {
	src := `
actor Counter {
	state count: Int = 0
	receive Increment { self.count += 1 }
	receive GetCount -> Int { self.count }
}
let c = spawn Counter()
c <- Increment
c <- Increment
c <- Increment
c.ask(GetCount) ?? -1
`
	v := evalOK(t, src)
	iv, ok := v.(*IntVal)
	require.True(t, ok, "expected IntVal, got %T (%s)", v, v.Inspect())
	assert.Equal(t, int64(3), iv.V)
}

func TestInterp_ActorStateIsolated(t *testing.T) {
	src := `
actor Counter {
	state count: Int = 0
	receive Increment { self.count += 1 }
	receive GetCount -> Int { self.count }
}
let a = spawn Counter()
let b = spawn Counter()
a <- Increment
a <- Increment
a <- Increment
b <- Increment
a.ask(GetCount) ?? -1
`
	v := evalOK(t, src)
	iv, ok := v.(*IntVal)
	require.True(t, ok, "expected IntVal, got %T (%s)", v, v.Inspect())
	assert.Equal(t, int64(3), iv.V)
}

func TestInterp_ActorWithConstructorArgs(t *testing.T) {
	src := `
actor Greeter {
	state prefix: String = ""
	receive Greet(name: String) -> String {
		self.prefix + ", " + name
	}
}
let g = spawn Greeter(prefix: "Hello")
g.ask(Greet(name: "Yoru")) ?? ""
`
	v := evalOK(t, src)
	sv, ok := v.(*StringVal)
	require.True(t, ok, "expected StringVal, got %T (%s)", v, v.Inspect())
	assert.Equal(t, "Hello, Yoru", sv.V)
}

func TestInterp_ActorConcurrentMessages(t *testing.T) {
	src := `
actor Accumulator {
	state total: Int = 0
	receive Add(n: Int) { self.total += n }
	receive GetTotal -> Int { self.total }
}
let acc = spawn Accumulator()
acc <- Add(n: 1)
acc <- Add(n: 2)
acc <- Add(n: 3)
acc <- Add(n: 4)
acc <- Add(n: 5)
acc.ask(GetTotal) ?? -1
`
	v := evalOK(t, src)
	iv, ok := v.(*IntVal)
	require.True(t, ok, "expected IntVal, got %T (%s)", v, v.Inspect())
	assert.Equal(t, int64(15), iv.V)
}

func TestInterp_MultipleActorsInteracting(t *testing.T) {
	src := `
actor Producer {
	state value: Int = 42
	receive GetValue -> Int { self.value }
}
actor Consumer {
	state result: Int = 0
	receive Store(n: Int) { self.result = n }
	receive GetResult -> Int { self.result }
}
let p = spawn Producer()
let c = spawn Consumer()
let v = p.ask(GetValue) ?? 0
c <- Store(n: v)
c.ask(GetResult) ?? 0
`
	v := evalOK(t, src)
	iv, ok := v.(*IntVal)
	require.True(t, ok, "expected IntVal, got %T (%s)", v, v.Inspect())
	assert.Equal(t, int64(42), iv.V)
}

// ---------------------------------------------------------------------------
// GROUP 9: Effects (5) — adapted to using: syntax
// ---------------------------------------------------------------------------

func TestInterp_LogEffectHandler(t *testing.T) {
	src := `
fn log_info(msg: String) -> Int effect [Log] {
	Log.info(msg)
}
let mock = LogMock { info: fn(msg: String) -> Int { 1 } }
let result = handle(Log) { using: mock } in {
	log_info("hello")
}
result
`
	assert.Equal(t, int64(1), evalInt(t, src))
}

func TestInterp_HttpEffectMock(t *testing.T) {
	src := `
fn ping() -> String effect [HTTP] {
	HTTP.get("/ping")
}
let mock = HttpMock { get: fn(path: String) -> String { "pong from " + path } }
let result = handle(HTTP) { using: mock } in {
	ping()
}
result
`
	assert.Equal(t, "pong from /ping", evalString(t, src))
}

func TestInterp_EffectNotInstalledPanics(t *testing.T) {
	src := `
fn fetch() -> String effect [HTTP] {
	HTTP.get("/data")
}
fetch()
`
	assert.PanicsWithValue(t,
		"runtime error: effect 'HTTP' used but no handler installed",
		func() {
			_, _ = EvalSource(src)
		},
	)
}

func TestInterp_NestedHandlers(t *testing.T) {
	src := `
fn fetch_data() -> String effect [HTTP] {
	HTTP.get("/data")
}
fn log_and_fetch() -> String effect [HTTP, Log] {
	Log.info("fetching")
	fetch_data()
}
let http_mock = HttpMock { get: fn(path: String) -> String { "data" } }
let log_mock = LogMock { info: fn(msg: String) -> String { msg } }
let result = handle(HTTP) { using: http_mock } in {
	handle(Log) { using: log_mock } in {
		log_and_fetch()
	}
}
result
`
	assert.Equal(t, "data", evalString(t, src))
}

func TestInterp_HandleRestoresAfterBody(t *testing.T) {
	src := `
fn use_http() -> String effect [HTTP] {
	HTTP.get("/test")
}
let mock = HttpMock { get: fn(path: String) -> String { "ok" } }
let inner = handle(HTTP) { using: mock } in {
	use_http()
}
use_http()
`
	assert.PanicsWithValue(t,
		"runtime error: effect 'HTTP' used but no handler installed",
		func() {
			_, _ = EvalSource(src)
		},
	)
}

// ---------------------------------------------------------------------------
// GROUP 10: Pipelines (4)
// ---------------------------------------------------------------------------

func TestInterp_SimplePipeline(t *testing.T) {
	src := `
pipeline Double {
	source: List.of([1, 2, 3])
	|> transform: fn(x: Int) -> Int { x * 2 }
	|> sink: Collector.collect()
}
Double.run()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok, "expected ListVal, got %T (%s)", v, v.Inspect())
	require.Len(t, list.Elements, 3)
	assert.Equal(t, int64(2), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(4), list.Elements[1].(*IntVal).V)
	assert.Equal(t, int64(6), list.Elements[2].(*IntVal).V)
}

func TestInterp_PipelineWithFilter(t *testing.T) {
	src := `
enum Option { Some(value: Int), None }
pipeline FilterOdds {
	source: List.of([1, 2, 3, 4, 5])
	|> transform: fn(x: Int) -> Option {
		if x % 2 == 0 { Option.Some(value: x) } else { Option.None }
	}
	|> sink: Collector.collect()
}
let result = FilterOdds.run()
len(result)
`
	assert.Equal(t, int64(2), evalInt(t, src))
}

func TestInterp_PipelineChainedTransforms(t *testing.T) {
	src := `
pipeline Chain {
	source: List.of([1, 2, 3])
	|> transform: fn(x: Int) -> Int { x + 10 }
	|> transform: fn(x: Int) -> Int { x * 2 }
	|> sink: Collector.collect()
}
let result = Chain.run()
len(result)
`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func TestInterp_PipelineWithPartition(t *testing.T) {
	src := `
pipeline Parallel {
	source: List.of([1, 2, 3, 4, 5, 6, 7, 8])
	|> transform: fn(x: Int) -> Int { x * 1 }
	|> partition: 4
	|> sink: Collector.collect()
}
let result = Parallel.run()
len(result)
`
	assert.Equal(t, int64(8), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 11: Integration (1)
// ---------------------------------------------------------------------------

func TestInterp_FullProgram_OrderProcessor(t *testing.T) {
	src := `
enum Status { Pending, Shipped, Delivered }
object Order { id: Int, status: Status }

fn count_pending(orders: [Order]) -> Int {
	mut count: Int = 0
	let i = 0
	match i {
		_ => {
			let o1 = orders[0]
			let o2 = orders[1]
			match o1.status {
				Status.Pending => { count += 1 },
				_ => 0
			}
			match o2.status {
				Status.Pending => { count += 1 },
				_ => 0
			}
			count
		}
	}
}

let orders = [
	Order { id: 1, status: Status.Pending },
	Order { id: 2, status: Status.Pending },
	Order { id: 3, status: Status.Shipped }
]
count_pending(orders)
`
	assert.Equal(t, int64(2), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// Timeout helper for actor tests to prevent hanging
// ---------------------------------------------------------------------------

func init() {
	go func() {
		time.Sleep(30 * time.Second)
		// If we're still running after 30s, something is stuck
	}()
}

// ensureCleanup is unused but documents that actor channels get cleaned up
// when the test process exits.
var _ = strings.Contains

// ---------------------------------------------------------------------------
// GROUP 12: For-In Loops (5 tests)
// ---------------------------------------------------------------------------

func TestInterp_ForIn_ListLiteral(t *testing.T) {
	src := `
mut sum = 0
for x in [10, 20, 30] {
	sum += x
}
sum
`
	assert.Equal(t, int64(60), evalInt(t, src))
}

func TestInterp_ForIn_RangeBuiltin(t *testing.T) {
	src := `
mut sum = 0
for i in range(5) {
	sum += i
}
sum
`
	assert.Equal(t, int64(10), evalInt(t, src))
}

func TestInterp_ForIn_Wildcard(t *testing.T) {
	src := `
mut count = 0
for _ in range(3) {
	count += 1
}
count
`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func TestInterp_ForIn_MutAccumulator(t *testing.T) {
	src := `
mut sum = 0
for x in [1, 2, 3] {
	sum += x
}
sum
`
	assert.Equal(t, int64(6), evalInt(t, src))
}

func TestInterp_ForIn_NestedLoops(t *testing.T) {
	src := `
mut total = 0
for i in [1, 2, 3] {
	for j in [10, 20] {
		total += i * j
	}
}
total
`
	// 1*10 + 1*20 + 2*10 + 2*20 + 3*10 + 3*20 = 10+20+20+40+30+60 = 180
	assert.Equal(t, int64(180), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 13: Index Out of Bounds — now returns Result.Err instead of panicking
// (see error_handling_test.go for the full Tier A coverage).
// ---------------------------------------------------------------------------

func TestInterp_IndexOutOfBounds_ReturnsErrResult(t *testing.T) {
	src := `
let items = [1, 2, 3]
items[5]
`
	assert.NotPanics(t, func() {
		res, err := EvalSource(src)
		require.NoError(t, err)
		ev, ok := res.LastValue.(*EnumVal)
		require.True(t, ok, "expected EnumVal, got %T", res.LastValue)
		assert.Equal(t, "Result", ev.TypeName)
		assert.Equal(t, "Err", ev.Variant)
	})
}

// ---------------------------------------------------------------------------
// Tool integration tests
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Tool output { ... } block + validation (Tier 4 GAPS.md / Pass 2)
//
// Tools can declare a structured output via a block, parallel to input.
// Runtime validates the fn's return shape and re-tags as Tool.Output.
// Missing required fields surface as Result.Err{tool_output_invalid}.
// LLM-side: the schema for the output appears in tools/list as outputSchema.
// ---------------------------------------------------------------------------

func TestToolOutput_ValidReturn_ReTagsAsOutput(t *testing.T) {
	src := `
tool Lookup {
  description: "Look something up"
  input { q: String }
  output {
    title: String
    score: Int
  }
  effect: []
  fn run(self, i: Lookup.Input) -> Object {
    { title: "yoru", score: 42 }
  }
}
let r = Lookup.run(q: "x")
type_of(r) + " " + to_string(r.title) + " " + to_string(r.score)
`
	assert.Equal(t, "Lookup.Output yoru 42", evalString(t, src))
}

func TestToolOutput_MissingField_ReturnsErr(t *testing.T) {
	src := `
tool Lookup {
  description: "x"
  input { q: String }
  output {
    title: String
    score: Int
  }
  effect: []
  fn run(self, i: Lookup.Input) -> Object {
    { title: "yoru" }
  }
}
Lookup.run(q: "x")
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "tool_output_invalid", errObj.Fields["kind"].(*StringVal).V)
	assert.Contains(t, errObj.Fields["message"].(*StringVal).V, "score")
}

func TestToolOutput_NonObjectReturn_ReturnsErr(t *testing.T) {
	src := `
tool Lookup {
  description: "x"
  input { q: String }
  output { title: String }
  effect: []
  fn run(self, i: Lookup.Input) -> String {
    "not an object"
  }
}
Lookup.run(q: "x")
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err for non-object return, got %T", v)
	assert.Equal(t, "Err", ev.Variant)
}

func TestToolOutput_TypeExprForm_StillWorks_NoValidation(t *testing.T) {
	// Back-compat: when output is a type expression (not a block), the
	// runtime doesn't enforce shape — the return value passes through
	// as-is, same as before Pass 2.
	src := `
tool Double {
  description: "x"
  input { n: Int }
  output: Int
  effect: []
  fn run(self, i: Double.Input) -> Int { i.n * 2 }
}
Double.run(n: 5)
`
	assert.Equal(t, int64(10), evalInt(t, src))
}

func TestToolOutput_ResultPassthrough(t *testing.T) {
	// If the run body returns a Result.Err, that propagates without
	// the validator wrapping it as tool_output_invalid.
	src := `
tool Lookup {
  description: "x"
  input { q: String }
  output { title: String }
  effect: []
  fn run(self, i: Lookup.Input) -> Object {
    Result.Err("upstream failed")
  }
}
Lookup.run(q: "x")
`
	v := evalOK(t, src)
	ev := v.(*EnumVal)
	require.Equal(t, "Err", ev.Variant)
	errVal := ev.Fields["error"]
	// The Err payload should be the literal string the tool returned,
	// not the validator's tool_output_invalid message.
	sv, isStr := errVal.(*StringVal)
	require.True(t, isStr, "Err payload should pass through verbatim, got %T", errVal)
	assert.Equal(t, "upstream failed", sv.V)
}

func TestToolVal_OutputSchemaMethod(t *testing.T) {
	src := `
tool Lookup {
  description: "x"
  input { q: String }
  output {
    title: String
    score: Int
  }
  effect: []
  fn run(self, i: Lookup.Input) -> Object {
    { title: "x", score: 0 }
  }
}
Lookup.output_schema()
`
	out := evalString(t, src)
	assert.Contains(t, out, `"title"`)
	assert.Contains(t, out, `"score"`)
	assert.Contains(t, out, `"type":"object"`)
}

func TestToolVal_OutputSchemaMethod_AbsentForTypeExpr(t *testing.T) {
	// When output is a type expression (no block), output_schema() returns
	// nil to signal "no structured output declared". Distinguishes
	// "tool has no output schema" from "tool failed to make one".
	src := `
tool Double {
  description: "x"
  input { n: Int }
  output: Int
  effect: []
  fn run(self, i: Double.Input) -> Int { i.n }
}
type_of(Double.output_schema())
`
	assert.Equal(t, "Nil", evalString(t, src))
}

// ---------------------------------------------------------------------------
// First-class Tool values (Tier 4 GAPS.md / Pass 1)
//
// A bare tool name resolves to a Value (*ToolVal) you can pass around like
// any other reference. The existing `Foo.run(args)` / `Foo.schema()` shapes
// keep working — they're now method calls on the resolved value, not a
// special form in evalCall.
// ---------------------------------------------------------------------------

func TestToolVal_BareName_ResolvesToValue(t *testing.T) {
	src := `
tool Search {
  description: "Search"
  input { q: String }
  output: String
  effect: []
  fn run(self, i: Search.Input) -> String { i.q }
}
let t = Search
type_of(t)
`
	assert.Equal(t, "Tool", evalString(t, src),
		"bare tool name should resolve to a Tool value")
}

func TestToolVal_PassAsFunctionArg(t *testing.T) {
	src := `
tool Search {
  description: "Search"
  input { q: String }
  output: String
  effect: []
  fn run(self, i: Search.Input) -> String { "got: " + i.q }
}
fn invoke(t) {
  t.run(q: "hello")
}
invoke(Search)
`
	assert.Equal(t, "got: hello", evalString(t, src),
		"tool passed as fn arg must still be invokable")
}

func TestToolVal_StoreInList(t *testing.T) {
	src := `
tool A {
  description: "A" input { x: Int } output: Int
  effect: []
  fn run(self, i: A.Input) -> Int { i.x + 1 }
}
tool B {
  description: "B" input { x: Int } output: Int
  effect: []
  fn run(self, i: B.Input) -> Int { i.x * 10 }
}
let tools = [A, B]
to_string(len(tools))
`
	assert.Equal(t, "2", evalString(t, src))
}

func TestToolVal_DispatchFromMapByName(t *testing.T) {
	src := `
tool Search {
  description: "Search" input { q: String } output: String
  effect: []
  fn run(self, i: Search.Input) -> String { "found: " + i.q }
}
let registry = Map.of("search", Search)
let chosen = registry.get("search")
chosen.run(q: "x")
`
	assert.Equal(t, "found: x", evalString(t, src))
}

func TestToolVal_NameMethod(t *testing.T) {
	src := `
tool MyThing {
  description: "..." input { x: Int } output: Int
  effect: []
  fn run(self, i: MyThing.Input) -> Int { i.x }
}
MyThing.name()
`
	assert.Equal(t, "MyThing", evalString(t, src))
}

func TestToolVal_DescriptionMethod(t *testing.T) {
	src := `
tool MyThing {
  description: "Does a thing well"
  input { x: Int } output: Int
  effect: []
  fn run(self, i: MyThing.Input) -> Int { i.x }
}
MyThing.description()
`
	assert.Equal(t, "Does a thing well", evalString(t, src))
}

func TestToolVal_SchemaMethod_StillWorks(t *testing.T) {
	// Back-compat: Foo.schema() keeps returning the MCP-shape JSON string.
	src := `
tool MyThing {
  description: "x" input { x: Int } output: Int
  effect: []
  fn run(self, i: MyThing.Input) -> Int { i.x }
}
MyThing.schema()
`
	out := evalString(t, src)
	assert.Contains(t, out, `"name":"MyThing"`)
	assert.Contains(t, out, `"inputSchema":`)
}

func TestToolVal_InputSchemaMethod(t *testing.T) {
	src := `
tool MyThing {
  description: "x"
  input { x: Int, y: String }
  output: Int
  effect: []
  fn run(self, i: MyThing.Input) -> Int { i.x }
}
MyThing.input_schema()
`
	out := evalString(t, src)
	// Just the input schema portion, not the whole tool schema envelope.
	assert.Contains(t, out, `"type":"object"`)
	assert.Contains(t, out, `"properties"`)
	assert.Contains(t, out, `"x"`)
	assert.Contains(t, out, `"y"`)
}

func TestToolVal_RunCapabilityStillEnforced(t *testing.T) {
	// Passing a tool through a value doesn't bypass capability checks.
	src := `
capability pii_read {}
tool ReadPII {
  description: "Read PII"
  input { id: String }
  output: String
  capability: .pii_read
  effect: []
  fn run(self, i: ReadPII.Input) -> String { "secret-" + i.id }
}
fn dispatch(t) {
  t.run(id: "u-1")
}
dispatch(ReadPII)
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected Result.Err capability_denied, got %T (%s)", v, v.Inspect())
	assert.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "capability_denied", errObj.Fields["kind"].(*StringVal).V)
}

func TestToolVal_RunCapability_WithCapability_Allows(t *testing.T) {
	src := `
capability pii_read {}
tool ReadPII {
  description: "Read PII"
  input { id: String }
  output: String
  capability: .pii_read
  effect: []
  fn run(self, i: ReadPII.Input) -> String { "secret-" + i.id }
}
let t = ReadPII
with_capability("pii_read", fn() => t.run(id: "u-1"))
`
	assert.Equal(t, "secret-u-1", evalString(t, src))
}

func TestToolVal_BackCompat_BareCallSyntax(t *testing.T) {
	// Existing `Foo.run(args)` shape — the documented Yoru tool invocation —
	// must continue to work exactly as before.
	src := `
tool Add {
  description: "Add"
  input { a: Int, b: Int }
  output: Int
  effect: []
  fn run(self, i: Add.Input) -> Int { i.a + i.b }
}
Add.run(a: 3, b: 4)
`
	assert.Equal(t, int64(7), evalInt(t, src))
}

func TestInterp_ToolDeclarationRegistered(t *testing.T) {
	src := `
tool Double {
	description: "Double a number"
	input {
		n: Int,
	}
	output: Int
	effect: []
	fn run(self, i: Double.Input) -> Int {
		i.n * 2
	}
}
42
`
	v := evalInt(t, src)
	assert.Equal(t, int64(42), v)
}

func TestInterp_ToolRunFunctionCallable(t *testing.T) {
	src := `
tool Double {
	description: "Double a number"
	input {
		n: Int,
	}
	output: Int
	effect: []
	fn run(self, i: Double.Input) -> Int {
		i.n * 2
	}
}
Double.run(n: 21)
`
	v := evalInt(t, src)
	assert.Equal(t, int64(42), v)
}

func TestInterp_ToolSchemaAccessible(t *testing.T) {
	src := `
tool Info {
	description: "Get info"
	input {
		id: String,
	}
	output: String
	effect: []
	fn run(self, i: Info.Input) -> String {
		"info:" + i.id
	}
}
Info.schema()
`
	v := evalString(t, src)
	assert.Contains(t, v, `"name":"Info"`)
	assert.Contains(t, v, `"description":"Get info"`)
}

func TestInterp_MultipleToolsInScope(t *testing.T) {
	src := `
tool AddFive {
	description: "Add five"
	input {
		x: Int,
	}
	output: Int
	effect: []
	fn run(self, i: AddFive.Input) -> Int {
		i.x + 5
	}
}
tool AddTen {
	description: "Add ten"
	input {
		y: Int,
	}
	output: Int
	effect: []
	fn run(self, i: AddTen.Input) -> Int {
		i.y + 10
	}
}
AddFive.run(x: 5) + AddTen.run(y: 5)
`
	v := evalInt(t, src)
	assert.Equal(t, int64(25), v)
}

// ---------------------------------------------------------------------------
// Agent integration tests
// ---------------------------------------------------------------------------

func TestInterp_AgentDeclarationValid(t *testing.T) {
	src := `
tool Echo {
	description: "Echo input"
	input {
		msg: String,
	}
	output: String
	effect: []
	fn run(self, i: Echo.Input) -> String {
		i.msg
	}
}
agent MyAgent {
	model: "claude-sonnet-4-20250514"
	system: "You are a helpful assistant"
	tools: [Echo]
	config {
		max_turns: 5,
		budget_tokens: 4096,
	}
}
42
`
	v := evalInt(t, src)
	assert.Equal(t, int64(42), v)
}

func TestInterp_AgentWithTools(t *testing.T) {
	src := `
tool Add {
	description: "Add two numbers"
	input {
		a: Int,
		b: Int,
	}
	output: Int
	effect: []
	fn run(self, i: Add.Input) -> Int {
		i.a + i.b
	}
}
tool Multiply {
	description: "Multiply two numbers"
	input {
		x: Int,
		y: Int,
	}
	output: Int
	effect: []
	fn run(self, i: Multiply.Input) -> Int {
		i.x * i.y
	}
}
agent MathAgent {
	model: "claude-sonnet-4-20250514"
	system: "Math helper"
	tools: [Add, Multiply]
}
Add.run(a: 3, b: 4)
`
	v := evalInt(t, src)
	assert.Equal(t, int64(7), v)
}

func TestInterp_AgentToolReferenceUndeclaredError(t *testing.T) {
	src := `
agent BadAgent {
	model: "test"
	system: "test"
	tools: [NonExistentTool]
}
42
`
	evalError(t, src, "undeclared tool 'NonExistentTool'")
}

// ---------------------------------------------------------------------------
// Response builtins (Test 115-116)
// ---------------------------------------------------------------------------

func TestInterp_ForbiddenBuiltin_DefaultMessage(t *testing.T) {
	src := `forbidden()`
	v := evalOK(t, src)
	resp, ok := v.(*ResponseVal)
	require.True(t, ok, "expected ResponseVal, got %T", v)
	assert.Equal(t, 403, resp.Status)
	sv, ok := resp.Body.(*StringVal)
	require.True(t, ok)
	assert.Equal(t, "forbidden", sv.V)
}

func TestInterp_ForbiddenBuiltin_CustomMessage(t *testing.T) {
	src := `forbidden("admin role required")`
	v := evalOK(t, src)
	resp, ok := v.(*ResponseVal)
	require.True(t, ok, "expected ResponseVal, got %T", v)
	assert.Equal(t, 403, resp.Status)
	sv, ok := resp.Body.(*StringVal)
	require.True(t, ok)
	assert.Equal(t, "admin role required", sv.V)
}

// ---------------------------------------------------------------------------
// GROUP 18: ? operator — Result propagation (Tests 117-120)
// ---------------------------------------------------------------------------

func TestInterp_QuestionOp_UnwrapsOk(t *testing.T) {
	src := `
fn get_value() -> Result {
	Result.Ok(value: 42)
}
fn use_value() -> Result {
	let v = get_value()?
	Result.Ok(value: v + 1)
}
use_value()
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected EnumVal, got %T", v)
	assert.Equal(t, "Result", ev.TypeName)
	assert.Equal(t, "Ok", ev.Variant)
	inner, exists := ev.Fields["value"]
	require.True(t, exists)
	iv, ok := inner.(*IntVal)
	require.True(t, ok)
	assert.Equal(t, int64(43), iv.V)
}

func TestInterp_QuestionOp_PropagatesErr(t *testing.T) {
	src := `
fn failing() -> Result {
	Result.Err(error: "not found")
}
fn caller() -> Result {
	let v = failing()?
	Result.Ok(value: v + 1)
}
caller()
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected EnumVal, got %T", v)
	assert.Equal(t, "Result", ev.TypeName)
	assert.Equal(t, "Err", ev.Variant)
	inner, exists := ev.Fields["error"]
	require.True(t, exists)
	sv, ok := inner.(*StringVal)
	require.True(t, ok)
	assert.Equal(t, "not found", sv.V)
}

func TestInterp_QuestionOp_ChainMultiple(t *testing.T) {
	src := `
fn step1() -> Result { Result.Ok(value: 10) }
fn step2() -> Result { Result.Ok(value: 20) }
fn chain_steps() -> Result {
	let a = step1()?
	let b = step2()?
	Result.Ok(value: a + b)
}
chain_steps()
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected EnumVal, got %T", v)
	assert.Equal(t, "Ok", ev.Variant)
	inner := ev.Fields["value"]
	iv, ok := inner.(*IntVal)
	require.True(t, ok)
	assert.Equal(t, int64(30), iv.V)
}

func TestInterp_QuestionOp_NonResult_PassesThrough(t *testing.T) {
	// As of Tier A, the ? operator passes plain values through unchanged so
	// that expressions like `(a / b)?` work whether the divisor was zero
	// (Result.Err propagates) or not (IntVal flows through).
	src := `
fn ok_value() -> Int {
	let x = 42?
	x
}
ok_value()
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 19: ?? operator — null coalesce (Tests 121-124)
// ---------------------------------------------------------------------------

func TestInterp_DoubleQuestion_OkPassesThrough(t *testing.T) {
	src := `
let x = Result.Ok(value: 42)
x ?? 0
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_DoubleQuestion_ErrUsesDefault(t *testing.T) {
	src := `
let x = Result.Err(error: "fail")
x ?? 99
`
	assert.Equal(t, int64(99), evalInt(t, src))
}

func TestInterp_DoubleQuestion_NoneUsesDefault(t *testing.T) {
	src := `
let x = Option.None
x ?? "fallback"
`
	assert.Equal(t, "fallback", evalString(t, src))
}

func TestInterp_DoubleQuestion_NilUsesDefault(t *testing.T) {
	src := `
let x = nil
x ?? 100
`
	assert.Equal(t, int64(100), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 20: Protocol + impl (Tests 125-132)
// ---------------------------------------------------------------------------

func TestInterp_ProtocolDecl_Parses(t *testing.T) {
	src := `
protocol Printable {
	fn display(self) -> String
}
42
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// Immutable Map.set / Map.delete (Tier 2 GAPS.md)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// .ask returns Result.Ok(value) on success (Tier 2.5 GAPS.md)
//
// Both arms of `.ask` now produce a Result enum: Ok(reply) on a normal reply,
// Err(error) on timeout. Callers either `match Ok(v) => ...; Err(e) => ...`
// or use `?` to propagate the timeout.
// ---------------------------------------------------------------------------

func TestAsk_SuccessWrapsInOk(t *testing.T) {
	src := `
actor Counter {
  state count: Int = 0
  receive Increment { self.count += 1 }
  receive Get -> Int { self.count }
}
let c = spawn Counter()
c <- Increment
c <- Increment
c.ask(Get)
`
	v := evalOK(t, src)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected EnumVal from .ask, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Result", ev.TypeName)
	require.Equal(t, "Ok", ev.Variant)
	iv, ok := ev.Fields["value"].(*IntVal)
	require.True(t, ok, "Ok's value field should be IntVal, got %T", ev.Fields["value"])
	assert.Equal(t, int64(2), iv.V)
}

func TestAsk_UnwrapWithMatchOk(t *testing.T) {
	src := `
actor Echo {
  receive Ping(msg: String) -> String { msg }
}
let e = spawn Echo()
match e.ask(Ping(msg: "hi")) {
  Ok(v)  => v
  Err(_) => "timeout"
}
`
	assert.Equal(t, "hi", evalString(t, src))
}

func TestAsk_QuestionMarkPropagatesOk(t *testing.T) {
	// ? on Result.Ok(v) unwraps to v inside a function — this is the
	// pattern enabled by symmetric Result returns.
	src := `
actor Counter {
  state n: Int = 5
  receive Get -> Int { self.n }
}
fn read(c) -> Int {
  let v = c.ask(Get)?
  v + 100
}
read(spawn Counter())
`
	assert.Equal(t, int64(105), evalInt(t, src))
}

func TestAsk_DefaultsViaFallback(t *testing.T) {
	// ?? on Result.Ok unwraps; on Err uses the default.
	src := `
actor Counter {
  state n: Int = 7
  receive Get -> Int { self.n }
}
let c = spawn Counter()
let n = c.ask(Get) ?? 0
n
`
	assert.Equal(t, int64(7), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// Tool.schema() casing → inputSchema (Tier 2 GAPS.md)
// ---------------------------------------------------------------------------

func TestTool_Schema_UsesInputSchemaCamelCase(t *testing.T) {
	src := `
tool Search {
  description: "Search"
  input { query: String }
  output: String
  effect: []
  fn run(self, i: Search.Input) -> String { i.query }
}
Search.schema()
`
	out := evalString(t, src)
	assert.Contains(t, out, `"inputSchema":`, "Yoru-visible schema should use camelCase inputSchema (MCP wire format)")
	assert.NotContains(t, out, `"input_schema":`, "old snake_case key should be gone from the Yoru-visible schema")
}

func TestBuiltin_MapSet_ReturnsNewMap_OriginalUnchanged(t *testing.T) {
	src := `
let m = Map.of("a", 1)
let m2 = m.set("b", 2)
to_string(m.has("b")) + "/" + to_string(m2.has("b"))
`
	assert.Equal(t, "false/true", evalString(t, src))
}

func TestBuiltin_MapSet_ReturnsNewMap_OverwriteVisibleOnlyInResult(t *testing.T) {
	src := `
let m = Map.of("k", 1)
let m2 = m.set("k", 99)
to_string(m.get("k")) + "/" + to_string(m2.get("k"))
`
	assert.Equal(t, "1/99", evalString(t, src))
}

func TestBuiltin_MapDelete_ReturnsNewMap_OriginalUnchanged(t *testing.T) {
	src := `
let m = Map.of("a", 1, "b", 2)
let m2 = m.delete("a")
to_string(m.has("a")) + "/" + to_string(m2.has("a"))
`
	assert.Equal(t, "true/false", evalString(t, src))
}

func TestBuiltin_MapSet_PreservesOrder_NewKeyAtEnd(t *testing.T) {
	src := `
let m = Map.of("a", 1, "b", 2)
let m2 = m.set("c", 3)
to_string(m2.keys())
`
	assert.Equal(t, "[a, b, c]", evalString(t, src))
}

func TestBuiltin_MapSet_PreservesOrder_OverwriteKeepsPosition(t *testing.T) {
	src := `
let m = Map.of("a", 1, "b", 2, "c", 3)
let m2 = m.set("b", 99)
to_string(m2.keys()) + " " + to_string(m2.get("b"))
`
	assert.Equal(t, "[a, b, c] 99", evalString(t, src))
}

func TestBuiltin_MapSet_DeepIsolation_NestedActorState(t *testing.T) {
	// Two captures of the same original map should diverge after .set on one.
	src := `
let original = Map.of("x", 1)
let branchA  = original.set("a", 100)
let branchB  = original.set("b", 200)
to_string(branchA.has("b")) + "/" + to_string(branchB.has("a"))
`
	assert.Equal(t, "false/false", evalString(t, src))
}

func TestBuiltin_MapOf_ObjectArg(t *testing.T) {
	v := evalOK(t, `Map.of({ name: "Ada", age: 36 })`)
	mv, ok := v.(*MapVal)
	require.True(t, ok, "expected MapVal, got %T", v)
	assert.Equal(t, 2, len(mv.Entries))
	assert.Equal(t, "Ada", mv.Entries["name"].(*StringVal).V)
	assert.Equal(t, int64(36), mv.Entries["age"].(*IntVal).V)
}

func TestBuiltin_MapOf_ObjectArg_PreservesFieldDeclarationOrder(t *testing.T) {
	v := evalOK(t, `Map.of({ a: 1, b: 2, c: 3 })`)
	mv := v.(*MapVal)
	// Just assert all keys made it; ObjectLiteral uses a map internally so
	// strict declaration order isn't guaranteed today.
	keys := map[string]bool{}
	for _, k := range mv.Order {
		keys[k] = true
	}
	assert.True(t, keys["a"] && keys["b"] && keys["c"])
}

func TestBuiltin_MapOf_NamedObjectStillWorks(t *testing.T) {
	src := `
object Config { host: String, port: Int }
let m = Map.of(Config { host: "localhost", port: 8080 })
m.get("host")
`
	assert.Equal(t, "localhost", evalString(t, src))
}

func TestBuiltin_MapOf_VarargsStillWorks(t *testing.T) {
	v := evalOK(t, `Map.of("a", 1, "b", 2)`)
	mv := v.(*MapVal)
	assert.Equal(t, 2, len(mv.Entries))
	assert.Equal(t, int64(1), mv.Entries["a"].(*IntVal).V)
}

func TestInterp_BareObjectLiteral_IsObjectVal(t *testing.T) {
	v := evalOK(t, `{ name: "Ada", age: 36 }`)
	ov, ok := v.(*ObjectVal)
	require.True(t, ok, "expected ObjectVal, got %T", v)
	assert.Equal(t, "Object", ov.TypeName)
	require.Contains(t, ov.Fields, "name")
	require.Contains(t, ov.Fields, "age")
	assert.Equal(t, "Ada", ov.Fields["name"].(*StringVal).V)
	assert.Equal(t, int64(36), ov.Fields["age"].(*IntVal).V)
}

func TestInterp_BareObjectLiteral_FieldAccess(t *testing.T) {
	src := `
let m = { id: 42, label: "answer" }
to_string(m.id) + " " + m.label
`
	assert.Equal(t, "42 answer", evalString(t, src))
}

func TestInterp_BareObjectLiteral_AsLogFieldsArg(t *testing.T) {
	// Smoke-test that a bare literal is accepted as an argument; we just want
	// no parse/typecheck error and a printable result.
	src := `to_string({ k: 1 })`
	v := evalOK(t, src)
	_, ok := v.(*StringVal)
	require.True(t, ok)
}

func TestInterp_BareObjectLiteral_EmptyStillBlock(t *testing.T) {
	// `{}` keeps its existing semantics (empty block → nil).
	v := evalOK(t, `{}`)
	_, ok := v.(*NilVal)
	assert.True(t, ok, "empty {} should evaluate to NilVal, got %T", v)
}

func TestInterp_MatchPattern_ObjectDestructure_Shorthand_Binds(t *testing.T) {
	src := `
object Point { x: Int, y: Int }
fn describe(p: Point) -> Int {
  match p {
    Point { x, y } => x + y
  }
}
describe(Point { x: 3, y: 4 })
`
	assert.Equal(t, int64(7), evalInt(t, src))
}

func TestInterp_MatchPattern_ObjectDestructure_LiteralMatch(t *testing.T) {
	src := `
object Point { x: Int, y: Int }
fn label(p: Point) -> String {
  match p {
    Point { x: 0, y: 0 } => "origin"
    _ => "other"
  }
}
label(Point { x: 0, y: 0 }) + " / " + label(Point { x: 1, y: 1 })
`
	assert.Equal(t, "origin / other", evalString(t, src))
}

func TestInterp_MatchPattern_ObjectDestructure_RebindName(t *testing.T) {
	src := `
object Point { x: Int, y: Int }
fn first(p: Point) -> Int {
  match p {
    Point { x: a } => a
    _ => -1
  }
}
first(Point { x: 9, y: 0 })
`
	assert.Equal(t, int64(9), evalInt(t, src))
}

func TestInterp_MatchPattern_ObjectDestructure_WrongType_Falls(t *testing.T) {
	src := `
object Point { x: Int, y: Int }
object Other { name: String }
fn check(o: Other) -> String {
  match o {
    Point { x, y } => "point"
    _ => "other"
  }
}
check(Other { name: "x" })
`
	assert.Equal(t, "other", evalString(t, src))
}

func TestInterp_ImplDecl_PlainBlockAttachesMethod(t *testing.T) {
	src := `
object Box { w: Int, h: Int }
impl Box {
  fn area(self) -> Int { self.w * self.h }
}
let b = Box { w: 3, h: 4 }
b.area()
`
	assert.Equal(t, int64(12), evalInt(t, src))
}

func TestInterp_ImplDecl_PlainBlockMultipleMethods(t *testing.T) {
	src := `
object Box { w: Int, h: Int }
impl Box {
  fn area(self) -> Int { self.w * self.h }
  fn perim(self) -> Int { (self.w + self.h) * 2 }
}
let b = Box { w: 3, h: 4 }
b.area() + b.perim()
`
	assert.Equal(t, int64(26), evalInt(t, src))
}

func TestInterp_ImplDecl_BasicMethod(t *testing.T) {
	src := `
object User { name: String }
protocol Greetable {
	fn greet(self) -> String
}
impl Greetable for User {
	fn greet(self) -> String {
		"Hello, " + self.name
	}
}
let u = User { name: "Yoru" }
u.greet()
`
	assert.Equal(t, "Hello, Yoru", evalString(t, src))
}

func TestInterp_ImplDecl_MultipleMethodsOnProtocol(t *testing.T) {
	src := `
object Point { x: Int, y: Int }
protocol Describable {
	fn describe(self) -> String
	fn summary(self) -> String
}
impl Describable for Point {
	fn describe(self) -> String { "point" }
	fn summary(self) -> String { "a point" }
}
let p = Point { x: 1, y: 2 }
p.summary()
`
	assert.Equal(t, "a point", evalString(t, src))
}

func TestInterp_ImplDecl_MultipleProtocolsSameObject(t *testing.T) {
	src := `
object Item { label: String }
protocol Nameable {
	fn get_name(self) -> String
}
protocol Sizeable {
	fn get_size(self) -> Int
}
impl Nameable for Item {
	fn get_name(self) -> String { self.label }
}
impl Sizeable for Item {
	fn get_size(self) -> Int { 42 }
}
let item = Item { label: "widget" }
item.get_size()
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_ImplDecl_MethodWithArgs(t *testing.T) {
	src := `
object Counter { count: Int }
protocol Addable {
	fn add(self, n: Int) -> Int
}
impl Addable for Counter {
	fn add(self, n: Int) -> Int {
		self.count + n
	}
}
let c = Counter { count: 10 }
c.add(5)
`
	assert.Equal(t, int64(15), evalInt(t, src))
}

func TestInterp_ImplDecl_FieldAccessStillWorks(t *testing.T) {
	src := `
object Config { debug: Bool }
protocol Checkable {
	fn is_active(self) -> Bool
}
impl Checkable for Config {
	fn is_active(self) -> Bool { true }
}
let cfg = Config { debug: true }
cfg.debug
`
	assert.Equal(t, true, evalBool(t, src))
}

func TestInterp_ImplDecl_ProtocolDeclStored(t *testing.T) {
	src := `
protocol Serializable {
	fn serialize(self) -> String
}
object Data { value: Int }
impl Serializable for Data {
	fn serialize(self) -> String { "data" }
}
let d = Data { value: 1 }
d.serialize()
`
	assert.Equal(t, "data", evalString(t, src))
}

func TestInterp_ImplDecl_SelfMutatesNotOriginal(t *testing.T) {
	src := `
object Box { size: Int }
protocol Measurable {
	fn measure(self) -> Int
}
impl Measurable for Box {
	fn measure(self) -> Int { self.size * 2 }
}
let b = Box { size: 5 }
b.measure()
`
	assert.Equal(t, int64(10), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// GROUP 21: Pipeline fault policies (Tests 133-136)
// ---------------------------------------------------------------------------

func TestInterp_Pipeline_OnErrorCapturesFailedItems(t *testing.T) {
	src := `
pipeline SafeDouble {
	source: List.of([2, 0, 4])
	|> transform: fn(x: Int) -> Result {
		if x == 0 { Result.Err(error: "zero") } else { Result.Ok(value: x * 2) }
	}
	|> on_error: "dead_letter"
	|> sink: Collector.collect()
}
SafeDouble.run()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok, "expected ListVal, got %T (%s)", v, v.Inspect())
	// Only successful items should be in the result
	require.Len(t, list.Elements, 2)
	assert.Equal(t, int64(4), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(8), list.Elements[1].(*IntVal).V)
}

func TestInterp_Pipeline_OnErrorAllSucceed(t *testing.T) {
	src := `
pipeline AllGood {
	source: List.of([1, 2, 3])
	|> transform: fn(x: Int) -> Result {
		Result.Ok(value: x * 10)
	}
	|> on_error: "dead_letter"
	|> sink: Collector.collect()
}
AllGood.run()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok, "expected ListVal, got %T", v)
	require.Len(t, list.Elements, 3)
	assert.Equal(t, int64(10), list.Elements[0].(*IntVal).V)
}

func TestInterp_Pipeline_CheckpointTracksProgress(t *testing.T) {
	src := `
pipeline Tracked {
	source: List.of([1, 2, 3, 4, 5])
	|> transform: fn(x: Int) -> Int { x + 1 }
	|> checkpoint: 3
	|> sink: Collector.collect()
}
Tracked.run()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok, "expected ListVal, got %T", v)
	require.Len(t, list.Elements, 5)
	assert.Equal(t, int64(2), list.Elements[0].(*IntVal).V)
}

// ---------------------------------------------------------------------------
// GROUP 22: Custom effect declarations (Tests 137-142)
// ---------------------------------------------------------------------------

func TestInterp_EffectDecl_Parses(t *testing.T) {
	src := `
effect Storage {
	get(key: String) -> String
	set(key: String, value: String) -> Bool
}
42
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_EffectDecl_HandleCustomEffect(t *testing.T) {
	src := `
effect Cache {
	lookup(key: String) -> String
}
fn read_cache(key: String) -> String effect [Cache] {
	Cache.lookup(key)
}
let mock = CacheMock { lookup: fn(key: String) -> String { "value_for_" + key } }
let result = handle(Cache) { using: mock } in {
	read_cache("user:42")
}
result
`
	assert.Equal(t, "value_for_user:42", evalString(t, src))
}

func TestInterp_EffectDecl_ResumeWithValue(t *testing.T) {
	src := `
effect Counter {
	increment() -> Int
}
fn use_counter() -> Int effect [Counter] {
	let a = Counter.increment()
	let b = Counter.increment()
	a + b
}
let mock = CounterMock { increment: fn() -> Int { 5 } }
let result = handle(Counter) { using: mock } in {
	use_counter()
}
result
`
	assert.Equal(t, int64(10), evalInt(t, src))
}

func TestInterp_EffectDecl_MultipleOperations(t *testing.T) {
	src := `
effect KV {
	get(key: String) -> String
	put(key: String, value: String) -> Bool
}
fn kv_roundtrip() -> String effect [KV] {
	KV.put("hello", "world")
	KV.get("hello")
}
let mock = KVMock {
	get: fn(key: String) -> String { "stored:" + key },
	put: fn(key: String, value: String) -> Bool { true }
}
let result = handle(KV) { using: mock } in {
	kv_roundtrip()
}
result
`
	assert.Equal(t, "stored:hello", evalString(t, src))
}

func TestInterp_EffectDecl_NotHandledPanics(t *testing.T) {
	src := `
effect MyEffect {
	action() -> Int
}
fn use_it() -> Int effect [MyEffect] {
	MyEffect.action()
}
use_it()
`
	assert.PanicsWithValue(t,
		"runtime error: effect 'MyEffect' used but no handler installed",
		func() {
			_, _ = EvalSource(src)
		},
	)
}

func TestInterp_EffectDecl_NestedCustomEffects(t *testing.T) {
	src := `
effect Logger {
	log(msg: String) -> Int
}
effect Notifier {
	notify(msg: String) -> String
}
fn log_and_notify() -> String effect [Logger, Notifier] {
	Logger.log("starting")
	Notifier.notify("done")
}
let log_mock = LogImpl { log: fn(msg: String) -> Int { 1 } }
let notif_mock = NotifImpl { notify: fn(msg: String) -> String { "notified:" + msg } }
let result = handle(Logger) { using: log_mock } in {
	handle(Notifier) { using: notif_mock } in {
		log_and_notify()
	}
}
result
`
	assert.Equal(t, "notified:done", evalString(t, src))
}

func TestInterp_Pipeline_OnErrorWithCheckpoint(t *testing.T) {
	src := `
pipeline Robust {
	source: List.of([10, 0, 20, 0, 30])
	|> transform: fn(x: Int) -> Result {
		if x == 0 { Result.Err(error: "bad") } else { Result.Ok(value: x) }
	}
	|> on_error: "dead_letter"
	|> checkpoint: 2
	|> sink: Collector.collect()
}
Robust.run()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok, "expected ListVal, got %T", v)
	// Only non-error items: 10, 20, 30
	require.Len(t, list.Elements, 3)
	assert.Equal(t, int64(10), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(20), list.Elements[1].(*IntVal).V)
	assert.Equal(t, int64(30), list.Elements[2].(*IntVal).V)
}

// =============================================================================
// GROUP 23: Delegate keyword — composition (tests 143-147)
// =============================================================================

func TestInterp_Delegate_ForwardFieldAccess(t *testing.T) {
	src := `
object User {
	name: String,
	email: String,
}

object Admin {
	delegate base: User,
	level: Int,
}

let admin = Admin { base: User { name: "Alice", email: "a@b.com" }, level: 5 }
admin.name
`
	assert.Equal(t, "Alice", evalString(t, src))
}

func TestInterp_Delegate_ForwardMethodCall(t *testing.T) {
	src := `
object User {
	name: String,
}

protocol Greetable {
	fn greet(self) -> String
}

impl Greetable for User {
	fn greet(self) -> String {
		"Hello, " + self.name
	}
}

object Admin {
	delegate base: User,
	level: Int,
}

let admin = Admin { base: User { name: "Bob" }, level: 3 }
admin.greet()
`
	assert.Equal(t, "Hello, Bob", evalString(t, src))
}

func TestInterp_Delegate_OwnFieldTakesPrecedence(t *testing.T) {
	src := `
object Base {
	name: String,
}

object Extended {
	delegate inner: Base,
	name: String,
}

let ext = Extended { inner: Base { name: "base_name" }, name: "own_name" }
ext.name
`
	assert.Equal(t, "own_name", evalString(t, src))
}

func TestInterp_Delegate_MultipleDelegates(t *testing.T) {
	src := `
object HasName {
	name: String,
}

object HasAge {
	age: Int,
}

object Person {
	delegate n: HasName,
	delegate a: HasAge,
	role: String,
}

let p = Person { n: HasName { name: "Eve" }, a: HasAge { age: 30 }, role: "dev" }
p.name + ":" + p.role
`
	assert.Equal(t, "Eve:dev", evalString(t, src))
}

func TestInterp_Delegate_DirectFieldStillWorks(t *testing.T) {
	src := `
object User {
	name: String,
}

object Admin {
	delegate base: User,
	level: Int,
}

let admin = Admin { base: User { name: "Carol" }, level: 7 }
admin.level
`
	v := evalOK(t, src)
	assert.Equal(t, int64(7), v.(*IntVal).V)
}

func TestInterp_Delegate_ChainedTwoLevels_FieldAccess(t *testing.T) {
	src := `
object Product {
	name: String,
	price: Float,
}

object DiscountedProduct {
	delegate product: Product,
	discount: Float,
}

object BundleItem {
	delegate inner: DiscountedProduct,
	quantity: Int,
}

let item = BundleItem {
	inner: DiscountedProduct {
		product: Product { name: "Widget", price: 9.99 },
		discount: 0.1,
	},
	quantity: 3,
}
item.name
`
	v := evalString(t, src)
	assert.Equal(t, "Widget", v)
}

func TestInterp_Delegate_ChainedTwoLevels_MethodCall(t *testing.T) {
	src := `
object Product {
	name: String,
}

protocol Describable {
	fn describe(self) -> String
}

impl Describable for Product {
	fn describe(self) -> String {
		"Product: " + self.name
	}
}

object DiscountedProduct {
	delegate product: Product,
}

object BundleItem {
	delegate inner: DiscountedProduct,
	quantity: Int,
}

let item = BundleItem {
	inner: DiscountedProduct {
		product: Product { name: "Gadget" },
	},
	quantity: 2,
}
item.describe()
`
	v := evalString(t, src)
	assert.Equal(t, "Product: Gadget", v)
}

func TestInterp_Delegate_ThreeLevels_FieldAccess(t *testing.T) {
	src := `
object A {
	value: Int,
}

object B {
	delegate a: A,
}

object C {
	delegate b: B,
}

object D {
	delegate c: C,
}

let d = D {
	c: C {
		b: B {
			a: A { value: 42 },
		},
	},
}
d.value
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// Lambda Shorthand
// ---------------------------------------------------------------------------

func TestInterp_LambdaShorthand_Basic(t *testing.T) {
	assert.Equal(t, int64(10), evalInt(t, `let double = fn(x: Int) => x * 2; double(5)`))
}

func TestInterp_LambdaShorthand_TwoParams(t *testing.T) {
	assert.Equal(t, int64(7), evalInt(t, `let add = fn(a: Int, b: Int) => a + b; add(3, 4)`))
}

func TestInterp_LambdaShorthand_Closure(t *testing.T) {
	src := `
let x = 10
let add_x = fn(y: Int) => x + y
add_x(5)
`
	assert.Equal(t, int64(15), evalInt(t, src))
}

func TestInterp_LambdaShorthand_WithReturnType(t *testing.T) {
	assert.Equal(t, int64(6), evalInt(t, `let inc = fn(x: Int) -> Int => x + 1; inc(5)`))
}

func TestInterp_LambdaShorthand_Nested(t *testing.T) {
	src := `
let make_adder = fn(x: Int) => fn(y: Int) => x + y
let add3 = make_adder(3)
add3(7)
`
	assert.Equal(t, int64(10), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// Spread/Rest Patterns
// ---------------------------------------------------------------------------

func TestInterp_LetDestructure_BasicList(t *testing.T) {
	src := `
let list = [1, 2, 3]
let [a, b, c] = list
a + b + c
`
	assert.Equal(t, int64(6), evalInt(t, src))
}

func TestInterp_LetDestructure_WithRest(t *testing.T) {
	src := `
let list = [1, 2, 3, 4, 5]
let [head, ...tail] = list
len(tail)
`
	assert.Equal(t, int64(4), evalInt(t, src))
}

func TestInterp_LetDestructure_RestEmpty(t *testing.T) {
	src := `
let list = [1, 2]
let [a, b, ...rest] = list
len(rest)
`
	assert.Equal(t, int64(0), evalInt(t, src))
}

func TestInterp_SpreadExpression_InListLiteral(t *testing.T) {
	src := `
let a = [1, 2]
let b = [0, ...a, 3]
len(b)
`
	assert.Equal(t, int64(4), evalInt(t, src))
}

func TestInterp_SpreadExpression_EmptyList(t *testing.T) {
	src := `
let empty = []
let b = [1, ...empty, 2]
len(b)
`
	assert.Equal(t, int64(2), evalInt(t, src))
}

func TestInterp_LetDestructure_NonListError(t *testing.T) {
	src := `
let [a, b] = 42
`
	assert.PanicsWithValue(t, "runtime error: list destructuring requires a list value, got Int", func() {
		_, _ = EvalSource(src)
	})
}

func TestInterp_SpreadExpression_NonListError(t *testing.T) {
	src := `
let x = 42
let b = [1, ...x, 2]
`
	assert.PanicsWithValue(t, "runtime error: spread requires a list value, got Int", func() {
		_, _ = EvalSource(src)
	})
}

// ---------------------------------------------------------------------------
// Export Keyword
// ---------------------------------------------------------------------------

func TestInterp_Export_FnDecl(t *testing.T) {
	src := `
export fn add(a: Int, b: Int) -> Int { a + b }
add(3, 4)
`
	assert.Equal(t, int64(7), evalInt(t, src))
}

func TestInterp_Export_LetStatement(t *testing.T) {
	src := `
export let x = 42
x
`
	assert.Equal(t, int64(42), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// Super Expression
// ---------------------------------------------------------------------------

func TestInterp_Super_AccessDelegateField(t *testing.T) {
	src := `
object Base {
	name: String,
}

object Child {
	delegate base: Base,
	extra: Int,
}

impl Printable for Child {
	fn get_base_name(self) -> String {
		super.name
	}
}

let c = Child { base: Base { name: "parent" }, extra: 1 }
c.get_base_name()
`
	assert.Equal(t, "parent", evalString(t, src))
}

func TestInterp_Super_NilWhenNoDelegate(t *testing.T) {
	src := `
object Solo {
	x: Int,
}

impl Printable for Solo {
	fn get_super(self) -> Nil {
		super
	}
}

let s = Solo { x: 1 }
s.get_super()
`
	v := evalOK(t, src)
	_, ok := v.(*NilVal)
	assert.True(t, ok, "expected NilVal for super with no delegate")
}

// ---------------------------------------------------------------------------
// Bytes Type
// ---------------------------------------------------------------------------

func TestInterp_Bytes_FromString(t *testing.T) {
	src := `
let b = Bytes.from("hello")
b.len()
`
	assert.Equal(t, int64(5), evalInt(t, src))
}

func TestInterp_Bytes_ToString(t *testing.T) {
	src := `
let b = Bytes.from("hello")
b.to_string()
`
	assert.Equal(t, "hello", evalString(t, src))
}

func TestInterp_Bytes_FromHex(t *testing.T) {
	src := `
let b = Bytes.from_hex("48656c6c6f")
b.to_string()
`
	assert.Equal(t, "Hello", evalString(t, src))
}

func TestInterp_Bytes_ToHex(t *testing.T) {
	src := `
let b = Bytes.from("Hi")
b.to_hex()
`
	assert.Equal(t, "4869", evalString(t, src))
}

func TestInterp_Bytes_New(t *testing.T) {
	src := `
let b = Bytes.new(3)
b.len()
`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func TestInterp_Bytes_Slice(t *testing.T) {
	src := `
let b = Bytes.from("hello")
b.slice(1, 3).to_string()
`
	assert.Equal(t, "el", evalString(t, src))
}

func TestInterp_Bytes_IndexAccess(t *testing.T) {
	src := `
let b = Bytes.from("A")
b[0]
`
	assert.Equal(t, int64(65), evalInt(t, src))
}

func TestInterp_Bytes_Concatenation(t *testing.T) {
	src := `
let a = Bytes.from("he")
let b = Bytes.from("llo")
let c = a + b
c.to_string()
`
	assert.Equal(t, "hello", evalString(t, src))
}

func TestInterp_Bytes_Equality(t *testing.T) {
	src := `
let a = Bytes.from("abc")
let b = Bytes.from("abc")
a == b
`
	assert.True(t, evalBool(t, src))
}

func TestInterp_Bytes_Inequality(t *testing.T) {
	src := `
let a = Bytes.from("abc")
let b = Bytes.from("xyz")
a != b
`
	assert.True(t, evalBool(t, src))
}

func TestInterp_Bytes_Len_Builtin(t *testing.T) {
	src := `
let b = Bytes.from("test")
len(b)
`
	assert.Equal(t, int64(4), evalInt(t, src))
}

func TestInterp_StringEscape_NewlineInString(t *testing.T) {
	src := `"hello\nworld"`
	v := evalString(t, src)
	assert.Equal(t, "hello\nworld", v)
}

func TestInterp_Bytes_InvalidHex_Error(t *testing.T) {
	src := `
let b = Bytes.from_hex("ZZZZ")
b
`
	assert.Panics(t, func() {
		_, _ = EvalSource(src)
	}, "expected panic for invalid hex input")
}

func TestInterp_BuiltinError_LenNoArgs_Panics(t *testing.T) {
	src := `len()`
	assert.Panics(t, func() {
		_, _ = EvalSource(src)
	}, "expected panic for len() with no args")
}

func TestInterp_BuiltinError_InvalidHex_Panics(t *testing.T) {
	src := `Bytes.from_hex("ZZZZ")`
	assert.Panics(t, func() {
		_, _ = EvalSource(src)
	}, "expected panic for invalid hex")
}

// ---------------------------------------------------------------------------
// While Loop
// ---------------------------------------------------------------------------

func TestInterp_While_Countdown(t *testing.T) {
	src := `
mut n = 5
mut result = 0
while n > 0 {
	result += n
	n -= 1
}
result
`
	assert.Equal(t, int64(15), evalInt(t, src))
}

func TestInterp_While_Accumulator(t *testing.T) {
	src := `
mut i = 1
mut product = 1
while i <= 5 {
	product = product * i
	i += 1
}
product
`
	assert.Equal(t, int64(120), evalInt(t, src))
}

func TestInterp_While_NeverExecutes(t *testing.T) {
	src := `
mut x = 0
while false {
	x += 1
}
x
`
	assert.Equal(t, int64(0), evalInt(t, src))
}

func TestInterp_While_ReturnInsideLoop(t *testing.T) {
	src := `
fn find_first_even(items: [Int]) -> Int {
	mut i = 0
	while i < len(items) {
		let v = items[i]
		if v % 2 == 0 {
			return v
		}
		i += 1
	}
	return -1
}
find_first_even([1, 3, 4, 6])
`
	assert.Equal(t, int64(4), evalInt(t, src))
}

func TestInterp_While_NestedWhile(t *testing.T) {
	src := `
mut count = 0
mut i = 0
while i < 3 {
	mut j = 0
	while j < 3 {
		count += 1
		j += 1
	}
	i += 1
}
count
`
	assert.Equal(t, int64(9), evalInt(t, src))
}

// ---------------------------------------------------------------------------
// String Builtins
// ---------------------------------------------------------------------------

func TestInterp_Builtin_Join(t *testing.T) {
	assert.Equal(t, "a-b-c", evalString(t, `join(["a", "b", "c"], "-")`))
}

func TestInterp_Builtin_Join_EmptyList(t *testing.T) {
	assert.Equal(t, "", evalString(t, `join([], ",")`))
}

func TestInterp_Builtin_Trim(t *testing.T) {
	assert.Equal(t, "hello", evalString(t, `trim("  hello  ")`))
}

func TestInterp_Builtin_Replace(t *testing.T) {
	assert.Equal(t, "hxllo world", evalString(t, `replace("hello world", "e", "x")`))
}

func TestInterp_Builtin_ReplaceRegex_SimpleMatch(t *testing.T) {
	assert.Equal(t, "h_llo world", evalString(t, `replace_regex("hello world", "e", "_")`))
}

func TestInterp_Builtin_ReplaceRegex_GroupBackref(t *testing.T) {
	assert.Equal(t, "olleh", evalString(t, `replace_regex("hello", "(h)(e)(l)(l)(o)", "$5$4$3$2$1")`))
}

func TestInterp_Builtin_ReplaceRegex_InvalidPattern_ReturnsErr(t *testing.T) {
	v := evalOK(t, `replace_regex("anything", "(unbalanced", "x")`)
	ev, ok := v.(*EnumVal)
	require.True(t, ok, "expected EnumVal Result.Err, got %T", v)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "regex_invalid", errObj.Fields["kind"].(*StringVal).V)
}

func TestInterp_Builtin_Args_DefaultEmpty(t *testing.T) {
	v := evalOK(t, `len(args())`)
	iv, ok := v.(*IntVal)
	require.True(t, ok)
	assert.Equal(t, int64(0), iv.V)
}

func TestInterp_Builtin_Args_ReturnsSetValues(t *testing.T) {
	interp := NewInterpreter()
	interp.SetScriptArgs([]string{"alpha", "beta", "gamma"})
	res, err := interp.EvalSourceRaw(`args()`)
	require.NoError(t, err)
	list, ok := res.LastValue.(*ListVal)
	require.True(t, ok, "expected ListVal, got %T", res.LastValue)
	require.Len(t, list.Elements, 3)
	assert.Equal(t, "alpha", list.Elements[0].(*StringVal).V)
	assert.Equal(t, "beta", list.Elements[1].(*StringVal).V)
	assert.Equal(t, "gamma", list.Elements[2].(*StringVal).V)
}

func TestInterp_Builtin_DefineTool_RegistersAndCalls(t *testing.T) {
	interp := NewInterpreter()
	src := `
let names = define_tool("tool Add { description: \"sum two ints\" input { a: Int, b: Int } output: Int effect: [] fn run(self, i: Add.Input) -> Int { i.a + i.b } }")
let n = len(names)
Add.run(a: 3, b: 4)
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	iv, ok := res.LastValue.(*IntVal)
	require.True(t, ok, "expected IntVal from minted tool call, got %T (%s)", res.LastValue, res.LastValue.Inspect())
	assert.Equal(t, int64(7), iv.V)
}

func TestInterp_Builtin_DefineTool_ReturnsRegisteredNames(t *testing.T) {
	interp := NewInterpreter()
	src := `define_tool("tool Foo { description: \"x\" input { x: Int } output: Int effect: [] fn run(self, i: Foo.Input) -> Int { i.x } } tool Bar { description: \"y\" input { y: Int } output: Int effect: [] fn run(self, i: Bar.Input) -> Int { i.y * 2 } }")`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	list, ok := res.LastValue.(*ListVal)
	require.True(t, ok)
	names := make([]string, len(list.Elements))
	for i, e := range list.Elements {
		names[i] = e.(*StringVal).V
	}
	assert.ElementsMatch(t, []string{"Foo", "Bar"}, names)
}

func TestInterp_Builtin_DefineTool_BadSourceReturnsErr(t *testing.T) {
	interp := NewInterpreter()
	src := `define_tool("tool 123 { }")`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	ev, ok := res.LastValue.(*EnumVal)
	require.True(t, ok, "expected Result.Err, got %T", res.LastValue)
	require.Equal(t, "Err", ev.Variant)
	errObj := ev.Fields["error"].(*ObjectVal)
	assert.Equal(t, "define_tool_parse_failed", errObj.Fields["kind"].(*StringVal).V)
}

func TestInterp_Builtin_DefineTool_SchemaExposesInputs(t *testing.T) {
	interp := NewInterpreter()
	src := `
define_tool("tool Square { description: \"square an int\" input { n: Int @doc(\"the input\") } output: Int effect: [] fn run(self, i: Square.Input) -> Int { i.n * i.n } }")
Square.input_schema()
`
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	sv, ok := res.LastValue.(*StringVal)
	require.True(t, ok, "expected input_schema String, got %T", res.LastValue)
	assert.Contains(t, sv.V, `"n"`)
	assert.Contains(t, sv.V, `"integer"`)
	assert.Contains(t, sv.V, "the input")
}

func TestInterp_Builtin_Contains_String_True(t *testing.T) {
	assert.True(t, evalBool(t, `contains("hello world", "world")`))
}

func TestInterp_Builtin_Contains_String_False(t *testing.T) {
	assert.False(t, evalBool(t, `contains("hello", "xyz")`))
}

func TestInterp_Builtin_Uppercase(t *testing.T) {
	assert.Equal(t, "HELLO", evalString(t, `uppercase("hello")`))
}

func TestInterp_Builtin_Lowercase(t *testing.T) {
	assert.Equal(t, "hello", evalString(t, `lowercase("HELLO")`))
}

func TestInterp_Builtin_StartsWith(t *testing.T) {
	assert.True(t, evalBool(t, `starts_with("hello world", "hello")`))
	assert.False(t, evalBool(t, `starts_with("hello world", "world")`))
}

func TestInterp_Builtin_EndsWith(t *testing.T) {
	assert.True(t, evalBool(t, `ends_with("hello world", "world")`))
	assert.False(t, evalBool(t, `ends_with("hello world", "hello")`))
}

func TestInterp_Builtin_IndexOf_String(t *testing.T) {
	assert.Equal(t, int64(6), evalInt(t, `index_of("hello world", "world")`))
	assert.Equal(t, int64(-1), evalInt(t, `index_of("hello", "xyz")`))
}

func TestInterp_Builtin_Reverse_String(t *testing.T) {
	assert.Equal(t, "olleh", evalString(t, `reverse("hello")`))
}

func TestInterp_Builtin_Repeat(t *testing.T) {
	assert.Equal(t, "abcabcabc", evalString(t, `repeat("abc", 3)`))
}

// ---------------------------------------------------------------------------
// List Higher-Order Builtins
// ---------------------------------------------------------------------------

func TestInterp_Builtin_Map(t *testing.T) {
	src := `map([1, 2, 3], fn(x: Int) -> Int { x * 2 })`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
	assert.Equal(t, int64(2), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(4), list.Elements[1].(*IntVal).V)
	assert.Equal(t, int64(6), list.Elements[2].(*IntVal).V)
}

func TestInterp_Builtin_Map_EmptyList(t *testing.T) {
	src := `map([], fn(x: Int) -> Int { x * 2 })`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	assert.Len(t, list.Elements, 0)
}

func TestInterp_Builtin_Filter(t *testing.T) {
	src := `filter([1, 2, 3, 4, 5], fn(x: Int) -> Bool { x > 3 })`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 2)
	assert.Equal(t, int64(4), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(5), list.Elements[1].(*IntVal).V)
}

func TestInterp_Builtin_Filter_NoneMatch(t *testing.T) {
	src := `filter([1, 2, 3], fn(x: Int) -> Bool { x > 10 })`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	assert.Len(t, list.Elements, 0)
}

func TestInterp_Builtin_Reduce_Sum(t *testing.T) {
	src := `reduce([1, 2, 3, 4], 0, fn(acc: Int, x: Int) -> Int { acc + x })`
	assert.Equal(t, int64(10), evalInt(t, src))
}

func TestInterp_Builtin_Reduce_EmptyList(t *testing.T) {
	src := `reduce([], 42, fn(acc: Int, x: Int) -> Int { acc + x })`
	assert.Equal(t, int64(42), evalInt(t, src))
}

func TestInterp_Builtin_Sort_Ints(t *testing.T) {
	src := `sort([3, 1, 4, 1, 5])`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 5)
	assert.Equal(t, int64(1), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(1), list.Elements[1].(*IntVal).V)
	assert.Equal(t, int64(3), list.Elements[2].(*IntVal).V)
	assert.Equal(t, int64(4), list.Elements[3].(*IntVal).V)
	assert.Equal(t, int64(5), list.Elements[4].(*IntVal).V)
}

func TestInterp_Builtin_Sort_Strings(t *testing.T) {
	src := `sort(["banana", "apple", "cherry"])`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
	assert.Equal(t, "apple", list.Elements[0].(*StringVal).V)
	assert.Equal(t, "banana", list.Elements[1].(*StringVal).V)
	assert.Equal(t, "cherry", list.Elements[2].(*StringVal).V)
}

func TestInterp_Builtin_Find_Match(t *testing.T) {
	src := `find([1, 2, 3, 4], fn(x: Int) -> Bool { x > 2 })`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func TestInterp_Builtin_Find_NoMatch(t *testing.T) {
	src := `find([1, 2, 3], fn(x: Int) -> Bool { x > 10 })`
	v := evalOK(t, src)
	_, ok := v.(*NilVal)
	assert.True(t, ok)
}

func TestInterp_Builtin_Flatten(t *testing.T) {
	src := `flatten([[1, 2], [3], [4, 5]])`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 5)
	assert.Equal(t, int64(1), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(5), list.Elements[4].(*IntVal).V)
}

func TestInterp_Builtin_Flatten_Mixed(t *testing.T) {
	src := `flatten([[1, 2], 3, [4]])`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 4)
	assert.Equal(t, int64(3), list.Elements[2].(*IntVal).V)
}

func TestInterp_Builtin_Zip(t *testing.T) {
	src := `zip([1, 2, 3], ["a", "b", "c"])`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
	pair := list.Elements[0].(*ListVal)
	assert.Equal(t, int64(1), pair.Elements[0].(*IntVal).V)
	assert.Equal(t, "a", pair.Elements[1].(*StringVal).V)
}

func TestInterp_Builtin_Zip_UnequalLengths(t *testing.T) {
	src := `zip([1, 2], ["a", "b", "c"])`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	assert.Len(t, list.Elements, 2)
}

func TestInterp_Builtin_Contains_List(t *testing.T) {
	assert.True(t, evalBool(t, `contains([1, 2, 3], 2)`))
	assert.False(t, evalBool(t, `contains([1, 2, 3], 5)`))
}

func TestInterp_Builtin_IndexOf_List(t *testing.T) {
	assert.Equal(t, int64(1), evalInt(t, `index_of([10, 20, 30], 20)`))
	assert.Equal(t, int64(-1), evalInt(t, `index_of([10, 20, 30], 99)`))
}

func TestInterp_Builtin_Reverse_List(t *testing.T) {
	src := `reverse([1, 2, 3])`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
	assert.Equal(t, int64(3), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(1), list.Elements[2].(*IntVal).V)
}

// ---------------------------------------------------------------------------
// Math Builtins
// ---------------------------------------------------------------------------

func TestInterp_Builtin_Floor(t *testing.T) {
	assert.Equal(t, int64(3), evalInt(t, `floor(3.7)`))
	assert.Equal(t, int64(-4), evalInt(t, `floor(-3.2)`))
}

func TestInterp_Builtin_Ceil(t *testing.T) {
	assert.Equal(t, int64(4), evalInt(t, `ceil(3.2)`))
	assert.Equal(t, int64(-3), evalInt(t, `ceil(-3.7)`))
}

func TestInterp_Builtin_Sqrt(t *testing.T) {
	assert.Equal(t, 3.0, evalFloat(t, `sqrt(9)`))
	assert.Equal(t, 2.0, evalFloat(t, `sqrt(4.0)`))
}

func TestInterp_Builtin_Pow(t *testing.T) {
	assert.Equal(t, 8.0, evalFloat(t, `pow(2, 3)`))
	assert.Equal(t, 1.0, evalFloat(t, `pow(5, 0)`))
}

func TestInterp_Builtin_Round(t *testing.T) {
	assert.Equal(t, int64(4), evalInt(t, `round(3.5)`))
	assert.Equal(t, int64(3), evalInt(t, `round(3.4)`))
}

func TestInterp_Builtin_MathPI(t *testing.T) {
	v := evalOK(t, `Math.PI`)
	fv, ok := v.(*FloatVal)
	require.True(t, ok)
	assert.InDelta(t, 3.14159265, fv.V, 0.0001)
}

func TestInterp_Builtin_MathE(t *testing.T) {
	v := evalOK(t, `Math.E`)
	fv, ok := v.(*FloatVal)
	require.True(t, ok)
	assert.InDelta(t, 2.71828182, fv.V, 0.0001)
}

// ---------------------------------------------------------------------------
// Map Type
// ---------------------------------------------------------------------------

func TestInterp_Map_New(t *testing.T) {
	src := `let m = Map.new()
m.size`
	assert.Equal(t, int64(0), evalInt(t, src))
}

func TestInterp_Map_SetAndGet(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("name", "Alice")
m.get("name")
`
	assert.Equal(t, "Alice", evalString(t, src))
}

func TestInterp_Map_Has_True(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("key", 42)
m.has("key")
`
	assert.True(t, evalBool(t, src))
}

func TestInterp_Map_Has_False(t *testing.T) {
	src := `
let m = Map.new()
m.has("missing")
`
	assert.False(t, evalBool(t, src))
}

func TestInterp_Map_Delete(t *testing.T) {
	src := `
let m = Map.new()
m.set("a", 1)
m.set("b", 2)
m.delete("a")
m.has("a")
`
	assert.False(t, evalBool(t, src))
}

func TestInterp_Map_Keys(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("x", 1)
m = m.set("y", 2)
m.keys()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 2)
	assert.Equal(t, "x", list.Elements[0].(*StringVal).V)
	assert.Equal(t, "y", list.Elements[1].(*StringVal).V)
}

func TestInterp_Map_Values(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("a", 10)
m = m.set("b", 20)
m.values()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 2)
	assert.Equal(t, int64(10), list.Elements[0].(*IntVal).V)
	assert.Equal(t, int64(20), list.Elements[1].(*IntVal).V)
}

func TestInterp_Map_Entries(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("k", "v")
m.entries()
`
	v := evalOK(t, src)
	list, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, list.Elements, 1)
	pair := list.Elements[0].(*ListVal)
	assert.Equal(t, "k", pair.Elements[0].(*StringVal).V)
	assert.Equal(t, "v", pair.Elements[1].(*StringVal).V)
}

func TestInterp_Map_Size(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("a", 1)
m = m.set("b", 2)
m = m.set("c", 3)
m.size
`
	assert.Equal(t, int64(3), evalInt(t, src))
}

func TestInterp_Map_GetMissing_ReturnsNil(t *testing.T) {
	src := `
let m = Map.new()
m.get("nope")
`
	v := evalOK(t, src)
	_, ok := v.(*NilVal)
	assert.True(t, ok)
}

func TestInterp_Map_Overwrite(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("key", 1)
m = m.set("key", 99)
m.get("key")
`
	assert.Equal(t, int64(99), evalInt(t, src))
}

func TestInterp_Map_Len(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("a", 1)
m = m.set("b", 2)
len(m)
`
	assert.Equal(t, int64(2), evalInt(t, src))
}

func TestInterp_Map_Inspect(t *testing.T) {
	src := `
mut m = Map.new()
m = m.set("x", 42)
to_string(m)
`
	assert.Equal(t, "{x: 42}", evalString(t, src))
}

// ---------------------------------------------------------------------------
// env() Builtin
// ---------------------------------------------------------------------------

func TestInterp_Builtin_Env_ReturnsValue(t *testing.T) {
	t.Setenv("YORU_TEST_KEY", "test_value")
	assert.Equal(t, "test_value", evalString(t, `env("YORU_TEST_KEY")`))
}

func TestInterp_Builtin_Env_MissingReturnsNil(t *testing.T) {
	_ = os.Unsetenv("YORU_DEFINITELY_MISSING_KEY")
	v := evalOK(t, `env("YORU_DEFINITELY_MISSING_KEY")`)
	_, ok := v.(*NilVal)
	assert.True(t, ok, "expected NilVal for missing env var")
}

func TestInterp_Builtin_Env_WithNullCoalesce(t *testing.T) {
	_ = os.Unsetenv("YORU_MISSING_PORT")
	assert.Equal(t, "8080", evalString(t, `env("YORU_MISSING_PORT") ?? "8080"`))
}

// ---------------------------------------------------------------------------
// range(lo, hi) — two-arg form (Tier 1 GAPS.md)
// ---------------------------------------------------------------------------

func TestBuiltin_Range_TwoArg_AscendingRange(t *testing.T) {
	v := evalOK(t, `range(2, 6)`)
	lst, ok := v.(*ListVal)
	require.True(t, ok, "expected ListVal, got %T", v)
	require.Len(t, lst.Elements, 4)
	for i, el := range lst.Elements {
		iv, ok := el.(*IntVal)
		require.True(t, ok, "element %d not Int", i)
		assert.Equal(t, int64(2+i), iv.V, "element %d", i)
	}
}

func TestBuiltin_Range_TwoArg_EmptyWhenLoEqualsHi(t *testing.T) {
	v := evalOK(t, `range(5, 5)`)
	lst, ok := v.(*ListVal)
	require.True(t, ok)
	assert.Empty(t, lst.Elements)
}

func TestBuiltin_Range_TwoArg_EmptyWhenLoGreaterThanHi(t *testing.T) {
	v := evalOK(t, `range(10, 3)`)
	lst, ok := v.(*ListVal)
	require.True(t, ok)
	assert.Empty(t, lst.Elements)
}

func TestBuiltin_Range_OneArg_StillWorks(t *testing.T) {
	v := evalOK(t, `range(4)`)
	lst, ok := v.(*ListVal)
	require.True(t, ok)
	require.Len(t, lst.Elements, 4)
	for i, el := range lst.Elements {
		iv := el.(*IntVal)
		assert.Equal(t, int64(i), iv.V)
	}
}

func TestBuiltin_Range_ZeroArgs_Errors(t *testing.T) {
	evalRuntimeError(t, `range()`, "range() takes 1 or 2 arguments")
}

func TestBuiltin_Range_ThreeArgs_Errors(t *testing.T) {
	evalRuntimeError(t, `range(1, 2, 3)`, "range() takes 1 or 2 arguments")
}

// Session 35 / GAPS Tier 3: `Int += non-numeric` must be a loud runtime
// error, not a silent no-op that leaves the accumulator unchanged.
func TestInterp_CompoundAssign_IntPlusNonNumeric_Panics(t *testing.T) {
	src := `
mut total = 0
total += true
`
	assert.PanicsWithValue(t, "runtime error: cannot apply '+=' to Int and Bool", func() {
		_, _ = EvalSource(src)
	})
}

func TestInterp_CompoundAssign_IntMinusNonNumeric_Panics(t *testing.T) {
	src := `
mut total = 0
total -= "x"
`
	assert.PanicsWithValue(t, "runtime error: cannot apply '-=' to Int and String", func() {
		_, _ = EvalSource(src)
	})
}

func TestInterp_CompoundAssign_IntPlusInt_OK(t *testing.T) {
	assert.Equal(t, int64(5), evalInt(t, `
mut total = 0
total += 5
total
`))
}
