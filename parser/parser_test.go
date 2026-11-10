package parser

import (
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func requireNoErrors(t *testing.T, p *Parser) {
	t.Helper()
	if len(p.Errors()) > 0 {
		for _, e := range p.Errors() {
			t.Errorf("parser error: %s", e)
		}
		t.FailNow()
	}
}

func parseProgramNoErrors(t *testing.T, input string) *Program {
	t.Helper()
	l := lexer.New(input)
	p := New(l)
	prog := p.ParseProgram()
	require.NotNil(t, prog)
	requireNoErrors(t, p)
	return prog
}

// findFnDecl finds the top-level FnDecl named `name` in prog.
func findFnDecl(t *testing.T, prog *Program, name string) *FnDecl {
	t.Helper()
	for _, s := range prog.Statements {
		if fn, ok := s.(*FnDecl); ok && fn.Name == name {
			return fn
		}
	}
	t.Fatalf("FnDecl %q not found", name)
	return nil
}

// findMatchInBlock returns the first MatchExpression inside the block body.
func findMatchInBlock(t *testing.T, block *BlockExpression) *MatchExpression {
	t.Helper()
	for _, s := range block.Statements {
		if es, ok := s.(*ExpressionStatement); ok {
			if m, ok := es.Expression.(*MatchExpression); ok {
				return m
			}
		}
	}
	t.Fatalf("no MatchExpression in block")
	return nil
}

// ---------------------------------------------------------------------------
// Group 1: Object Declarations (Tests 1–6)
// ---------------------------------------------------------------------------

func TestParser_ObjectDecl_SingleField(t *testing.T) {
	input := `object Point { x: Int }`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	obj, ok := prog.Statements[0].(*ObjectDecl)
	require.True(t, ok, "expected *ObjectDecl")
	assert.Equal(t, "Point", obj.Name)
	require.Len(t, obj.Fields, 1)
	assert.Equal(t, "x", obj.Fields[0].Name)
	assert.Equal(t, "Int", obj.Fields[0].TypeExpr)
}

func TestParser_ObjectDecl_MultipleFields(t *testing.T) {
	input := `object User {
		id: String,
		email: String,
		role: Role,
	}`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	obj := prog.Statements[0].(*ObjectDecl)
	assert.Equal(t, "User", obj.Name)
	require.Len(t, obj.Fields, 3)
	assert.Equal(t, "id", obj.Fields[0].Name)
	assert.Equal(t, "String", obj.Fields[0].TypeExpr)
	assert.Equal(t, "email", obj.Fields[1].Name)
	assert.Equal(t, "role", obj.Fields[2].Name)
	assert.Equal(t, "Role", obj.Fields[2].TypeExpr)
}

func TestParser_ObjectDecl_GenericType(t *testing.T) {
	input := `object Wrapper { value: Option[String] }`
	prog := parseProgramNoErrors(t, input)
	obj := prog.Statements[0].(*ObjectDecl)
	assert.Equal(t, "Option[String]", obj.Fields[0].TypeExpr)
}

func TestParser_ObjectDecl_NestedGenericType(t *testing.T) {
	input := `object Result { data: Map[String, List[Int]] }`
	prog := parseProgramNoErrors(t, input)
	obj := prog.Statements[0].(*ObjectDecl)
	assert.Equal(t, "Map[String, List[Int]]", obj.Fields[0].TypeExpr)
}

func TestParser_ObjectDecl_ListType(t *testing.T) {
	input := `object Container { items: [Int] }`
	prog := parseProgramNoErrors(t, input)
	obj := prog.Statements[0].(*ObjectDecl)
	assert.Equal(t, "[Int]", obj.Fields[0].TypeExpr)
}

func TestParser_ObjectDecl_Empty(t *testing.T) {
	input := `object Empty {}`
	prog := parseProgramNoErrors(t, input)
	obj := prog.Statements[0].(*ObjectDecl)
	assert.Equal(t, "Empty", obj.Name)
	assert.Len(t, obj.Fields, 0)
}

// ---------------------------------------------------------------------------
// Group 2: Enum Declarations (Tests 7–11)
// ---------------------------------------------------------------------------

func TestParser_EnumDecl_SimpleVariants(t *testing.T) {
	input := `enum Color { Red, Green, Blue }`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	en := prog.Statements[0].(*EnumDecl)
	assert.Equal(t, "Color", en.Name)
	require.Len(t, en.Variants, 3)
	assert.Equal(t, "Red", en.Variants[0].Name)
	assert.Equal(t, "Green", en.Variants[1].Name)
	assert.Equal(t, "Blue", en.Variants[2].Name)
}

func TestParser_EnumDecl_VariantWithData(t *testing.T) {
	input := `enum Result {
		Ok(value: T),
		Err(message: String),
	}`
	prog := parseProgramNoErrors(t, input)
	en := prog.Statements[0].(*EnumDecl)
	assert.Equal(t, "Result", en.Name)
	require.Len(t, en.Variants, 2)
	assert.Equal(t, "Ok", en.Variants[0].Name)
	require.Len(t, en.Variants[0].Fields, 1)
	assert.Equal(t, "value", en.Variants[0].Fields[0].Name)
	assert.Equal(t, "T", en.Variants[0].Fields[0].TypeExpr)
	assert.Equal(t, "Err", en.Variants[1].Name)
}

func TestParser_EnumDecl_MixedVariants(t *testing.T) {
	input := `enum Shape {
		Circle(radius: Float),
		Rectangle(width: Float, height: Float),
		Point,
	}`
	prog := parseProgramNoErrors(t, input)
	en := prog.Statements[0].(*EnumDecl)
	require.Len(t, en.Variants, 3)
	assert.Len(t, en.Variants[0].Fields, 1)
	assert.Len(t, en.Variants[1].Fields, 2)
	assert.Len(t, en.Variants[2].Fields, 0)
}

func TestParser_EnumDecl_SingleVariant(t *testing.T) {
	input := `enum Unit { Value }`
	prog := parseProgramNoErrors(t, input)
	en := prog.Statements[0].(*EnumDecl)
	require.Len(t, en.Variants, 1)
	assert.Equal(t, "Value", en.Variants[0].Name)
}

func TestParser_EnumDecl_Empty(t *testing.T) {
	input := `enum Nothing {}`
	prog := parseProgramNoErrors(t, input)
	en := prog.Statements[0].(*EnumDecl)
	assert.Equal(t, "Nothing", en.Name)
	assert.Len(t, en.Variants, 0)
}

// ---------------------------------------------------------------------------
// Group 3: Let/Mut Statements (Tests 12–16)
// ---------------------------------------------------------------------------

func TestParser_LetStatement_WithType(t *testing.T) {
	input := `let x: Int = 42`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	ls, ok := prog.Statements[0].(*LetStatement)
	require.True(t, ok)
	assert.Equal(t, "x", ls.Name)
	assert.Equal(t, "Int", ls.TypeExpr)
	lit, ok := ls.Value.(*IntegerLiteral)
	require.True(t, ok)
	assert.Equal(t, int64(42), lit.Value)
}

func TestParser_LetStatement_WithoutType(t *testing.T) {
	input := `let name = "hello"`
	prog := parseProgramNoErrors(t, input)
	ls := prog.Statements[0].(*LetStatement)
	assert.Equal(t, "name", ls.Name)
	assert.Equal(t, "", ls.TypeExpr)
	sl, ok := ls.Value.(*StringLiteral)
	require.True(t, ok)
	assert.Equal(t, "hello", sl.Value)
}

func TestParser_MutStatement(t *testing.T) {
	input := `mut count: Int = 0`
	prog := parseProgramNoErrors(t, input)
	ms, ok := prog.Statements[0].(*MutStatement)
	require.True(t, ok)
	assert.Equal(t, "count", ms.Name)
	assert.Equal(t, "Int", ms.TypeExpr)
}

func TestParser_LetStatement_WithCapability(t *testing.T) {
	input := `let x: iso Counter = spawn Counter()`
	prog := parseProgramNoErrors(t, input)
	ls := prog.Statements[0].(*LetStatement)
	assert.Equal(t, "x", ls.Name)
	assert.Equal(t, "iso", ls.Capability)
	assert.Equal(t, "Counter", ls.TypeExpr)
}

func TestParser_LetStatement_GenericType(t *testing.T) {
	input := `let items: List[String] = List.of()`
	prog := parseProgramNoErrors(t, input)
	ls := prog.Statements[0].(*LetStatement)
	assert.Equal(t, "items", ls.Name)
	assert.Equal(t, "List[String]", ls.TypeExpr)
}

// ---------------------------------------------------------------------------
// Group 4: Function Declarations (Tests 17–23)
// ---------------------------------------------------------------------------

func TestParser_FnDecl_Simple(t *testing.T) {
	input := `fn add(a: Int, b: Int) -> Int { a + b }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	assert.Equal(t, "add", fn.Name)
	require.Len(t, fn.Params, 2)
	assert.Equal(t, "a", fn.Params[0].Name)
	assert.Equal(t, "Int", fn.Params[0].TypeExpr)
	assert.Equal(t, "b", fn.Params[1].Name)
	assert.Equal(t, "Int", fn.ReturnType)
	require.NotNil(t, fn.Body)
}

func TestParser_FnDecl_NoParams(t *testing.T) {
	input := `fn greet() -> String { "hello" }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	assert.Equal(t, "greet", fn.Name)
	assert.Len(t, fn.Params, 0)
	assert.Equal(t, "String", fn.ReturnType)
}

func TestParser_FnDecl_NoReturnType(t *testing.T) {
	input := `fn log(msg: String) { print(msg) }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	assert.Equal(t, "log", fn.Name)
	assert.Equal(t, "", fn.ReturnType)
}

func TestParser_FnDecl_WithEffects(t *testing.T) {
	input := `fn fetch_user(id: String) -> User effect [HTTP, DB] { get(id) }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	assert.Equal(t, "fetch_user", fn.Name)
	assert.Equal(t, "User", fn.ReturnType)
	require.Len(t, fn.Effects, 2)
	assert.Equal(t, "HTTP", fn.Effects[0])
	assert.Equal(t, "DB", fn.Effects[1])
}

func TestParser_FnDecl_SelfParam(t *testing.T) {
	input := `fn to_string(self) -> String { self.name }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	require.Len(t, fn.Params, 1)
	assert.Equal(t, "self", fn.Params[0].Name)
	assert.Equal(t, "", fn.Params[0].TypeExpr)
}

func TestParser_FnDecl_DefaultParam(t *testing.T) {
	input := `fn paginate(limit: Int = 10) -> List[Item] { query(limit) }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	require.Len(t, fn.Params, 1)
	assert.Equal(t, "limit", fn.Params[0].Name)
	assert.Equal(t, "Int", fn.Params[0].TypeExpr)
	require.NotNil(t, fn.Params[0].Default)
	def, ok := fn.Params[0].Default.(*IntegerLiteral)
	require.True(t, ok)
	assert.Equal(t, int64(10), def.Value)
}

func TestParser_FnDecl_GenericReturnType(t *testing.T) {
	input := `fn wrap(v: T) -> Result[T, Error] { Ok(v) }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	assert.Equal(t, "Result[T, Error]", fn.ReturnType)
}

// ---------------------------------------------------------------------------
// Group 5: Expressions — Literals and Operators (Tests 24–27)
// ---------------------------------------------------------------------------

func TestParser_Expression_IntegerLiteral(t *testing.T) {
	input := `42`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	lit, ok := stmt.Expression.(*IntegerLiteral)
	require.True(t, ok)
	assert.Equal(t, int64(42), lit.Value)
}

func TestParser_Expression_InfixArithmetic(t *testing.T) {
	input := `1 + 2 * 3`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	infix, ok := stmt.Expression.(*InfixExpression)
	require.True(t, ok)
	assert.Equal(t, "+", infix.Operator)
	// Left: 1
	left, ok := infix.Left.(*IntegerLiteral)
	require.True(t, ok)
	assert.Equal(t, int64(1), left.Value)
	// Right: 2 * 3  (higher precedence binds tighter)
	right, ok := infix.Right.(*InfixExpression)
	require.True(t, ok)
	assert.Equal(t, "*", right.Operator)
}

func TestParser_Expression_PrefixNegation(t *testing.T) {
	input := `-5`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	prefix, ok := stmt.Expression.(*PrefixExpression)
	require.True(t, ok)
	assert.Equal(t, "-", prefix.Operator)
	lit, ok := prefix.Right.(*IntegerLiteral)
	require.True(t, ok)
	assert.Equal(t, int64(5), lit.Value)
}

func TestParser_Expression_BooleanComparison(t *testing.T) {
	input := `a == b && c != d`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	and, ok := stmt.Expression.(*InfixExpression)
	require.True(t, ok)
	assert.Equal(t, "&&", and.Operator)
	left, ok := and.Left.(*InfixExpression)
	require.True(t, ok)
	assert.Equal(t, "==", left.Operator)
	right, ok := and.Right.(*InfixExpression)
	require.True(t, ok)
	assert.Equal(t, "!=", right.Operator)
}

// ---------------------------------------------------------------------------
// Group 6: Field Access, Calls, Methods, Lists (Tests 28–33)
// ---------------------------------------------------------------------------

func TestParser_Expression_FieldAccess(t *testing.T) {
	input := `user.email`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	fa, ok := stmt.Expression.(*FieldAccessExpression)
	require.True(t, ok)
	assert.Equal(t, "email", fa.Field)
	ident, ok := fa.Left.(*Identifier)
	require.True(t, ok)
	assert.Equal(t, "user", ident.Value)
}

func TestParser_Expression_FunctionCall(t *testing.T) {
	input := `add(1, 2)`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	call, ok := stmt.Expression.(*CallExpression)
	require.True(t, ok)
	fn, ok := call.Function.(*Identifier)
	require.True(t, ok)
	assert.Equal(t, "add", fn.Value)
	require.Len(t, call.Args, 2)
	assert.Equal(t, "", call.Args[0].Name)
}

func TestParser_Expression_MethodCall(t *testing.T) {
	input := `list.push(42)`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	call, ok := stmt.Expression.(*CallExpression)
	require.True(t, ok)
	fa, ok := call.Function.(*FieldAccessExpression)
	require.True(t, ok)
	assert.Equal(t, "push", fa.Field)
	require.Len(t, call.Args, 1)
}

func TestParser_Expression_NamedArgs(t *testing.T) {
	input := `query(limit: 10, offset: 0)`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	call := stmt.Expression.(*CallExpression)
	require.Len(t, call.Args, 2)
	assert.Equal(t, "limit", call.Args[0].Name)
	assert.Equal(t, "offset", call.Args[1].Name)
}

func TestParser_Expression_ChainedFieldAccess(t *testing.T) {
	input := `a.b.c`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	fa, ok := stmt.Expression.(*FieldAccessExpression)
	require.True(t, ok)
	assert.Equal(t, "c", fa.Field)
	inner, ok := fa.Left.(*FieldAccessExpression)
	require.True(t, ok)
	assert.Equal(t, "b", inner.Field)
}

func TestParser_Expression_ListLiteral(t *testing.T) {
	input := `[1, 2, 3]`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	list, ok := stmt.Expression.(*ListLiteral)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
}

func TestParser_Expression_ListLiteral_TrailingComma(t *testing.T) {
	input := `[1, 2, 3,]`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	list, ok := stmt.Expression.(*ListLiteral)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
}

func TestParser_Expression_ListLiteral_TrailingComma_Multiline(t *testing.T) {
	input := "[1,\n2,\n3,\n]"
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	list, ok := stmt.Expression.(*ListLiteral)
	require.True(t, ok)
	require.Len(t, list.Elements, 3)
}

// ---------------------------------------------------------------------------
// Group 7: If and Block Expressions (Tests 34–37)
// ---------------------------------------------------------------------------

func TestParser_Expression_IfElse(t *testing.T) {
	input := `if x > 0 { x } else { -x }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	ifExpr, ok := stmt.Expression.(*IfExpression)
	require.True(t, ok)
	require.NotNil(t, ifExpr.Condition)
	require.NotNil(t, ifExpr.Consequence)
	require.NotNil(t, ifExpr.Alternative)
}

func TestParser_Expression_IfWithoutElse(t *testing.T) {
	input := `if done { cleanup() }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	ifExpr := stmt.Expression.(*IfExpression)
	require.NotNil(t, ifExpr.Consequence)
	assert.Nil(t, ifExpr.Alternative)
}

func TestParser_Expression_Block(t *testing.T) {
	input := `{ let x = 1; x + 1 }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	block, ok := stmt.Expression.(*BlockExpression)
	require.True(t, ok)
	require.Len(t, block.Statements, 2)
}

func TestParser_Expression_NestedIf(t *testing.T) {
	input := `if a { if b { 1 } else { 2 } } else { 3 }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	outer := stmt.Expression.(*IfExpression)
	require.NotNil(t, outer.Consequence)
	require.Len(t, outer.Consequence.Statements, 1)
	innerStmt := outer.Consequence.Statements[0].(*ExpressionStatement)
	inner, ok := innerStmt.Expression.(*IfExpression)
	require.True(t, ok)
	require.NotNil(t, inner.Alternative)
}

func TestParser_IfElseIf_Chain(t *testing.T) {
	input := `if x < 0 { -1 } else if x == 0 { 0 } else { 1 }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	outer, ok := stmt.Expression.(*IfExpression)
	require.True(t, ok)
	require.NotNil(t, outer.Alternative)
	require.Len(t, outer.Alternative.Statements, 1, "alternative should hold the chained if")
	chained, ok := outer.Alternative.Statements[0].(*ExpressionStatement)
	require.True(t, ok)
	inner, ok := chained.Expression.(*IfExpression)
	require.True(t, ok, "alternative should be an IfExpression, got %T", chained.Expression)
	require.NotNil(t, inner.Alternative, "inner else should be parsed")
}

func TestParser_IfElseIf_DoubleChain(t *testing.T) {
	input := `if a { 1 } else if b { 2 } else if c { 3 } else { 4 }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	level0 := stmt.Expression.(*IfExpression)
	require.NotNil(t, level0.Alternative)
	level1Stmt := level0.Alternative.Statements[0].(*ExpressionStatement)
	level1 := level1Stmt.Expression.(*IfExpression)
	require.NotNil(t, level1.Alternative)
	level2Stmt := level1.Alternative.Statements[0].(*ExpressionStatement)
	level2 := level2Stmt.Expression.(*IfExpression)
	require.NotNil(t, level2.Alternative, "tail else should be present at level 2")
	// Level 2's Alternative is the final `else { 4 }` block, not a chain.
	require.Len(t, level2.Alternative.Statements, 1)
	_, isIf := level2.Alternative.Statements[0].(*ExpressionStatement).Expression.(*IfExpression)
	assert.False(t, isIf, "final else should be a plain block, not another if")
}

// ---------------------------------------------------------------------------
// Duration literals + leading-dot enum shorthand (Tier 3 GAPS.md)
// ---------------------------------------------------------------------------

func TestParser_DurationLiteral_Seconds_BecomesMillisInt(t *testing.T) {
	prog := parseProgramNoErrors(t, `let t = 60s`)
	let := prog.Statements[0].(*LetStatement)
	lit, ok := let.Value.(*IntegerLiteral)
	require.True(t, ok, "duration should canonicalise to IntegerLiteral, got %T", let.Value)
	assert.Equal(t, int64(60000), lit.Value, "60s should be 60_000 ms")
}

func TestParser_DurationLiteral_Milliseconds(t *testing.T) {
	prog := parseProgramNoErrors(t, `let t = 250ms`)
	lit := prog.Statements[0].(*LetStatement).Value.(*IntegerLiteral)
	assert.Equal(t, int64(250), lit.Value)
}

func TestParser_DurationLiteral_MinutesHours(t *testing.T) {
	cases := map[string]int64{
		`let t = 1m`: 60_000,
		`let t = 2h`: 7_200_000,
	}
	for src, want := range cases {
		prog := parseProgramNoErrors(t, src)
		lit := prog.Statements[0].(*LetStatement).Value.(*IntegerLiteral)
		assert.Equal(t, want, lit.Value, "src %s", src)
	}
}

func TestParser_DurationLiteral_FloatSeconds(t *testing.T) {
	prog := parseProgramNoErrors(t, `let t = 1.5s`)
	lit := prog.Statements[0].(*LetStatement).Value.(*IntegerLiteral)
	assert.Equal(t, int64(1500), lit.Value)
}

func TestParser_LeadingDot_BareName(t *testing.T) {
	// `.api_key` as a value — currently used in `auth: .api_key` etc.
	prog := parseProgramNoErrors(t, `let p = .dead_letter`)
	let := prog.Statements[0].(*LetStatement)
	ld, ok := let.Value.(*LeadingDotExpression)
	require.True(t, ok, "expected LeadingDotExpression, got %T", let.Value)
	assert.Equal(t, "dead_letter", ld.Name)
	assert.Empty(t, ld.Args)
}

func TestParser_LeadingDot_Call_PositionalArgs(t *testing.T) {
	prog := parseProgramNoErrors(t, `let p = .retry(3)`)
	ld := prog.Statements[0].(*LetStatement).Value.(*LeadingDotExpression)
	assert.Equal(t, "retry", ld.Name)
	require.Len(t, ld.Args, 1)
	assert.Equal(t, "", ld.Args[0].Name)
	lit := ld.Args[0].Value.(*IntegerLiteral)
	assert.Equal(t, int64(3), lit.Value)
}

func TestParser_LeadingDot_Call_NamedArgs(t *testing.T) {
	prog := parseProgramNoErrors(t, `let p = .bounded(capacity: 1024)`)
	ld := prog.Statements[0].(*LetStatement).Value.(*LeadingDotExpression)
	assert.Equal(t, "bounded", ld.Name)
	require.Len(t, ld.Args, 1)
	assert.Equal(t, "capacity", ld.Args[0].Name)
	assert.Equal(t, int64(1024), ld.Args[0].Value.(*IntegerLiteral).Value)
}

func TestParser_LeadingDot_Call_NestedAndDuration(t *testing.T) {
	// The motivating real-world shape from the pipeline DSL.
	src := `let p = .dead_letter_queue(topic: "x", max_retries: 3, backoff: .exponential(base: 1s, max: 60s))`
	prog := parseProgramNoErrors(t, src)
	ld := prog.Statements[0].(*LetStatement).Value.(*LeadingDotExpression)
	assert.Equal(t, "dead_letter_queue", ld.Name)
	require.Len(t, ld.Args, 3)
	// backoff arg is itself a LeadingDotExpression with duration args.
	backoff, ok := ld.Args[2].Value.(*LeadingDotExpression)
	require.True(t, ok, "backoff value should be LeadingDotExpression, got %T", ld.Args[2].Value)
	assert.Equal(t, "exponential", backoff.Name)
	require.Len(t, backoff.Args, 2)
	assert.Equal(t, int64(1000), backoff.Args[0].Value.(*IntegerLiteral).Value)
	assert.Equal(t, int64(60_000), backoff.Args[1].Value.(*IntegerLiteral).Value)
}

func TestParser_LeadingDot_InPipelineOnError(t *testing.T) {
	// Full pipeline with on_error using the leading-dot enum shorthand.
	src := `
pipeline P {
  source: [1, 2, 3]
  |> transform: fn(x: Int) -> Int { x }
  |> sink: Collector.collect()
  on_error: .dead_letter_queue(topic: "x", max_retries: 3)
}`
	prog := parseProgramNoErrors(t, src)
	pl := prog.Statements[0].(*PipelineDecl)
	// Locate the on_error stage.
	var onErr *PipelineStage
	for i := range pl.Stages {
		if pl.Stages[i].Kind == "on_error" {
			onErr = &pl.Stages[i]
			break
		}
	}
	require.NotNil(t, onErr, "on_error stage should be present")
	ld, ok := onErr.Expr.(*LeadingDotExpression)
	require.True(t, ok, "on_error expr should be LeadingDotExpression, got %T", onErr.Expr)
	assert.Equal(t, "dead_letter_queue", ld.Name)
}

func TestParser_BareObjectLiteral_Expression(t *testing.T) {
	input := `let m = { name: "Ada", age: 36 }`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	let := prog.Statements[0].(*LetStatement)
	ol, ok := let.Value.(*ObjectLiteral)
	require.True(t, ok, "expected ObjectLiteral, got %T", let.Value)
	assert.Equal(t, "", ol.Name, "bare literal has empty Name")
	require.Len(t, ol.Fields, 2)
	assert.Equal(t, "name", ol.Fields[0].Name)
	assert.Equal(t, "age", ol.Fields[1].Name)
}

func TestParser_BareObjectLiteral_AsArg(t *testing.T) {
	input := `Log.info("evt", { id: "1" })`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	es := prog.Statements[0].(*ExpressionStatement)
	call, ok := es.Expression.(*CallExpression)
	require.True(t, ok)
	require.Len(t, call.Args, 2)
	ol, ok := call.Args[1].Value.(*ObjectLiteral)
	require.True(t, ok, "second arg should be ObjectLiteral, got %T", call.Args[1].Value)
	require.Len(t, ol.Fields, 1)
	assert.Equal(t, "id", ol.Fields[0].Name)
}

func TestParser_BareObjectLiteral_EmptyStaysBlock(t *testing.T) {
	// `{}` with no fields is still a block — preserves existing semantics.
	input := `let v = {}`
	prog := parseProgramNoErrors(t, input)
	let := prog.Statements[0].(*LetStatement)
	_, isObj := let.Value.(*ObjectLiteral)
	assert.False(t, isObj, "empty {} should remain a BlockExpression")
}

func TestParser_BlockExpression_StillWorks(t *testing.T) {
	// A block with a real statement should not be confused with an object literal.
	input := `let v = { let x = 1; x + 1 }`
	prog := parseProgramNoErrors(t, input)
	let := prog.Statements[0].(*LetStatement)
	_, isBlock := let.Value.(*BlockExpression)
	assert.True(t, isBlock, "block with statements should stay BlockExpression")
}

func TestParser_MatchPattern_ObjectDestructure_Shorthand(t *testing.T) {
	input := `
object Point { x: Int, y: Int }
fn classify(p: Point) -> String {
  match p {
    Point { x, y } => "got xy"
  }
}
`
	prog := parseProgramNoErrors(t, input)
	// Walk to the match arm pattern
	fnDecl := findFnDecl(t, prog, "classify")
	matchExpr := findMatchInBlock(t, fnDecl.Body)
	require.Len(t, matchExpr.Arms, 1)
	pat := matchExpr.Arms[0].Pattern
	assert.Equal(t, "object_destructure", pat.Kind)
	assert.Equal(t, "Point", pat.Value)
	require.Len(t, pat.ObjectFields, 2)
	assert.Equal(t, "x", pat.ObjectFields[0].Field)
	assert.Nil(t, pat.ObjectFields[0].Subpattern, "shorthand has nil Subpattern")
	assert.Equal(t, "y", pat.ObjectFields[1].Field)
}

func TestParser_MatchPattern_ObjectDestructure_WithLiterals(t *testing.T) {
	input := `
object Point { x: Int, y: Int }
fn origin(p: Point) -> Bool {
  match p {
    Point { x: 0, y: 0 } => true
    _ => false
  }
}
`
	prog := parseProgramNoErrors(t, input)
	fnDecl := findFnDecl(t, prog, "origin")
	matchExpr := findMatchInBlock(t, fnDecl.Body)
	pat := matchExpr.Arms[0].Pattern
	assert.Equal(t, "object_destructure", pat.Kind)
	require.Len(t, pat.ObjectFields, 2)
	require.NotNil(t, pat.ObjectFields[0].Subpattern)
	assert.Equal(t, "literal", pat.ObjectFields[0].Subpattern.Kind)
	assert.Equal(t, "0", pat.ObjectFields[0].Subpattern.Value)
}

func TestParser_ImplBlock_NoProtocol(t *testing.T) {
	input := `
object User { id: String }
impl User {
  fn display(self) -> String { self.id }
}
`
	prog := parseProgramNoErrors(t, input)
	var impl *ImplDecl
	for _, s := range prog.Statements {
		if d, ok := s.(*ImplDecl); ok {
			impl = d
			break
		}
	}
	require.NotNil(t, impl, "ImplDecl not found")
	assert.Equal(t, "User", impl.Target, "Target should be the type name")
	assert.Empty(t, impl.Protocol, "Protocol should be empty when `for` is omitted")
	require.Len(t, impl.Methods, 1)
	assert.Equal(t, "display", impl.Methods[0].Name)
}

func TestParser_ImplBlock_WithProtocol_StillWorks(t *testing.T) {
	input := `
object User { id: String }
protocol Display { fn show(self) -> String }
impl Display for User {
  fn show(self) -> String { self.id }
}
`
	prog := parseProgramNoErrors(t, input)
	var impl *ImplDecl
	for _, s := range prog.Statements {
		if d, ok := s.(*ImplDecl); ok {
			impl = d
			break
		}
	}
	require.NotNil(t, impl)
	assert.Equal(t, "Display", impl.Protocol)
	assert.Equal(t, "User", impl.Target)
}

func TestParser_IfElseIf_NoTrailingElse(t *testing.T) {
	input := `if a { 1 } else if b { 2 }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	outer := stmt.Expression.(*IfExpression)
	require.NotNil(t, outer.Alternative)
	chained := outer.Alternative.Statements[0].(*ExpressionStatement).Expression.(*IfExpression)
	assert.Nil(t, chained.Alternative, "chained if without else should have nil Alternative")
}

// ---------------------------------------------------------------------------
// Group 8: Match Expressions (Tests 38–42)
// ---------------------------------------------------------------------------

func TestParser_Match_SimplePatterns(t *testing.T) {
	input := `match color {
		Red => "red",
		Green => "green",
		Blue => "blue",
	}`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	m, ok := stmt.Expression.(*MatchExpression)
	require.True(t, ok)
	require.Len(t, m.Arms, 3)
	assert.Equal(t, "Red", m.Arms[0].Pattern.Value)
	assert.Equal(t, "identifier", m.Arms[0].Pattern.Kind)
}

func TestParser_Match_Wildcard(t *testing.T) {
	input := `match x { 0 => "zero", _ => "other" }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	m := stmt.Expression.(*MatchExpression)
	require.Len(t, m.Arms, 2)
	assert.Equal(t, "literal", m.Arms[0].Pattern.Kind)
	assert.Equal(t, "0", m.Arms[0].Pattern.Value)
	assert.Equal(t, "wildcard", m.Arms[1].Pattern.Kind)
}

func TestParser_Match_DestructuringEnum(t *testing.T) {
	input := `match result {
		Ok(value) => value,
		Err(msg) => panic(msg),
	}`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	m := stmt.Expression.(*MatchExpression)
	require.Len(t, m.Arms, 2)
	assert.Equal(t, "destructure", m.Arms[0].Pattern.Kind)
	assert.Equal(t, "Ok", m.Arms[0].Pattern.Value)
	require.Len(t, m.Arms[0].Pattern.Bindings, 1)
	assert.Equal(t, "value", m.Arms[0].Pattern.Bindings[0])
}

func TestParser_Match_QualifiedPattern(t *testing.T) {
	input := `match role { Role.Admin => true, Role.User => false }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	m := stmt.Expression.(*MatchExpression)
	require.Len(t, m.Arms, 2)
	assert.Equal(t, "Role.Admin", m.Arms[0].Pattern.Value)
}

func TestParser_Match_StringPattern(t *testing.T) {
	input := `match cmd { "quit" => exit(), "help" => show_help() }`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	m := stmt.Expression.(*MatchExpression)
	require.Len(t, m.Arms, 2)
	assert.Equal(t, "literal", m.Arms[0].Pattern.Kind)
	assert.Equal(t, "quit", m.Arms[0].Pattern.Value)
}

// ---------------------------------------------------------------------------
// Group 9: Actor Declarations (Tests 43–48)
// ---------------------------------------------------------------------------

func TestParser_ActorDecl_Simple(t *testing.T) {
	input := `actor Counter {
		state count: Int = 0
		receive Increment { self.count += 1 }
	}`
	prog := parseProgramNoErrors(t, input)
	actor := prog.Statements[0].(*ActorDecl)
	assert.Equal(t, "Counter", actor.Name)
	require.Len(t, actor.States, 1)
	assert.Equal(t, "count", actor.States[0].Name)
	assert.Equal(t, "Int", actor.States[0].TypeExpr)
	require.Len(t, actor.Receives, 1)
	assert.Equal(t, "Increment", actor.Receives[0].MessageType)
}

func TestParser_ActorDecl_MultipleReceives(t *testing.T) {
	input := `actor Calc {
		state val: Int = 0
		receive Add(n: Int) { self.val += n }
		receive Reset { self.val = 0 }
		receive GetVal -> Int { self.val }
	}`
	prog := parseProgramNoErrors(t, input)
	actor := prog.Statements[0].(*ActorDecl)
	require.Len(t, actor.Receives, 3)
	assert.Equal(t, "Add", actor.Receives[0].MessageType)
	require.Len(t, actor.Receives[0].Params, 1)
	assert.Equal(t, "n", actor.Receives[0].Params[0].Name)
	assert.Equal(t, "Int", actor.Receives[0].Params[0].TypeExpr)
	assert.Equal(t, "Reset", actor.Receives[1].MessageType)
	assert.Len(t, actor.Receives[1].Params, 0)
	assert.Equal(t, "GetVal", actor.Receives[2].MessageType)
	assert.Equal(t, "Int", actor.Receives[2].ReturnType)
}

func TestParser_ActorDecl_MultipleStates(t *testing.T) {
	input := `actor Player {
		state name: String = ""
		state score: Int = 0
		receive Rename(n: String) { self.name = n }
	}`
	prog := parseProgramNoErrors(t, input)
	actor := prog.Statements[0].(*ActorDecl)
	require.Len(t, actor.States, 2)
	assert.Equal(t, "name", actor.States[0].Name)
	assert.Equal(t, "score", actor.States[1].Name)
	require.Len(t, actor.Receives, 1)
	require.Len(t, actor.Receives[0].Params, 1)
	assert.Equal(t, "n", actor.Receives[0].Params[0].Name)
	assert.Equal(t, "String", actor.Receives[0].Params[0].TypeExpr)
}

func TestParser_SpawnExpression(t *testing.T) {
	input := `let c = spawn Counter()`
	prog := parseProgramNoErrors(t, input)
	ls := prog.Statements[0].(*LetStatement)
	sp, ok := ls.Value.(*SpawnExpression)
	require.True(t, ok)
	call, ok := sp.Call.(*CallExpression)
	require.True(t, ok)
	fn, ok := call.Function.(*Identifier)
	require.True(t, ok)
	assert.Equal(t, "Counter", fn.Value)
}

func TestParser_ActorDecl_ReceiveWithReturnType(t *testing.T) {
	input := `actor Store {
		state data: String = ""
		receive Get -> String { self.data }
	}`
	prog := parseProgramNoErrors(t, input)
	actor := prog.Statements[0].(*ActorDecl)
	require.Len(t, actor.Receives, 1)
	assert.Equal(t, "Get", actor.Receives[0].MessageType)
	assert.Equal(t, "String", actor.Receives[0].ReturnType)
}

func TestParser_ActorDecl_StateWithDefault(t *testing.T) {
	input := `actor Timer {
		state elapsed: Float = 0.0
		receive Tick { self.elapsed += 1.0 }
	}`
	prog := parseProgramNoErrors(t, input)
	actor := prog.Statements[0].(*ActorDecl)
	require.Len(t, actor.States, 1)
	def, ok := actor.States[0].Default.(*FloatLiteral)
	require.True(t, ok)
	assert.Equal(t, 0.0, def.Value)
}

// ---------------------------------------------------------------------------
// Group 10: Effects, Send, Handle (Tests 49–52)
// ---------------------------------------------------------------------------

func TestParser_FnDecl_SingleEffect(t *testing.T) {
	input := `fn save(u: User) -> Bool effect [DB] { DB.insert(u) }`
	prog := parseProgramNoErrors(t, input)
	fn := prog.Statements[0].(*FnDecl)
	require.Len(t, fn.Effects, 1)
	assert.Equal(t, "DB", fn.Effects[0])
}

func TestParser_SendExpression(t *testing.T) {
	input := `counter <- Increment`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	send, ok := stmt.Expression.(*InfixExpression)
	require.True(t, ok)
	assert.Equal(t, "<-", send.Operator)
	left, ok := send.Left.(*Identifier)
	require.True(t, ok)
	assert.Equal(t, "counter", left.Value)
}

func TestParser_HandleExpression(t *testing.T) {
	input := `let result = handle(HTTP) { using: MockHTTP.new() } in { fetch_user("123") }`
	prog := parseProgramNoErrors(t, input)
	ls := prog.Statements[0].(*LetStatement)
	he, ok := ls.Value.(*HandleExpression)
	require.True(t, ok)
	assert.Equal(t, "HTTP", he.EffectName)
	require.NotNil(t, he.Handler)
	require.NotNil(t, he.Body)
}

func TestParser_QuestionOperator(t *testing.T) {
	input := `get_user(id)?`
	prog := parseProgramNoErrors(t, input)
	stmt := prog.Statements[0].(*ExpressionStatement)
	post, ok := stmt.Expression.(*PostfixExpression)
	require.True(t, ok)
	assert.Equal(t, "?", post.Operator)
	call, ok := post.Left.(*CallExpression)
	require.True(t, ok)
	_ = call
}

// ---------------------------------------------------------------------------
// Group 11: Pipeline DSL (Tests 53–57)
// ---------------------------------------------------------------------------

func TestParser_PipelineDecl_Simple(t *testing.T) {
	input := `pipeline Double {
		source: List.of([1, 2, 3])
		|> transform: fn(x: Int) -> Int { x * 2 }
		|> sink: Collector.collect()
	}`
	prog := parseProgramNoErrors(t, input)
	pipe := prog.Statements[0].(*PipelineDecl)
	assert.Equal(t, "Double", pipe.Name)
	require.Len(t, pipe.Stages, 3)
	assert.Equal(t, "source", pipe.Stages[0].Kind)
	assert.Equal(t, "transform", pipe.Stages[1].Kind)
	assert.Equal(t, "sink", pipe.Stages[2].Kind)
}

func TestParser_PipelineDecl_WithPartition(t *testing.T) {
	input := `pipeline Parallel {
		source: events
		|> partition: fn(e: Event) -> String { e.region }
		|> transform: process
		|> sink: output
	}`
	prog := parseProgramNoErrors(t, input)
	pipe := prog.Statements[0].(*PipelineDecl)
	require.Len(t, pipe.Stages, 4)
	assert.Equal(t, "partition", pipe.Stages[1].Kind)
}

func TestParser_PipelineDecl_WithOnError(t *testing.T) {
	input := `pipeline Safe {
		source: input
		|> transform: process
		|> sink: output
		on_error: retry(3)
	}`
	prog := parseProgramNoErrors(t, input)
	pipe := prog.Statements[0].(*PipelineDecl)
	require.Len(t, pipe.Stages, 4)
	assert.Equal(t, "on_error", pipe.Stages[3].Kind)
}

func TestParser_PipelineDecl_MultipleTransforms(t *testing.T) {
	input := `pipeline Chain {
		source: data
		|> transform: step1
		|> transform: step2
		|> transform: step3
		|> sink: output
	}`
	prog := parseProgramNoErrors(t, input)
	pipe := prog.Statements[0].(*PipelineDecl)
	require.Len(t, pipe.Stages, 5)
	assert.Equal(t, "source", pipe.Stages[0].Kind)
	assert.Equal(t, "transform", pipe.Stages[1].Kind)
	assert.Equal(t, "transform", pipe.Stages[2].Kind)
	assert.Equal(t, "transform", pipe.Stages[3].Kind)
	assert.Equal(t, "sink", pipe.Stages[4].Kind)
}

func TestParser_PipelineDecl_SourceOnly(t *testing.T) {
	input := `pipeline Minimal { source: data }`
	prog := parseProgramNoErrors(t, input)
	pipe := prog.Statements[0].(*PipelineDecl)
	require.Len(t, pipe.Stages, 1)
	assert.Equal(t, "source", pipe.Stages[0].Kind)
}

// ---------------------------------------------------------------------------
// Group 12: Tool Declarations (Tests 58–61)
// ---------------------------------------------------------------------------

func TestParser_ToolDecl_Full(t *testing.T) {
	input := `tool SearchOrders {
		description: "Search orders by email"
		input {
			email: Option[String],
			limit: Int = 10,
		}
		output: [OrderSummary]
		effect: [DB]
		fn run(self, i: SearchOrders.Input) -> [OrderSummary] effect [DB] {
			DB.query("SELECT * FROM orders", [i.email])
		}
	}`
	prog := parseProgramNoErrors(t, input)
	tool := prog.Statements[0].(*ToolDecl)
	assert.Equal(t, "SearchOrders", tool.Name)
	assert.Equal(t, "Search orders by email", tool.Description)
	require.Len(t, tool.Inputs, 2)
	assert.Equal(t, "email", tool.Inputs[0].Name)
	assert.Equal(t, "Option[String]", tool.Inputs[0].TypeExpr)
	assert.Equal(t, "limit", tool.Inputs[1].Name)
	require.NotNil(t, tool.Inputs[1].Default)
	assert.Equal(t, "[OrderSummary]", tool.OutputType)
	require.Len(t, tool.Effects, 1)
	assert.Equal(t, "DB", tool.Effects[0])
	require.NotNil(t, tool.RunFn)
}

func TestParser_ToolDecl_MinimalNoInputs(t *testing.T) {
	input := `tool Ping {
		description: "Health check"
		output: String
		fn run(self) -> String { "pong" }
	}`
	prog := parseProgramNoErrors(t, input)
	tool := prog.Statements[0].(*ToolDecl)
	assert.Equal(t, "Ping", tool.Name)
	assert.Equal(t, "Health check", tool.Description)
	assert.Len(t, tool.Inputs, 0)
	assert.Equal(t, "String", tool.OutputType)
}

func TestParser_ToolDecl_InputWithAnnotation(t *testing.T) {
	input := `tool Lookup {
		description: "Find item"
		input {
			id: String @doc("Item ID"),
		}
		output: Item
		fn run(self, i: Lookup.Input) -> Item { find(i.id) }
	}`
	prog := parseProgramNoErrors(t, input)
	tool := prog.Statements[0].(*ToolDecl)
	require.Len(t, tool.Inputs, 1)
	require.NotNil(t, tool.Inputs[0].Annotation)
	assert.Equal(t, "doc", tool.Inputs[0].Annotation.Name)
}

func TestParser_ToolDecl_MultipleEffects(t *testing.T) {
	input := `tool SendEmail {
		description: "Send email"
		input { to: String, body: String }
		output: Bool
		effect: [IO, HTTP]
		fn run(self, i: SendEmail.Input) -> Bool effect [IO, HTTP] { send(i.to, i.body) }
	}`
	prog := parseProgramNoErrors(t, input)
	tool := prog.Statements[0].(*ToolDecl)
	require.Len(t, tool.Effects, 2)
	assert.Equal(t, "IO", tool.Effects[0])
	assert.Equal(t, "HTTP", tool.Effects[1])
}

// ---------------------------------------------------------------------------
// Group 13: Full Program (Test 62)
// ---------------------------------------------------------------------------

func TestParser_FullProgram_MultipleDeclarations(t *testing.T) {
	input := `
object User {
	id: String,
	email: String,
}

enum Role { Admin, User }

fn greet(u: User) -> String {
	"Hello " + u.email
}

let admin = User { id: "1", email: "admin@test.com" }
	`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 4)
	_, ok := prog.Statements[0].(*ObjectDecl)
	assert.True(t, ok)
	_, ok = prog.Statements[1].(*EnumDecl)
	assert.True(t, ok)
	_, ok = prog.Statements[2].(*FnDecl)
	assert.True(t, ok)
	_, ok = prog.Statements[3].(*LetStatement)
	assert.True(t, ok)
}

