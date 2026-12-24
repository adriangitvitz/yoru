package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const userDecl = "object User {\n  id: String,\n  email: String,\n  active: Bool,\n}\n"

func TestObject_UnknownField_Panics(t *testing.T) {
	evalPanicExactly(t, userDecl+`let u = User { id: "u", email: "e", active: true }
u.nope`, "runtime error: User has no field 'nope'")
}

func TestObject_UndeclaredShapeUnknownField_ReadsNilLikeMap(t *testing.T) {
	assert.Equal(t, &NilVal{}, evalRawLast(t, "let cfg = { host: \"h\" }\ncfg.port"))
}

func TestObject_NamespaceUnknownExport_Panics(t *testing.T) {
	obj := &ObjectVal{TypeName: "__namespace__", Fields: map[string]Value{}}
	interp := NewInterpreter()
	interp.Env().Set("Math", obj)
	assert.PanicsWithValue(t, "runtime error: imported module has no export 'helper'", func() {
		_, _ = interp.EvalSourceRaw("Math.helper")
	})
}

func TestObject_FieldOnNonObject_Panics(t *testing.T) {
	evalPanicExactly(t, "let n = 3\nn.size", "runtime error: Int has no field 'size'")
}

func TestObject_UndefinedMethod_Panics(t *testing.T) {
	evalPanicExactly(t, userDecl+`let u = User { id: "u", email: "e", active: true }
u.missing()`, "runtime error: User has no field 'missing'")
}

func TestObject_Literal_MissingField_Panics(t *testing.T) {
	evalPanicExactly(t, userDecl+`User { id: "u", email: "e" }`, "runtime error: object 'User' is missing field 'active'")
}

func TestObject_Literal_ExtraField_Panics(t *testing.T) {
	evalPanicExactly(t, userDecl+`User { id: "u", email: "e", active: true, extra: 1 }`, "runtime error: object 'User' has no field 'extra'")
}

func TestObject_Literal_WrongPrimitiveType_Panics(t *testing.T) {
	evalPanicExactly(t, userDecl+`User { id: 1, email: "e", active: true }`, "runtime error: field 'id' of 'User': expected String, got Int")
}

func TestObject_Literal_DefaultFillsOmittedField(t *testing.T) {
	src := "object Page {\n  size: Int = 10,\n  n: Int,\n}\nPage { n: 2 }.size"
	assert.Equal(t, &IntVal{V: 10}, evalRawLast(t, src))
}

func TestObject_FieldAssign_OnLet_Panics(t *testing.T) {
	evalPanicExactly(t, userDecl+`let u = User { id: "u", email: "e", active: true }
u.email = "x"`, "runtime error: cannot assign to immutable binding 'u'")
}

func TestObject_FieldAssign_OnMut_DoesNotAffectAlias(t *testing.T) {
	src := userDecl + `mut u = User { id: "u", email: "e", active: true }
let alias = u
u.email = "x"
alias.email + "/" + u.email`
	assert.Equal(t, &StringVal{V: "e/x"}, evalRawLast(t, src))
}

func TestObject_FieldCompoundAssign_OnMut(t *testing.T) {
	src := "object C {\n  n: Int,\n}\nmut c = C { n: 1 }\nc.n += 4\nc.n"
	assert.Equal(t, &IntVal{V: 5}, evalRawLast(t, src))
}

func TestObject_NestedFieldAndIndexAssign(t *testing.T) {
	src := "object Box {\n  items: [Int],\n}\nmut b = Box { items: [1, 2] }\nb.items[1] = 9\nb.items"
	assert.Equal(t, "[1, 9]", evalRawLast(t, src).Inspect())
}

func TestObject_ImplMethod_DoesNotSeeCallerLocals(t *testing.T) {
	src := userDecl + `impl User {
  fn leak(self) -> String { secret }
}
fn caller() -> String {
  let secret = "caller-local"
  let u = User { id: "u", email: "e", active: true }
  u.leak()
}
caller()`
	evalPanicExactly(t, src, "runtime error: undefined variable 'secret'")
}

func TestActor_Crash_AskReportsReason(t *testing.T) {
	src := `actor Boom {
  receive Go -> Int { [1][5] + 1 }
}
let b = spawn Boom()
b.ask(Go)`
	assert.Equal(t,
		"Result.Err(error: Error { kind: actor_stopped, message: actor stopped before replying: runtime error: cannot apply '+' to Result and Int })",
		evalRawLast(t, src).Inspect())
}

func TestObject_ImplMethod_AssigningSelfField_Panics(t *testing.T) {
	src := "object C {\n  n: Int,\n}\nimpl C {\n  fn bump(self) { self.n = 2 }\n}\nC { n: 1 }.bump()"
	evalPanicExactly(t, src, "runtime error: cannot assign to immutable binding 'self'")
}
