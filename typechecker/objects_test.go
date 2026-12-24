package typechecker

import "testing"

const userDecl = "object User {\n  id: String,\n  email: String,\n  active: Bool,\n}\n"
const mkUser = "  let u = User { id: \"u\", email: \"e\", active: true }\n"

func TestChecker_ObjectLiteral_MissingField(t *testing.T) {
	checkErrorsExactly(t, userDecl+"fn main() {\n  let u = User { id: \"u\", email: \"e\" }\n}",
		"object 'User' is missing field 'active'")
}

func TestChecker_ObjectLiteral_ExtraField(t *testing.T) {
	checkErrorsExactly(t, userDecl+"fn main() {\n  let u = User { id: \"u\", email: \"e\", active: true, extra: 1 }\n}",
		"object 'User' has no field 'extra'")
}

func TestChecker_ObjectLiteral_WrongFieldType(t *testing.T) {
	checkErrorsExactly(t, userDecl+"fn main() {\n  let u = User { id: 1, email: \"e\", active: true }\n}",
		"field 'id' of 'User': expected String, got Int")
}

func TestChecker_ObjectLiteral_DefaultMayBeOmitted(t *testing.T) {
	checkOK(t, "object Page {\n  n: Int,\n  size: Int = 10,\n}\nfn main() {\n  let p = Page { n: 1 }\n}")
}

func TestChecker_UnknownField_OnDeclaredObject(t *testing.T) {
	checkErrorsExactly(t, userDecl+"fn main() {\n"+mkUser+"  println(u.nope)\n}",
		"User has no field 'nope'")
}

func TestChecker_FieldThroughDelegate_IsKnown(t *testing.T) {
	checkOK(t, userDecl+"object Admin {\n  delegate base: User,\n  perms: [String],\n}\nfn main() {\n  let a = Admin { base: User { id: \"u\", email: \"e\", active: true }, perms: [] }\n  let s: String = a.email\n}")
}

func TestChecker_FieldAssign_OnLetObject(t *testing.T) {
	checkErrorsExactly(t, userDecl+"fn main() {\n"+mkUser+"  u.email = \"x\"\n}",
		"cannot assign to immutable binding 'u'")
}

func TestChecker_FieldAssign_WrongType(t *testing.T) {
	checkErrorsExactly(t, userDecl+"fn main() {\n  mut u = User { id: \"u\", email: \"e\", active: true }\n  u.active = \"yes\"\n}",
		"type mismatch: expected Bool, got String")
}

func TestChecker_ImplBody_IsChecked(t *testing.T) {
	checkErrorsExactly(t, userDecl+"impl User {\n  fn show(self) -> String { u.email }\n}",
		"undefined variable 'u'")
}

func TestChecker_ImplBody_SelfHasTargetType(t *testing.T) {
	checkErrorsExactly(t, userDecl+"impl User {\n  fn bad(self) -> String { self.email + 1 }\n}",
		"operator '+' cannot be applied to String and Int")
}

func TestChecker_ImplBody_SelfFieldAssign_IsError(t *testing.T) {
	checkErrorsExactly(t, userDecl+"impl User {\n  fn off(self) { self.active = false }\n}",
		"cannot assign to immutable binding 'self'")
}

func TestChecker_ProtocolImpl_MissingMethod(t *testing.T) {
	checkErrorsExactly(t, userDecl+"protocol Display {\n  fn show(self) -> String\n  fn tag(self) -> String\n}\nimpl Display for User {\n  fn show(self) -> String { self.email }\n}",
		"impl Display for User is missing method 'tag'")
}

func TestChecker_ProtocolImpl_UndefinedProtocol(t *testing.T) {
	checkErrorsExactly(t, userDecl+"impl Nope for User {\n  fn show(self) -> String { self.email }\n}",
		"undefined protocol 'Nope'")
}

func TestChecker_Impl_UndefinedTarget(t *testing.T) {
	checkErrorsExactly(t, "impl Ghost {\n  fn show(self) -> String { \"x\" }\n}",
		"undefined type 'Ghost'")
}

func TestChecker_MethodCall_UnknownMethod(t *testing.T) {
	checkErrorsExactly(t, userDecl+"fn main() {\n"+mkUser+"  println(u.missing())\n}",
		"User has no method 'missing'")
}

func TestChecker_MethodCall_ReturnTypeAndArity(t *testing.T) {
	src := userDecl + "impl User {\n  fn label(self, prefix: String) -> String { prefix + self.email }\n}\n"
	checkErrorsExactly(t, src+"fn main() {\n"+mkUser+"  let n: Int = u.label(\"> \")\n}",
		"type mismatch: expected Int, got String")
	checkErrorsExactly(t, src+"fn main() {\n"+mkUser+"  let s = u.label()\n}",
		"function 'label' expects 1 argument, got 0")
}

func TestChecker_MethodCall_ViaDelegate(t *testing.T) {
	checkOK(t, userDecl+"protocol Display { fn show(self) -> String }\nimpl Display for User {\n  fn show(self) -> String { self.email }\n}\nobject Admin {\n  delegate base: User,\n}\nfn main() {\n  let a = Admin { base: User { id: \"u\", email: \"e\", active: true } }\n  let s: String = a.show()\n}")
}

func TestChecker_FieldHoldingFunction_IsCallable(t *testing.T) {
	checkOK(t, "fn main() {\n  let h = { run: fn() => 1 }\n  h.run()\n}")
}

func TestChecker_ObjectLiteral_OptionFieldAcceptsNil_ListFieldAcceptsEmpty(t *testing.T) {
	checkOK(t, "object P {\n  nick: Option[String],\n  tags: [String],\n}\nfn main() {\n  let p = P { nick: nil, tags: [] }\n}")
}