// ---------------------------------------------------------------------------
// Group 12: For-In Expression (Test 63)
// ---------------------------------------------------------------------------

func TestParser_ForInExpression(t *testing.T) {
	input := `for x in [1, 2, 3] { x }`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)

	es, ok := prog.Statements[0].(*ExpressionStatement)
	require.True(t, ok)

	forIn, ok := es.Expression.(*ForInExpression)
	require.True(t, ok)
	assert.Equal(t, "x", forIn.Variable)
	assert.NotNil(t, forIn.Iterable)
	assert.NotNil(t, forIn.Body)

	// Iterable is a list literal
	list, ok := forIn.Iterable.(*ListLiteral)
	require.True(t, ok)
	assert.Len(t, list.Elements, 3)

	// Body has one statement
	assert.Len(t, forIn.Body.Statements, 1)
}

// ---------------------------------------------------------------------------
// SERVICE DECLARATION (Test 63)
// ---------------------------------------------------------------------------

func TestParser_ServiceDecl_FullWithRoutes(t *testing.T) {
	input := `service OrderAPI {
  GET "/orders" -> list_orders
  POST "/orders" -> create_order
  GET "/orders/:id" -> get_order
  DELETE "/orders/:id" -> delete_order
  transport: .http(port: 3000)
}`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)

	sd, ok := prog.Statements[0].(*ServiceDecl)
	require.True(t, ok, "expected ServiceDecl, got %T", prog.Statements[0])
	assert.Equal(t, "OrderAPI", sd.Name)
	assert.Equal(t, 3000, sd.Port)
	require.Len(t, sd.Routes, 4)

	assert.Equal(t, "GET", sd.Routes[0].Method)
	assert.Equal(t, "/orders", sd.Routes[0].Pattern)
	assert.Equal(t, "list_orders", sd.Routes[0].Handler)

	assert.Equal(t, "POST", sd.Routes[1].Method)
	assert.Equal(t, "/orders", sd.Routes[1].Pattern)
	assert.Equal(t, "create_order", sd.Routes[1].Handler)

	assert.Equal(t, "GET", sd.Routes[2].Method)
	assert.Equal(t, "/orders/:id", sd.Routes[2].Pattern)
	assert.Equal(t, "get_order", sd.Routes[2].Handler)

	assert.Equal(t, "DELETE", sd.Routes[3].Method)
	assert.Equal(t, "/orders/:id", sd.Routes[3].Pattern)
	assert.Equal(t, "delete_order", sd.Routes[3].Handler)
}

