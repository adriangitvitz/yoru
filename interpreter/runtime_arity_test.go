package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const twoFn = "fn two(a: Int, b: Int) -> Int { a + b }\n"

func TestInterp_Call_TooFewArguments_Panics(t *testing.T) {
	evalPanicExactly(t, twoFn+`two(1)`, "runtime error: function 'two' expects 2 arguments, got 1")
}

func TestInterp_Call_TooManyArguments_Panics(t *testing.T) {
	evalPanicExactly(t, twoFn+`two(1, 2, 3)`, "runtime error: function 'two' expects 2 arguments, got 3")
}

func TestInterp_Call_SingleParam_UsesSingularWording(t *testing.T) {
	evalPanicExactly(t, "fn one(a: Int) -> Int { a }\none()", "runtime error: function 'one' expects 1 argument, got 0")
}

func TestInterp_Call_WithDefaults_ReportsRange(t *testing.T) {
	src := "fn page(n: Int, size: Int = 10) -> Int { n * size }\n"
	evalPanicExactly(t, src+`page()`, "runtime error: function 'page' expects 1 to 2 arguments, got 0")
	evalPanicExactly(t, src+`page(1, 2, 3)`, "runtime error: function 'page' expects 1 to 2 arguments, got 3")
}

func TestInterp_Call_DefaultFillsMissingTrailingArgument(t *testing.T) {
	v, err := NewInterpreter().EvalSourceRaw("fn page(n: Int, size: Int = 10) -> Int { n * size }\npage(3)")
	assert.NoError(t, err)
	assert.Equal(t, &IntVal{V: 30}, v.LastValue)
}

func TestInterp_Call_UnknownNamedArgument_Panics(t *testing.T) {
	evalPanicExactly(t, twoFn+`two(a: 1, c: 2)`, "runtime error: function 'two' has no parameter 'c'")
}

func TestInterp_Call_NamedArgumentsMissingRequired_Panics(t *testing.T) {
	evalPanicExactly(t, twoFn+`two(b: 2)`, "runtime error: function 'two' is missing argument 'a'")
}

func TestInterp_Call_NamedArgumentsAnyOrder_Bind(t *testing.T) {
	v, err := NewInterpreter().EvalSourceRaw("fn sub(a: Int, b: Int) -> Int { a - b }\nsub(b: 1, a: 10)")
	assert.NoError(t, err)
	assert.Equal(t, &IntVal{V: 9}, v.LastValue)
}

func TestInterp_Call_PositionalThenNamed_Bind(t *testing.T) {
	v, err := NewInterpreter().EvalSourceRaw("fn sub(a: Int, b: Int) -> Int { a - b }\nsub(10, b: 4)")
	assert.NoError(t, err)
	assert.Equal(t, &IntVal{V: 6}, v.LastValue)
}

func TestInterp_Call_ExplicitNilIsNotReplacedByDefault(t *testing.T) {
	v, err := NewInterpreter().EvalSourceRaw("fn f(x: Option[Int] = 5) { x }\nf(nil)")
	assert.NoError(t, err)
	assert.Equal(t, &NilVal{}, v.LastValue)
}

func TestInterp_Call_LambdaThroughBinding_TooManyArguments_Panics(t *testing.T) {
	evalPanicExactly(t, "let inc = fn(x: Int) => x + 1\ninc(1, 2)", "runtime error: function '<lambda>' expects 1 argument, got 2")
}

func TestInterp_Call_MethodSelfIsNotCounted(t *testing.T) {
	src := `
object P { x: Int }
protocol Shows { fn show(self) -> String }
impl Shows for P { fn show(self) -> String { to_string(self.x) } }
let p = P { x: 4 }
p.show(1)
`
	evalPanicExactly(t, src, "runtime error: function 'show' expects 0 arguments, got 1")
}

func TestInterp_Callback_TooFewArgumentsForLambda_Panics(t *testing.T) {
	evalPanicExactly(t, "map([1, 2], fn(a: Int, b: Int) => a + b)", "runtime error: function '<lambda>' expects 2 arguments, got 1")
}

func TestInterp_Call_DefaultMayReferToEarlierParameter(t *testing.T) {
	v, err := NewInterpreter().EvalSourceRaw("fn span(a: Int, b: Int = a) -> Int { a + b }\nspan(4)")
	assert.NoError(t, err)
	assert.Equal(t, &IntVal{V: 8}, v.LastValue)
}
