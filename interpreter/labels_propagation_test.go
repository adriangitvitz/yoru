package interpreter

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func untrustedStr(s string) Value { return withLabels(&StringVal{V: s}, LabelUntrusted) }
func privateStr(s string) Value   { return withLabels(&StringVal{V: s}, LabelPrivate) }

func evalWithBindings(t *testing.T, src string, bindings map[string]Value) Value {
	t.Helper()
	interp := NewInterpreter()
	for k, v := range bindings {
		interp.Env().Set(k, v)
	}
	res, err := interp.EvalSourceRaw(src)
	require.NoError(t, err)
	return res.LastValue
}

func TestLabels_Infix_KeepsUnionOfOperandLabels(t *testing.T) {
	b := map[string]Value{
		"u": untrustedStr("a"),
		"p": privateStr("b"),
		"n": withLabels(&IntVal{V: 2}, LabelUntrusted),
		"f": withLabels(&FloatVal{V: 1.5}, LabelPrivate),
		"k": withLabels(&BoolVal{V: true}, LabelUntrusted),
		"y": withLabels(&BytesVal{V: []byte{1}}, LabelUntrusted),
	}
	cases := map[string]Label{
		`"x" + u`:      LabelUntrusted,
		`u + p`:        LabelUntrusted | LabelPrivate,
		`n + 1`:        LabelUntrusted,
		`n * n`:        LabelUntrusted,
		`f + 1.0`:      LabelPrivate,
		`u == "a"`:     LabelUntrusted,
		`n < 3`:        LabelUntrusted,
		`k && true`:    LabelUntrusted,
		`true && k`:    LabelUntrusted,
		`false || k`:   LabelUntrusted,
		`y + y`:        LabelUntrusted,
		`!k`:           LabelUntrusted,
		`-n`:           LabelUntrusted,
		`u[0]`:         LabelUntrusted,
		`y[0]`:         LabelUntrusted,
		`"abc"[n - 2]`: LabelUntrusted,
	}
	for src, want := range cases {
		got := evalWithBindings(t, src, b)
		assert.Equal(t, want, labelsOf(got), "%s → %s", src, got.Inspect())
	}
}

func TestLabels_Infix_UnlabelledOperandsStayUnlabelled(t *testing.T) {
	got := evalWithBindings(t, `"a" + "b"`, nil)
	assert.Equal(t, Label(0), labelsOf(got))
}

func TestLabels_CompoundAssign_KeepsLabels(t *testing.T) {
	b := map[string]Value{"u": untrustedStr("x"), "n": withLabels(&IntVal{V: 1}, LabelPrivate)}

	s := evalWithBindings(t, "mut s = \"a\"\ns += u\ns", b)
	assert.Equal(t, LabelUntrusted, labelsOf(s))

	i := evalWithBindings(t, "mut i = 10\ni -= n\ni", b)
	assert.Equal(t, LabelPrivate, labelsOf(i))
}

func TestLabels_Builtins_ResultKeepsArgumentLabels(t *testing.T) {
	b := map[string]Value{"u": untrustedStr("Hello, World")}
	for _, src := range []string{
		`uppercase(u)`,
		`len(u)`,
		`join([u], ",")`,
		`split(u, ",")`,
		`trim(u)`,
		`to_string(u)`,
		`replace(u, "H", "J")`,
	} {
		got := evalWithBindings(t, src, b)
		assert.Equal(t, LabelUntrusted, labelsOf(got), "%s → %s", src, got.Inspect())
	}
}

func TestLabels_Builtins_ResultIsDeepLabelled(t *testing.T) {
	got := evalWithBindings(t, `split(u, ",")[1]`, map[string]Value{"u": untrustedStr("a,b")})
	assert.Equal(t, LabelUntrusted, labelsOf(got), "an element extracted from a builtin result must keep the label")
}

var labelConformanceSkip = map[string]bool{
	"print": true, "println": true, "assert": true, "args": true, "env": true,
	"define_tool": true, "set_approval_handler": true, "supervise_agents": true,
	"with_capability": true, "agent_circuit_reset": true, "mcp_notify": true,
}

func TestLabels_EveryRegisteredBuiltin_PreservesArgumentLabels(t *testing.T) {
	interp := NewInterpreter()
	interp.registerBuiltins()
	var names []string
	for name, v := range interp.Env().store {
		if _, ok := v.(*BuiltinVal); ok && !labelConformanceSkip[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	require.NotEmpty(t, names)

	shapes := []string{"%s(u)", "%s(u, u)", "%s(u, 1)", "%s(u, \",\")", "%s([u])", "%s([u], \",\")", "%s(n)", "%s(n, n)", "%s(n, 2)"}
	bindings := map[string]Value{"u": untrustedStr("a,b"), "n": withLabels(&IntVal{V: 3}, LabelUntrusted)}

	exercised := 0
	for _, name := range names {
		for _, shape := range shapes {
			src := fmt.Sprintf(shape, name)
			got, ok := tryEval(src, bindings)
			if !ok {
				continue
			}
			if _, data := got.(interface{ Labels() Label }); !data {
				continue
			}
			if ev, isEnum := got.(*EnumVal); isEnum && ev.TypeName == "Result" && ev.Variant == "Err" {
				continue
			}
			exercised++
			assert.NotZero(t, labelsOf(got)&LabelUntrusted, "%s → %s lost the untrusted label", src, got.Inspect())
		}
	}
	assert.Greater(t, exercised, 20, "the conformance sweep must actually exercise builtins")
}

func tryEval(src string, bindings map[string]Value) (v Value, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
		}
	}()
	interp := NewInterpreter()
	for k, b := range bindings {
		interp.Env().Set(k, b)
	}
	res, err := interp.EvalSourceRaw(src)
	if err != nil || res == nil || res.LastValue == nil {
		return nil, false
	}
	return res.LastValue, true
}

func TestLabels_MovingValues_PreservesLabels(t *testing.T) {
	b := map[string]Value{"u": untrustedStr("x")}
	cases := []string{
		"let a = u\na",
		"fn id(x: String) -> String { x }\nid(u)",
		"let f = fn(x: String) -> String { x }\nf(u)",
		"let c = fn() -> String { u }\nc()",
		"[\"clean\", u][1]",
		"let xs = [u]\nmut out = \"\"\nfor x in xs { out = x }\nout",
		"match u { s => s }",
	}
	for _, src := range cases {
		got := evalWithBindings(t, src, b)
		assert.Equal(t, LabelUntrusted, labelsOf(got), "%q → %s", src, got.Inspect())
	}
}

func TestLabels_ActorMessage_PreservesLabels(t *testing.T) {
	got := evalWithBindings(t, `
actor Echo {
  receive Say(s: String) -> String { s }
}
let e = spawn Echo()
e.ask(Say(s: u))
`, map[string]Value{"u": untrustedStr("x")})
	ev, ok := got.(*EnumVal)
	require.True(t, ok, "got %T", got)
	assert.Equal(t, LabelUntrusted, labelsOf(ev.Fields["value"]))
}