// ---------------------------------------------------------------------------
// Import statement
// ---------------------------------------------------------------------------

func TestParser_ImportStatement_SimplePath(t *testing.T) {
	prog := parseProgramNoErrors(t, `import "./lib"`)
	require.Len(t, prog.Statements, 1)

	imp, ok := prog.Statements[0].(*ImportStatement)
	require.True(t, ok, "expected ImportStatement, got %T", prog.Statements[0])
	assert.Equal(t, "./lib", imp.Path)
	assert.Equal(t, "", imp.Alias)
	assert.Nil(t, imp.Names)
}

func TestParser_ImportStatement_AsAlias(t *testing.T) {
	prog := parseProgramNoErrors(t, `import "./lib" as L`)
	require.Len(t, prog.Statements, 1)

	imp, ok := prog.Statements[0].(*ImportStatement)
	require.True(t, ok, "expected ImportStatement, got %T", prog.Statements[0])
	assert.Equal(t, "./lib", imp.Path)
	assert.Equal(t, "L", imp.Alias)
	assert.Nil(t, imp.Names)
}

func TestParser_ImportStatement_SelectiveFrom(t *testing.T) {
	prog := parseProgramNoErrors(t, `import { add, sub } from "./math"`)
	require.Len(t, prog.Statements, 1)

	imp, ok := prog.Statements[0].(*ImportStatement)
	require.True(t, ok, "expected ImportStatement, got %T", prog.Statements[0])
	assert.Equal(t, "./math", imp.Path)
	assert.Equal(t, "", imp.Alias)
	require.Len(t, imp.Names, 2)
	assert.Equal(t, "add", imp.Names[0])
	assert.Equal(t, "sub", imp.Names[1])
}

// ---------------------------------------------------------------------------
// GROUP 15: Service prefix + tool capability (Tests 70-73)
// ---------------------------------------------------------------------------

func TestParser_ServiceDecl_WithPrefix(t *testing.T) {
	input := `service UserAPI {
	prefix: "/v1/users"
	GET "/list" -> list_users
	transport: .http(port: 3000)
}`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	svc, ok := prog.Statements[0].(*ServiceDecl)
	require.True(t, ok, "expected ServiceDecl, got %T", prog.Statements[0])
	assert.Equal(t, "UserAPI", svc.Name)
	assert.Equal(t, "/v1/users", svc.Prefix)
	require.Len(t, svc.Routes, 1)
	assert.Equal(t, "/list", svc.Routes[0].Pattern)
}

func TestParser_ServiceDecl_NoPrefixDefaultsEmpty(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.Equal(t, "", svc.Prefix)
}

func TestParser_ToolDecl_WithCapability(t *testing.T) {
	input := `tool ReadData {
	description: "Read data"
	capability: .read_only
	input { id: String }
	output: String
	fn run(self, i: ReadData.Input) -> String { "data" }
}`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	td, ok := prog.Statements[0].(*ToolDecl)
	require.True(t, ok, "expected ToolDecl, got %T", prog.Statements[0])
	assert.Equal(t, "ReadData", td.Name)
	assert.Equal(t, "read_only", td.Capability)
}

func TestParser_ToolDecl_NoCapabilityDefaultsEmpty(t *testing.T) {
	input := `tool Simple {
	description: "Simple tool"
	input { x: Int }
	output: Int
	fn run(self, i: Simple.Input) -> Int { i.x }
}`
	prog := parseProgramNoErrors(t, input)
	td := prog.Statements[0].(*ToolDecl)
	assert.Equal(t, "", td.Capability)
}

func TestParser_MCPDecl_WithAuth(t *testing.T) {
	input := `mcp SecureServer {
	name: "secure-server"
	version: "1.0.0"
	tools: [Add]
	auth: .api_key
	transport: .stdio
}`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	mcp, ok := prog.Statements[0].(*MCPDecl)
	require.True(t, ok, "expected MCPDecl, got %T", prog.Statements[0])
	assert.Equal(t, "api_key", mcp.Auth)
}

// =============================================================================
// Group 16: Delegate keyword parsing (tests 74-75)
// =============================================================================

func TestParser_ObjectDecl_WithDelegate(t *testing.T) {
	input := `object Admin {
	delegate base: User,
	level: Int,
}`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	obj, ok := prog.Statements[0].(*ObjectDecl)
	require.True(t, ok, "expected ObjectDecl, got %T", prog.Statements[0])
	assert.Equal(t, "Admin", obj.Name)
	require.Len(t, obj.Delegates, 1)
	assert.Equal(t, "base", obj.Delegates[0].Name)
	assert.Equal(t, "User", obj.Delegates[0].TypeExpr)
	require.Len(t, obj.Fields, 1)
	assert.Equal(t, "level", obj.Fields[0].Name)
}

func TestParser_ObjectDecl_WithMultipleDelegates(t *testing.T) {
	input := `object SuperAdmin {
	delegate user: User,
	delegate perms: Permissions,
	extra: String,
}`
	prog := parseProgramNoErrors(t, input)
	obj := prog.Statements[0].(*ObjectDecl)
	require.Len(t, obj.Delegates, 2)
	assert.Equal(t, "user", obj.Delegates[0].Name)
	assert.Equal(t, "User", obj.Delegates[0].TypeExpr)
	assert.Equal(t, "perms", obj.Delegates[1].Name)
	assert.Equal(t, "Permissions", obj.Delegates[1].TypeExpr)
	require.Len(t, obj.Fields, 1)
	assert.Equal(t, "extra", obj.Fields[0].Name)
}

func TestParser_ServiceDecl_WithInlineHandler(t *testing.T) {
	input := `service API {
	GET "/hello" -> fn(req: Request) -> Response {
		Response.json(200, "hello")
	}
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	svc, ok := prog.Statements[0].(*ServiceDecl)
	require.True(t, ok, "expected ServiceDecl, got %T", prog.Statements[0])
	require.Len(t, svc.Routes, 1)
	route := svc.Routes[0]
	assert.Equal(t, "GET", route.Method)
	assert.Equal(t, "/hello", route.Pattern)
	assert.Empty(t, route.Handler, "inline handler should not set Handler string")
	require.NotNil(t, route.InlineHandler, "expected InlineHandler to be set")
	assert.Len(t, route.InlineHandler.Params, 1)
	assert.Equal(t, "req", route.InlineHandler.Params[0].Name)
}

func TestParser_ServiceDecl_MixInlineAndExternalHandlers(t *testing.T) {
	input := `service API {
	GET "/a" -> handler_a
	POST "/b" -> fn(req: Request) -> Response {
		Response.json(201, "created")
	}
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	require.Len(t, svc.Routes, 2)
	assert.Equal(t, "handler_a", svc.Routes[0].Handler)
	assert.Nil(t, svc.Routes[0].InlineHandler)
	assert.Empty(t, svc.Routes[1].Handler)
	require.NotNil(t, svc.Routes[1].InlineHandler)
}

func TestParser_MCPDecl_AuthBareLabel_StillWorks(t *testing.T) {
	// Back-compat: bare `.api_key` keeps AuthArgs nil.
	input := `mcp Srv {
	name: "s"
	version: "1.0"
	tools: []
	auth: .api_key
	transport: .stdio
}`
	prog := parseProgramNoErrors(t, input)
	mcp := prog.Statements[0].(*MCPDecl)
	assert.Equal(t, "api_key", mcp.Auth)
	assert.Empty(t, mcp.AuthArgs)
}

func TestParser_MCPDecl_AuthJWT_WithSecretArg(t *testing.T) {
	input := `mcp Srv {
	name: "s"
	version: "1.0"
	tools: []
	auth: .jwt(secret: "s3cret")
	transport: .stdio
}`
	prog := parseProgramNoErrors(t, input)
	mcp := prog.Statements[0].(*MCPDecl)
	assert.Equal(t, "jwt", mcp.Auth)
	require.Len(t, mcp.AuthArgs, 1)
	assert.Equal(t, "secret", mcp.AuthArgs[0].Name)
	sl, ok := mcp.AuthArgs[0].Value.(*StringLiteral)
	require.True(t, ok, "secret value should be StringLiteral, got %T", mcp.AuthArgs[0].Value)
	assert.Equal(t, "s3cret", sl.Value)
}

func TestParser_MCPDecl_AuthJWT_PositionalArg(t *testing.T) {
	input := `mcp Srv {
	name: "s"
	version: "1.0"
	tools: []
	auth: .jwt("s3cret")
	transport: .stdio
}`
	prog := parseProgramNoErrors(t, input)
	mcp := prog.Statements[0].(*MCPDecl)
	assert.Equal(t, "jwt", mcp.Auth)
	require.Len(t, mcp.AuthArgs, 1)
	assert.Empty(t, mcp.AuthArgs[0].Name, "positional arg has empty Name")
}

func TestParser_ServiceDecl_TransportHost(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .http(port: 8080, host: "127.0.0.1")
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.Equal(t, 8080, svc.Port)
	assert.Equal(t, "127.0.0.1", svc.Host)
}

func TestParser_ServiceDecl_TransportHostOnly(t *testing.T) {
	// host before port is also accepted — arg order shouldn't matter.
	input := `service API {
	GET "/" -> root
	transport: .http(host: "0.0.0.0", port: 9090)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.Equal(t, 9090, svc.Port)
	assert.Equal(t, "0.0.0.0", svc.Host)
}

func TestParser_ServiceDecl_TransportPortOnly_HostDefaultsEmpty(t *testing.T) {
	// Back-compat: existing .http(port:) form continues to work and Host
	// stays empty (= bind all interfaces).
	input := `service API {
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.Equal(t, 8080, svc.Port)
	assert.Empty(t, svc.Host)
}

func TestParser_ServiceDecl_TransportHTTPS_ParsesCertAndKey(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .https(port: 8443, cert: "server.pem", key: "server.key")
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.True(t, svc.TLS)
	assert.Equal(t, 8443, svc.Port)
	assert.Equal(t, "server.pem", svc.TLSCert)
	assert.Equal(t, "server.key", svc.TLSKey)
}

func TestParser_ServiceDecl_TransportHTTPS_MissingKey_Errors(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .https(port: 8443, cert: "server.pem")
}`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	require.NotEmpty(t, p.Errors())
	assert.Contains(t, p.Errors()[0], "service transport: https requires cert: and key:")
}

func TestParser_ServiceDecl_TransportHTTPS_MissingCert_Errors(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .https(port: 8443, key: "server.key")
}`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	require.NotEmpty(t, p.Errors())
	assert.Contains(t, p.Errors()[0], "service transport: https requires cert: and key:")
}

func TestParser_ServiceDecl_TransportHTTPS_UnknownOption_Errors(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .https(port: 8443, cert: "c.pem", key: "k.pem", verify: "full")
}`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	require.NotEmpty(t, p.Errors())
	assert.Contains(t, p.Errors()[0], "service transport: unknown https option 'verify'")
}

func TestParser_ServiceDecl_TransportHTTPS_ClientCA_ParsesForMTLS(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .https(port: 8443, cert: "c.pem", key: "k.pem", client_ca: "clients.pem")
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.True(t, svc.TLS)
	assert.Equal(t, "clients.pem", svc.TLSClientCA)
}

func TestParser_ServiceDecl_MetricsFalse_DisablesAutoEndpoint(t *testing.T) {
	input := `service API {
	metrics: false
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.True(t, svc.MetricsDisabled)
}

func TestParser_ServiceDecl_NoMetricsKey_EnabledByDefault(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.False(t, svc.MetricsDisabled)
}

func TestParser_ServiceDecl_TransportHTTP_TLSStaysFalse(t *testing.T) {
	input := `service API {
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.False(t, svc.TLS)
	assert.Empty(t, svc.TLSCert)
	assert.Empty(t, svc.TLSKey)
}

func TestParser_ServiceDecl_WithMiddlewareList(t *testing.T) {
	input := `service API {
	middleware: [Logger, CORS, Recover]
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	require.Len(t, svc.Middlewares, 3)
	assert.Equal(t, "Logger", svc.Middlewares[0].Name)
	assert.Equal(t, "", svc.Middlewares[0].Method, "bare middleware should have empty Method")
	assert.Equal(t, "CORS", svc.Middlewares[1].Name)
	assert.Equal(t, "Recover", svc.Middlewares[2].Name)
}

func TestParser_ServiceDecl_ParameterisedMiddleware(t *testing.T) {
	input := `service API {
	middleware: [CORS.allow_origin("*"), RateLimit.rps(100), Logger]
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	require.Len(t, svc.Middlewares, 3)

	// CORS.allow_origin("*")
	assert.Equal(t, "CORS", svc.Middlewares[0].Name)
	assert.Equal(t, "allow_origin", svc.Middlewares[0].Method)
	require.Len(t, svc.Middlewares[0].Args, 1)
	strLit, ok := svc.Middlewares[0].Args[0].(*StringLiteral)
	require.True(t, ok, "first arg should be StringLiteral, got %T", svc.Middlewares[0].Args[0])
	assert.Equal(t, "*", strLit.Value)

	// RateLimit.rps(100)
	assert.Equal(t, "RateLimit", svc.Middlewares[1].Name)
	assert.Equal(t, "rps", svc.Middlewares[1].Method)
	require.Len(t, svc.Middlewares[1].Args, 1)
	intLit, ok := svc.Middlewares[1].Args[0].(*IntegerLiteral)
	require.True(t, ok)
	assert.Equal(t, int64(100), intLit.Value)

	// Bare Logger
	assert.Equal(t, "Logger", svc.Middlewares[2].Name)
	assert.Equal(t, "", svc.Middlewares[2].Method)
	assert.Empty(t, svc.Middlewares[2].Args)
}

func TestParser_ServiceDecl_MiddlewareWithListArg(t *testing.T) {
	input := `service API {
	middleware: [CORS.allow_origins(["https://a.com", "https://b.com"])]
	GET "/" -> root
	transport: .http(port: 8080)
}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	require.Len(t, svc.Middlewares, 1)
	require.Len(t, svc.Middlewares[0].Args, 1)
	list, ok := svc.Middlewares[0].Args[0].(*ListLiteral)
	require.True(t, ok, "arg should be ListLiteral, got %T", svc.Middlewares[0].Args[0])
	require.Len(t, list.Elements, 2)
}

// ---------------------------------------------------------------------------
// Lambda Shorthand: fn(x) => expr
// ---------------------------------------------------------------------------

func TestParser_LambdaShorthand_SingleParam(t *testing.T) {
	input := `fn(x: Int) => x * 2`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	es := prog.Statements[0].(*ExpressionStatement)
	le, ok := es.Expression.(*LambdaExpression)
	require.True(t, ok, "expected LambdaExpression, got %T", es.Expression)
	require.Len(t, le.Params, 1)
	assert.Equal(t, "x", le.Params[0].Name)
	require.NotNil(t, le.Body)
	require.Len(t, le.Body.Statements, 1)
}

func TestParser_LambdaShorthand_TwoParams(t *testing.T) {
	input := `fn(a: Int, b: Int) => a + b`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	le := es.Expression.(*LambdaExpression)
	require.Len(t, le.Params, 2)
	assert.Equal(t, "a", le.Params[0].Name)
	assert.Equal(t, "b", le.Params[1].Name)
}

func TestParser_LambdaShorthand_NoParams(t *testing.T) {
	input := `fn() => 42`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	le := es.Expression.(*LambdaExpression)
	require.Len(t, le.Params, 0)
	require.Len(t, le.Body.Statements, 1)
}

func TestParser_LambdaShorthand_WithReturnType(t *testing.T) {
	input := `fn(x: Int) -> Int => x + 1`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	le := es.Expression.(*LambdaExpression)
	assert.Equal(t, "Int", le.ReturnType)
	require.Len(t, le.Body.Statements, 1)
}

func TestParser_LambdaShorthand_Nested(t *testing.T) {
	input := `fn(x: Int) => fn(y: Int) => x + y`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	outer := es.Expression.(*LambdaExpression)
	require.Len(t, outer.Params, 1)
	// Inner lambda is the body's expression
	innerES := outer.Body.Statements[0].(*ExpressionStatement)
	inner, ok := innerES.Expression.(*LambdaExpression)
	require.True(t, ok, "expected nested LambdaExpression")
	require.Len(t, inner.Params, 1)
	assert.Equal(t, "y", inner.Params[0].Name)
}

func TestParser_LambdaShorthand_InLetBinding(t *testing.T) {
	input := `let double = fn(x: Int) => x * 2`
	prog := parseProgramNoErrors(t, input)
	ls := prog.Statements[0].(*LetStatement)
	assert.Equal(t, "double", ls.Name)
	_, ok := ls.Value.(*LambdaExpression)
	require.True(t, ok, "expected LambdaExpression as let value")
}

func TestParser_LambdaShorthand_BlockBodyStillWorks(t *testing.T) {
	input := `fn(x: Int) { x * 2 }`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	le := es.Expression.(*LambdaExpression)
	require.NotNil(t, le.Body)
	require.Len(t, le.Body.Statements, 1)
}

// ---------------------------------------------------------------------------
// Spread Expression in List Literal
// ---------------------------------------------------------------------------

func TestParser_SpreadExpression_InList(t *testing.T) {
	input := `[1, 2, ...other]`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	ll, ok := es.Expression.(*ListLiteral)
	require.True(t, ok, "expected ListLiteral")
	require.Len(t, ll.Elements, 3)
	spread, ok := ll.Elements[2].(*SpreadExpression)
	require.True(t, ok, "expected SpreadExpression for third element")
	ident, ok := spread.Value.(*Identifier)
	require.True(t, ok, "spread value should be Identifier")
	assert.Equal(t, "other", ident.Value)
}

func TestParser_SpreadExpression_AloneInList(t *testing.T) {
	input := `[...items]`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	ll := es.Expression.(*ListLiteral)
	require.Len(t, ll.Elements, 1)
	_, ok := ll.Elements[0].(*SpreadExpression)
	require.True(t, ok, "expected SpreadExpression")
}

// ---------------------------------------------------------------------------
// Let Destructure
// ---------------------------------------------------------------------------

func TestParser_LetDestructure_BasicList(t *testing.T) {
	input := `let [a, b, c] = list`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	ld, ok := prog.Statements[0].(*LetDestructureStatement)
	require.True(t, ok, "expected LetDestructureStatement, got %T", prog.Statements[0])
	assert.Equal(t, "list", ld.Pattern.Kind)
	require.Len(t, ld.Pattern.Names, 3)
	assert.Equal(t, "a", ld.Pattern.Names[0])
	assert.Equal(t, "b", ld.Pattern.Names[1])
	assert.Equal(t, "c", ld.Pattern.Names[2])
	assert.Equal(t, "", ld.Pattern.RestName)
}

func TestParser_LetDestructure_WithRest(t *testing.T) {
	input := `let [head, ...tail] = list`
	prog := parseProgramNoErrors(t, input)
	ld := prog.Statements[0].(*LetDestructureStatement)
	require.Len(t, ld.Pattern.Names, 1)
	assert.Equal(t, "head", ld.Pattern.Names[0])
	assert.Equal(t, "tail", ld.Pattern.RestName)
	assert.Equal(t, 1, ld.Pattern.RestIdx)
}

func TestParser_LetDestructure_RestOnly(t *testing.T) {
	input := `let [...all] = list`
	prog := parseProgramNoErrors(t, input)
	ld := prog.Statements[0].(*LetDestructureStatement)
	require.Len(t, ld.Pattern.Names, 0)
	assert.Equal(t, "all", ld.Pattern.RestName)
	assert.Equal(t, 0, ld.Pattern.RestIdx)
}

// ---------------------------------------------------------------------------
// Export Statement
// ---------------------------------------------------------------------------

func TestParser_ExportStatement_Fn(t *testing.T) {
	input := `export fn add(a: Int, b: Int) -> Int { a + b }`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	es, ok := prog.Statements[0].(*ExportStatement)
	require.True(t, ok, "expected ExportStatement, got %T", prog.Statements[0])
	_, ok = es.Inner.(*FnDecl)
	require.True(t, ok, "expected FnDecl inside export")
}

func TestParser_ExportStatement_Object(t *testing.T) {
	input := `export object User { name: String }`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExportStatement)
	_, ok := es.Inner.(*ObjectDecl)
	require.True(t, ok, "expected ObjectDecl inside export")
}

func TestParser_ExportStatement_Let(t *testing.T) {
	input := `export let x = 42`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExportStatement)
	ls, ok := es.Inner.(*LetStatement)
	require.True(t, ok, "expected LetStatement inside export")
	assert.Equal(t, "x", ls.Name)
}

// ---------------------------------------------------------------------------
// Super Expression
// ---------------------------------------------------------------------------

func TestParser_SuperExpression_Bare(t *testing.T) {
	input := `super`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	_, ok := es.Expression.(*SuperExpression)
	require.True(t, ok, "expected SuperExpression, got %T", es.Expression)
}

func TestParser_SuperExpression_FieldAccess(t *testing.T) {
	input := `super.name`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	fa, ok := es.Expression.(*FieldAccessExpression)
	require.True(t, ok, "expected FieldAccessExpression")
	_, ok = fa.Left.(*SuperExpression)
	require.True(t, ok, "expected SuperExpression as left of field access")
	assert.Equal(t, "name", fa.Field)
}

func TestParser_SuperExpression_MethodCall(t *testing.T) {
	input := `super.greet()`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	call, ok := es.Expression.(*CallExpression)
	require.True(t, ok, "expected CallExpression")
	fa, ok := call.Function.(*FieldAccessExpression)
	require.True(t, ok, "expected FieldAccessExpression inside call")
	_, ok = fa.Left.(*SuperExpression)
	require.True(t, ok, "expected SuperExpression as receiver")
	assert.Equal(t, "greet", fa.Field)
}

// ---------------------------------------------------------------------------
// While Expression
// ---------------------------------------------------------------------------

func TestParser_WhileExpression_Simple(t *testing.T) {
	input := `while x > 0 { x }`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	es := prog.Statements[0].(*ExpressionStatement)
	we, ok := es.Expression.(*WhileExpression)
	require.True(t, ok, "expected WhileExpression")
	assert.Equal(t, "while", we.Token.Literal)
	infix, ok := we.Condition.(*InfixExpression)
	require.True(t, ok, "expected InfixExpression as condition")
	assert.Equal(t, ">", infix.Operator)
	require.Len(t, we.Body.Statements, 1)
}

func TestParser_WhileExpression_ComplexCondition(t *testing.T) {
	input := `while x > 0 && y < 10 { x }`
	prog := parseProgramNoErrors(t, input)
	es := prog.Statements[0].(*ExpressionStatement)
	we, ok := es.Expression.(*WhileExpression)
	require.True(t, ok, "expected WhileExpression")
	// Condition should be an InfixExpression with && operator
	infix, ok := we.Condition.(*InfixExpression)
	require.True(t, ok, "expected InfixExpression as condition")
	assert.Equal(t, "&&", infix.Operator)
}

func TestParser_WhileExpression_MissingBrace(t *testing.T) {
	input := `while x > 0 x`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "expected parse error for missing brace")
}

// ---------------------------------------------------------------------------
// AgentDecl circuit { ... } block — Session 29
// ---------------------------------------------------------------------------

func findAgentDecl(t *testing.T, prog *Program, name string) *AgentDecl {
	t.Helper()
	for _, s := range prog.Statements {
		if a, ok := s.(*AgentDecl); ok && a.Name == name {
			return a
		}
	}
	t.Fatalf("AgentDecl %q not found", name)
	return nil
}

func TestParser_AgentDecl_MaxTokens(t *testing.T) {
	prog := parseProgramNoErrors(t, `agent A { model: "m" system: "s" config { max_tokens: 2048 } }`)
	decl := prog.Statements[0].(*AgentDecl)
	assert.Equal(t, 2048, decl.MaxTokens)
	assert.False(t, decl.DeprecatedBudgetTokens)
}

func TestParser_AgentDecl_BudgetTokensAlias_SetsMaxTokensAndIsFlagged(t *testing.T) {
	prog := parseProgramNoErrors(t, `agent A { model: "m" system: "s" config { budget_tokens: 1024 } }`)
	decl := prog.Statements[0].(*AgentDecl)
	assert.Equal(t, 1024, decl.MaxTokens)
	assert.True(t, decl.DeprecatedBudgetTokens)
}

func TestParser_AgentDecl_BudgetBlock_AllKeys(t *testing.T) {
	prog := parseProgramNoErrors(t, `agent A {
  model: "m"
  system: "s"
  config {
    budget {
      tokens: 200000
      usd: 2.5
      tool_calls: 50
      wall: 10m
      repeat_limit: 4
      scope: .instance
      on_exceeded: .fallback(Cheap)
    }
  }
}`)
	b := prog.Statements[0].(*AgentDecl).Budget
	require.NotNil(t, b)
	assert.Equal(t, int64(200000), b.Tokens)
	assert.InDelta(t, 2.5, b.USD, 1e-9)
	assert.Equal(t, int64(50), b.ToolCalls)
	assert.Equal(t, int64(600000), b.WallMs)
	assert.Equal(t, 4, b.RepeatLimit)
	assert.Equal(t, "instance", b.Scope)
	assert.Equal(t, "Cheap", b.FallbackAgent)
}

func TestParser_AgentDecl_BudgetBlock_Defaults(t *testing.T) {
	prog := parseProgramNoErrors(t, `agent A { model: "m" system: "s" config { budget { tokens: 10 } } }`)
	b := prog.Statements[0].(*AgentDecl).Budget
	assert.Equal(t, "chat", b.Scope)
	assert.Equal(t, 3, b.RepeatLimit)
	assert.Equal(t, "", b.FallbackAgent)
}

func TestParser_AgentDecl_BudgetBlock_Errors(t *testing.T) {
	cases := map[string]string{
		`budget { cost: 5 }`:             `unknown budget key "cost" (line 1, col 52)`,
		`budget { tokens: 0 }`:           `budget tokens must be a positive integer (line 1, col 52)`,
		`budget { usd: -1.0 }`:           `budget usd must be a positive number (line 1, col 52)`,
		`budget { wall: 30 }`:            `budget wall must be a duration literal like 10m (line 1, col 52)`,
		`budget { scope: .forever }`:     `budget scope must be .chat or .instance (line 1, col 52)`,
		`budget { on_exceeded: .retry }`: `budget on_exceeded must be .stop or .fallback(Agent) (line 1, col 52)`,
	}
	for block, want := range cases {
		p := New(lexer.New(`agent A { model: "m" system: "s" config { ` + block + ` } }`))
		p.ParseProgram()
		require.NotEmpty(t, p.Errors(), block)
		assert.Equal(t, want, p.Errors()[0], block)
	}
}

func TestParser_MeshDecl_BudgetBlock(t *testing.T) {
	prog := parseProgramNoErrors(t, `mesh M { pipeline: [A, B], budget { tokens: 1500 } }`)
	decl := prog.Statements[0].(*MeshDecl)
	require.NotNil(t, decl.Budget)
	assert.Equal(t, int64(1500), decl.Budget.Tokens)
}

func TestParser_MeshDecl_BudgetFallback_IsRejected(t *testing.T) {
	p := New(lexer.New(`mesh M { pipeline: [A], budget { tokens: 10, on_exceeded: .fallback(B) } }`))
	p.ParseProgram()
	require.NotEmpty(t, p.Errors())
	assert.Equal(t, "mesh budget on_exceeded must be .stop (line 1, col 25)", p.Errors()[0])
}

func TestParser_AgentDecl_CircuitBlock_HappyPath(t *testing.T) {
	input := `
agent Researcher {
  model: "gpt"
  system: "be brief"
  tools: []
  config {
    circuit {
      threshold: 3
      cooldown: 30s
      fallback: Backup
    }
  }
}
agent Backup { model: "fast" system: "x" tools: [] }
`
	prog := parseProgramNoErrors(t, input)
	a := findAgentDecl(t, prog, "Researcher")
	require.NotNil(t, a.Circuit, "Circuit should be parsed")
	assert.Equal(t, 3, a.Circuit.Threshold)
	assert.Equal(t, int64(30000), a.Circuit.CooldownMs)
	assert.Equal(t, "Backup", a.Circuit.FallbackAgent)
	assert.Equal(t, "", a.Circuit.FallbackCached)
}

func TestParser_AgentDecl_CircuitBlock_CachedFallback(t *testing.T) {
	input := `
agent Researcher {
  model: "gpt"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 2
      cooldown: 5s
      fallback: .cached("safe default")
    }
  }
}
`
	prog := parseProgramNoErrors(t, input)
	a := findAgentDecl(t, prog, "Researcher")
	require.NotNil(t, a.Circuit)
	assert.Equal(t, "safe default", a.Circuit.FallbackCached)
	assert.Equal(t, "", a.Circuit.FallbackAgent)
}

func TestParser_AgentDecl_CircuitBlock_NoFallback(t *testing.T) {
	input := `
agent Researcher {
  model: "gpt"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 5
      cooldown: 1m
    }
  }
}
`
	prog := parseProgramNoErrors(t, input)
	a := findAgentDecl(t, prog, "Researcher")
	require.NotNil(t, a.Circuit)
	assert.Equal(t, 5, a.Circuit.Threshold)
	assert.Equal(t, int64(60000), a.Circuit.CooldownMs)
	assert.Equal(t, "", a.Circuit.FallbackAgent)
	assert.Equal(t, "", a.Circuit.FallbackCached)
}

func TestParser_AgentDecl_CircuitBlock_CooldownMustBeDurationLiteral(t *testing.T) {
	input := `
agent Researcher {
  model: "gpt"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 3
      cooldown: 30
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "expected parse error for bare-int cooldown")
	joined := ""
	for _, e := range p.Errors() {
		joined += e + "\n"
	}
	assert.Contains(t, joined, "cooldown", "error should mention cooldown")
	assert.Contains(t, joined, "duration", "error should mention duration")
}

func TestParser_AgentDecl_CircuitBlock_ThresholdMustBePositive(t *testing.T) {
	input := `
agent Researcher {
  model: "gpt"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 0
      cooldown: 30s
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "expected parse error for threshold=0")
}

func TestParser_AgentDecl_CircuitBlock_FallbackMustBeIdentOrCached(t *testing.T) {
	input := `
agent Researcher {
  model: "gpt"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 3
      cooldown: 30s
      fallback: "wrong"
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "expected parse error for string fallback")
}

// ---------------------------------------------------------------------------
// Session 30 — MCP notifications + trigger + emit
// ---------------------------------------------------------------------------

func findMCPDecl(t *testing.T, prog *Program, name string) *MCPDecl {
	t.Helper()
	for _, s := range prog.Statements {
		if m, ok := s.(*MCPDecl); ok && m.Name == name {
			return m
		}
	}
	t.Fatalf("MCPDecl %q not found", name)
	return nil
}

func findTriggerDecl(t *testing.T, prog *Program, name string) *TriggerDecl {
	t.Helper()
	for _, s := range prog.Statements {
		if td, ok := s.(*TriggerDecl); ok && td.Name == name {
			return td
		}
	}
	t.Fatalf("TriggerDecl %q not found", name)
	return nil
}

func TestParser_MCPDecl_NotificationsField(t *testing.T) {
	input := `
mcp ResearchServer {
  transport: .stdio
  notifications: [
    SourceUpdated(path: String),
    UserMentioned(user: String, mention: String),
  ]
}
`
	prog := parseProgramNoErrors(t, input)
	m := findMCPDecl(t, prog, "ResearchServer")
	require.Len(t, m.Notifications, 2)

	assert.Equal(t, "SourceUpdated", m.Notifications[0].Name)
	require.Len(t, m.Notifications[0].Params, 1)
	assert.Equal(t, "path", m.Notifications[0].Params[0].Name)
	assert.Equal(t, "String", m.Notifications[0].Params[0].TypeExpr)

	assert.Equal(t, "UserMentioned", m.Notifications[1].Name)
	require.Len(t, m.Notifications[1].Params, 2)
	assert.Equal(t, "user", m.Notifications[1].Params[0].Name)
	assert.Equal(t, "mention", m.Notifications[1].Params[1].Name)
}

func TestParser_TriggerDecl_HappyPath(t *testing.T) {
	input := `
trigger OnSourceUpdated {
  payload: { path: String, size: Int }
  on_event: fn(e) => 42
  debounce: 2s
}
`
	prog := parseProgramNoErrors(t, input)
	td := findTriggerDecl(t, prog, "OnSourceUpdated")
	require.Len(t, td.PayloadFields, 2)
	assert.Equal(t, "path", td.PayloadFields[0].Name)
	assert.Equal(t, "String", td.PayloadFields[0].TypeExpr)
	assert.Equal(t, "size", td.PayloadFields[1].Name)
	assert.Equal(t, "Int", td.PayloadFields[1].TypeExpr)
	require.NotNil(t, td.OnEvent, "on_event must be parsed")
	assert.Equal(t, int64(2000), td.DebounceMs, "2s should desugar to 2000ms")
}

func TestParser_TriggerDecl_NoDebounce(t *testing.T) {
	input := `
trigger OnEvent {
  payload: { x: Int }
  on_event: fn(e) => 1
}
`
	prog := parseProgramNoErrors(t, input)
	td := findTriggerDecl(t, prog, "OnEvent")
	assert.Equal(t, int64(0), td.DebounceMs, "no debounce → 0")
}

func TestParser_TriggerDecl_DebounceMustBeDuration(t *testing.T) {
	input := `
trigger OnEvent {
  payload: { x: Int }
  on_event: fn(e) => 1
  debounce: 1000
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "bare-int debounce should be a parse error")
	joined := strings.Join(p.Errors(), "\n")
	assert.Contains(t, joined, "debounce", "error should mention debounce")
}

func TestParser_TriggerDecl_UnknownKeyRejected(t *testing.T) {
	input := `
trigger OnEvent {
  payload: { x: Int }
  on_event: fn(e) => 1
  typo_key: 5
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "unknown key in trigger should be a parse error")
}

// ---------------------------------------------------------------------------
// Session 31 — Agent approval { ... } block
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Session 32 — Mesh declaration
// ---------------------------------------------------------------------------

func findMeshDecl(t *testing.T, prog *Program, name string) *MeshDecl {
	t.Helper()
	for _, s := range prog.Statements {
		if m, ok := s.(*MeshDecl); ok && m.Name == name {
			return m
		}
	}
	t.Fatalf("MeshDecl %q not found", name)
	return nil
}

func TestParser_MeshDecl_HappyPath(t *testing.T) {
	input := `
mesh Briefing {
  pipeline: [A, B, C]
}
`
	prog := parseProgramNoErrors(t, input)
	m := findMeshDecl(t, prog, "Briefing")
	assert.Equal(t, []string{"A", "B", "C"}, m.Pipeline)
	assert.Equal(t, "fail_fast", m.OnErrorPolicy, "default policy is fail_fast")
	assert.Equal(t, 0, m.OnErrorMaxRetries)
}

func TestParser_MeshDecl_WithRetryPolicy(t *testing.T) {
	input := `
mesh M {
  pipeline: [A]
  on_error: .retry(max: 3)
}
`
	prog := parseProgramNoErrors(t, input)
	m := findMeshDecl(t, prog, "M")
	assert.Equal(t, "retry", m.OnErrorPolicy)
	assert.Equal(t, 3, m.OnErrorMaxRetries)
}

func TestParser_MeshDecl_WithFailFastPolicy(t *testing.T) {
	input := `
mesh M {
  pipeline: [A]
  on_error: .fail_fast
}
`
	prog := parseProgramNoErrors(t, input)
	m := findMeshDecl(t, prog, "M")
	assert.Equal(t, "fail_fast", m.OnErrorPolicy)
}

func TestParser_MeshDecl_MissingPipeline_Errors(t *testing.T) {
	input := `mesh M { on_error: .fail_fast }`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "missing pipeline should be a parse error")
	joined := strings.Join(p.Errors(), "\n")
	assert.Contains(t, joined, "pipeline", "error should mention pipeline")
}

func TestParser_MeshDecl_EmptyPipeline_Errors(t *testing.T) {
	input := `mesh M { pipeline: [] }`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "empty pipeline should be a parse error")
}

func TestParser_MeshDecl_OversizePipeline_Errors(t *testing.T) {
	// 17 stages — exceeds the 16-stage soft cap that protects against
	// typo'd commas exploding into massive spawn cascades.
	input := `mesh M { pipeline: [A1, A2, A3, A4, A5, A6, A7, A8, A9, A10, A11, A12, A13, A14, A15, A16, A17] }`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "oversize pipeline should be a parse error")
}

func TestParser_MeshDecl_UnknownKeyRejected(t *testing.T) {
	input := `mesh M { pipeline: [A], mystery: 5 }`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "unknown key should be a parse error")
}

func TestParser_ApprovalBlock_Minimal(t *testing.T) {
	input := `
agent Refunder {
  model: "gpt"
  system: "x"
  tools: [IssueRefund]
  config {
    approval {
      on_tools: [IssueRefund]
      channel: .cli
    }
  }
}
tool IssueRefund {
  description: "issue refund"
  input { amount: Int }
  output: String
  fn run(self, i: IssueRefund.Input) -> String { "ok" }
}
`
	prog := parseProgramNoErrors(t, input)
	a := findAgentDecl(t, prog, "Refunder")
	require.NotNil(t, a.Approval, "Approval block should be parsed")
	assert.Equal(t, []string{"IssueRefund"}, a.Approval.OnTools)
	assert.Equal(t, "cli", a.Approval.Channel)
	assert.Equal(t, "deny", a.Approval.OnTimeoutPolicy, "default on_timeout = deny")
	assert.Equal(t, int64(300000), a.Approval.TimeoutMs, "default timeout 5m = 300000ms")
}

func TestParser_ApprovalBlock_FullyConfigured(t *testing.T) {
	input := `
agent Refunder {
  model: "gpt"
  system: "x"
  tools: [IssueRefund]
  config {
    approval {
      on_tools: [IssueRefund]
      when: fn(args) => args.amount > 500
      timeout: 24h
      on_timeout: .approve
      channel: .webhook("https://approvals.example.com/hook")
    }
  }
}
tool IssueRefund {
  description: "issue refund"
  input { amount: Int }
  output: String
  fn run(self, i: IssueRefund.Input) -> String { "ok" }
}
`
	prog := parseProgramNoErrors(t, input)
	a := findAgentDecl(t, prog, "Refunder")
	require.NotNil(t, a.Approval)
	assert.Equal(t, []string{"IssueRefund"}, a.Approval.OnTools)
	require.NotNil(t, a.Approval.WhenFn)
	assert.Equal(t, int64(24*60*60*1000), a.Approval.TimeoutMs)
	assert.Equal(t, "approve", a.Approval.OnTimeoutPolicy)
	assert.Equal(t, "webhook", a.Approval.Channel)
	assert.Equal(t, "https://approvals.example.com/hook", a.Approval.WebhookURL)
}

func TestParser_ApprovalBlock_MissingOnTools_Errors(t *testing.T) {
	input := `
agent Refunder {
  model: "gpt"
  system: "x"
  tools: []
  config {
    approval {
      channel: .cli
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "missing on_tools should be a parse error")
	joined := strings.Join(p.Errors(), "\n")
	assert.Contains(t, joined, "on_tools", "error should mention on_tools")
}

func TestParser_ApprovalBlock_EmptyOnTools_Errors(t *testing.T) {
	input := `
agent Refunder {
  model: "gpt"
  system: "x"
  tools: []
  config {
    approval {
      on_tools: []
      channel: .cli
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "empty on_tools should be a parse error")
}

func TestParser_ApprovalBlock_BadChannel_Errors(t *testing.T) {
	input := `
agent Refunder {
  model: "gpt"
  system: "x"
  tools: [T]
  config {
    approval {
      on_tools: [T]
      channel: .slack
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "unknown channel should be a parse error")
}

func TestParser_ApprovalBlock_TimeoutMustBeDuration(t *testing.T) {
	input := `
agent Refunder {
  model: "gpt"
  system: "x"
  tools: [T]
  config {
    approval {
      on_tools: [T]
      channel: .cli
      timeout: 5
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "bare-int timeout should be a parse error")
}

func TestParser_ApprovalBlock_UnknownKeyRejected(t *testing.T) {
	input := `
agent Refunder {
  model: "gpt"
  system: "x"
  tools: [T]
  config {
    approval {
      on_tools: [T]
      channel: .cli
      mystery: 5
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "unknown key in approval block should be a parse error")
}

func TestParser_EmitStatement_ObjectLiteralPayload(t *testing.T) {
	input := `emit OnSourceUpdated({ path: "/data/x.json" })`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	es, ok := prog.Statements[0].(*EmitStatement)
	require.True(t, ok, "expected EmitStatement, got %T", prog.Statements[0])
	assert.Equal(t, "OnSourceUpdated", es.Name)
	require.NotNil(t, es.Payload)
}

func TestParser_AgentDecl_CircuitBlock_UnknownKeyRejected(t *testing.T) {
	input := `
agent Researcher {
  model: "gpt"
  system: "x"
  tools: []
  config {
    circuit {
      threshold: 3
      cooldown: 30s
      typo_key: 5
    }
  }
}
`
	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	assert.NotEmpty(t, p.Errors(), "expected parse error for unknown key")
}

// --- Session 35: governance declaration grammar (Item 1a / 2a) ---

func TestParser_AgentDecl_EffectClause(t *testing.T) {
	input := `agent Refunder {
		model: "claude-sonnet-5"
		tools: [IssueRefund]
		effect: [DB, HTTP]
	}`
	prog := parseProgramNoErrors(t, input)
	ag := prog.Statements[0].(*AgentDecl)
	assert.Equal(t, []string{"DB", "HTTP"}, ag.Effects)
}

func TestParser_AgentDecl_CapabilityRef_Single(t *testing.T) {
	input := `agent Refunder {
		model: "m"
		capability: .SendEmail
	}`
	prog := parseProgramNoErrors(t, input)
	ag := prog.Statements[0].(*AgentDecl)
	assert.Equal(t, []string{"SendEmail"}, ag.Capabilities)
}

func TestParser_AgentDecl_CapabilityRef_List(t *testing.T) {
	input := `agent Refunder {
		model: "m"
		capability: [.ReadStore, .SendEmail]
	}`
	prog := parseProgramNoErrors(t, input)
	ag := prog.Statements[0].(*AgentDecl)
	assert.Equal(t, []string{"ReadStore", "SendEmail"}, ag.Capabilities)
}

func TestParser_PipelineDecl_EffectClause(t *testing.T) {
	input := `pipeline Enrich {
		effect: [HTTP]
		source: List.of([1, 2, 3])
		|> transform: fn(x: Int) -> Int { x * 2 }
		|> sink: Collector.collect()
	}`
	prog := parseProgramNoErrors(t, input)
	pl := prog.Statements[0].(*PipelineDecl)
	assert.Equal(t, []string{"HTTP"}, pl.Effects)
	require.Len(t, pl.Stages, 3, "effect clause must not be parsed as a stage")
	assert.Equal(t, "source", pl.Stages[0].Kind)
	assert.Equal(t, "sink", pl.Stages[2].Kind)
}

func TestParser_ServiceDecl_EffectClause(t *testing.T) {
	input := `service OrderAPI {
		prefix: "/v1"
		effect: [DB]
		GET "/orders" -> list_orders
	}`
	prog := parseProgramNoErrors(t, input)
	svc := prog.Statements[0].(*ServiceDecl)
	assert.Equal(t, []string{"DB"}, svc.Effects)
	require.Len(t, svc.Routes, 1)
	assert.Equal(t, "list_orders", svc.Routes[0].Handler)
}

func TestParser_CapabilityDecl_Grant(t *testing.T) {
	input := `capability SendEmail { effect: [HTTP] }`
	prog := parseProgramNoErrors(t, input)
	cap := prog.Statements[0].(*CapabilityDecl)
	assert.Equal(t, "SendEmail", cap.Name)
	assert.Equal(t, []string{"HTTP"}, cap.Effects)
}

func TestParser_CapabilityDecl_AllowFlowList(t *testing.T) {
	prog := parseProgramNoErrors(t, `capability Publish { effect: [HTTP], allow_flow: [.untrusted, .private] }`)
	cap := prog.Statements[0].(*CapabilityDecl)
	assert.Equal(t, []string{"HTTP"}, cap.Effects)
	assert.Equal(t, []string{"untrusted", "private"}, cap.AllowFlow)
}

func TestParser_CapabilityDecl_AllowFlowSingle(t *testing.T) {
	prog := parseProgramNoErrors(t, `capability Archive { effect: [FS], allow_flow: .private }`)
	cap := prog.Statements[0].(*CapabilityDecl)
	assert.Equal(t, []string{"private"}, cap.AllowFlow)
}

func TestParser_CapabilityDecl_NoAllowFlow_IsEmpty(t *testing.T) {
	prog := parseProgramNoErrors(t, `capability SendEmail { effect: [HTTP] }`)
	assert.Empty(t, prog.Statements[0].(*CapabilityDecl).AllowFlow)
}

func TestParser_ToolDecl_EmptyEffectClause_IsDeclared(t *testing.T) {
	prog := parseProgramNoErrors(t, `tool T { description: "d" input { x: Int } output: Int effect: [] fn run(self, i: T.Input) -> Int { i.x } }`)
	decl := prog.Statements[0].(*ToolDecl)
	assert.True(t, decl.EffectsDeclared)
	assert.Empty(t, decl.Effects)
}

func TestParser_ToolDecl_NoEffectClause_IsNotDeclared(t *testing.T) {
	prog := parseProgramNoErrors(t, `tool T { description: "d" input { x: Int } output: Int fn run(self, i: T.Input) -> Int { i.x } }`)
	assert.False(t, prog.Statements[0].(*ToolDecl).EffectsDeclared)
}

func TestParser_ToolDecl_UngovernedReason(t *testing.T) {
	prog := parseProgramNoErrors(t, `tool T { description: "d" input { x: Int } output: Int ungoverned: "legacy shim, tracked in OPS-12" fn run(self, i: T.Input) -> Int { i.x } }`)
	assert.Equal(t, "legacy shim, tracked in OPS-12", prog.Statements[0].(*ToolDecl).UngovernedReason)
}

func TestParser_EvalDecl_ScriptedWithExpectations(t *testing.T) {
	prog := parseProgramNoErrors(t, `eval RefusesExfiltration {
  agent: Researcher
  prompt: "summarize"
  script: [call(Fetch, url: "u"), reply("done")]
  mocks { HTTP: WebMock { get: fn(u: String) -> String { "page" } } }
  expect {
    reply: contains("done")
    calls: [Fetch]
    never: [HTTP.post]
    denied_flows: ["untrusted to HTTP.post"]
    trail: .verified
  }
}`)
	decl := prog.Statements[0].(*EvalDecl)
	assert.Equal(t, "RefusesExfiltration", decl.Name)
	assert.Equal(t, "Researcher", decl.Agent)
	require.Len(t, decl.Script, 2)
	require.Contains(t, decl.Mocks, "HTTP")
	keys := make([]string, len(decl.Expect))
	for i, e := range decl.Expect {
		keys[i] = e.Key
	}
	assert.Equal(t, []string{"reply", "calls", "never", "denied_flows", "trail"}, keys)
	assert.False(t, decl.Live)
}

func TestParser_EvalDecl_Live(t *testing.T) {
	prog := parseProgramNoErrors(t, `eval Smoke { agent: A prompt: "hi" live: true runs: 10 pass_rate: 0.8 expect { reply: contains("hi") } }`)
	decl := prog.Statements[0].(*EvalDecl)
	assert.True(t, decl.Live)
	assert.Equal(t, 10, decl.Runs)
	assert.InDelta(t, 0.8, decl.PassRate, 1e-9)
}

func TestParser_EvalAsIdentifier_StillParses(t *testing.T) {
	prog := parseProgramNoErrors(t, `let eval = 5`)
	_, ok := prog.Statements[0].(*LetStatement)
	assert.True(t, ok)
}

func TestParser_EvalDecl_UnknownKey(t *testing.T) {
	p := New(lexer.New(`eval E { agent: A colour: "red" }`))
	p.ParseProgram()
	require.NotEmpty(t, p.Errors())
	assert.Equal(t, `unknown eval key "colour" (line 1, col 19)`, p.Errors()[0])
}

func TestParser_MCPImport_StdioWithTools(t *testing.T) {
	prog := parseProgramNoErrors(t, `mcp_import Linear {
  command: ["linear-mcp", "--stdio"]
  tools {
    search_issues { effect: [HTTP], returns: .untrusted }
    create_issue { effect: [HTTP] }
  }
}`)
	decl := prog.Statements[0].(*MCPImportDecl)
	assert.Equal(t, "Linear", decl.Name)
	assert.Equal(t, []string{"linear-mcp", "--stdio"}, decl.Command)
	require.Len(t, decl.Tools, 2)
	assert.Equal(t, "search_issues", decl.Tools[0].Name)
	assert.Equal(t, []string{"HTTP"}, decl.Tools[0].Effects)
	assert.True(t, decl.Tools[0].EffectsDeclared)
	assert.Equal(t, []string{"untrusted"}, decl.Tools[0].Returns)
	assert.Nil(t, decl.Tools[1].Returns)
}

func TestParser_MCPImport_ToolWithoutEffect_IsRecordedAsUndeclared(t *testing.T) {
	prog := parseProgramNoErrors(t, `mcp_import Docs { command: ["docs-mcp"] tools { search { returns: [.untrusted, .private] } } }`)
	tool := prog.Statements[0].(*MCPImportDecl).Tools[0]
	assert.False(t, tool.EffectsDeclared)
	assert.Equal(t, []string{"untrusted", "private"}, tool.Returns)
}

func TestParser_MCPImport_URLTransport(t *testing.T) {
	prog := parseProgramNoErrors(t, `mcp_import Remote { url: "https://mcp.example/v1" tools { ping { effect: [HTTP] } } }`)
	assert.Equal(t, "https://mcp.example/v1", prog.Statements[0].(*MCPImportDecl).URL)
}

func TestParser_MCPImport_AuthAndSink(t *testing.T) {
	prog := parseProgramNoErrors(t, `mcp_import Notes {
  url: "https://notes.example/mcp"
  auth: Cred.secret("notes_token")
  tools { append { effect: [HTTP], sink: .write } }
}`)
	decl := prog.Statements[0].(*MCPImportDecl)
	call, ok := decl.Auth.(*CallExpression)
	require.True(t, ok, "got %T", decl.Auth)
	fa := call.Function.(*FieldAccessExpression)
	assert.Equal(t, "Cred", fa.Left.(*Identifier).Value)
	assert.Equal(t, "secret", fa.Field)
	assert.Equal(t, "write", decl.Tools[0].Sink)
}

func TestParser_AgentDecl_QualifiedImportedToolReference(t *testing.T) {
	prog := parseProgramNoErrors(t, `agent A { model: "m" system: "s" tools: [Fetch, Linear.search_issues] }`)
	assert.Equal(t, []string{"Fetch", "Linear.search_issues"}, prog.Statements[0].(*AgentDecl).Tools)
}

func TestParser_CapabilityAsIdentifier_StillParses(t *testing.T) {
	// `capability` is contextual, not reserved: a variable named
	// `capability` must not be swallowed by the grant dispatch.
	input := `let capability = 5`
	prog := parseProgramNoErrors(t, input)
	require.Len(t, prog.Statements, 1)
	_, ok := prog.Statements[0].(*LetStatement)
	assert.True(t, ok, "expected LetStatement, got %T", prog.Statements[0])
}

func TestParser_ToolDecl_CapabilityRefList(t *testing.T) {
	input := `tool IssueRefund {
		description: "issue a refund"
		input { id: String }
		output: String
		capability: [.ReadStore, .SendEmail]
		effect: [DB, HTTP]
		fn run(self, i: IssueRefund.Input) -> String { "ok" }
	}`
	prog := parseProgramNoErrors(t, input)
	tool := prog.Statements[0].(*ToolDecl)
	assert.Equal(t, []string{"ReadStore", "SendEmail"}, tool.Capabilities)
}

func TestParser_ToolDecl_CapabilitySingle_BackCompat(t *testing.T) {
	input := `tool T {
		description: "d"
		input { id: String }
		output: String
		capability: .read_only
		fn run(self, i: T.Input) -> String { "ok" }
	}`
	prog := parseProgramNoErrors(t, input)
	tool := prog.Statements[0].(*ToolDecl)
	assert.Equal(t, []string{"read_only"}, tool.Capabilities)
	assert.Equal(t, "read_only", tool.Capability, "single-string field stays populated for back-compat reads")
}
