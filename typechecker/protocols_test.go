package typechecker

import "testing"

const protoUser = "object User {\n  id: String,\n}\nobject Product {\n  sku: String,\n}\nprotocol Display { fn show(self) -> String }\n"

func TestChecker_ProtocolImpl_ParamCountMismatch(t *testing.T) {
	checkErrorsExactly(t, protoUser+"impl Display for User {\n  fn show(self, prefix: String) -> String { prefix + self.id }\n}",
		"impl Display for User: method 'show' takes 1 parameter, the protocol declares 0")
}

func TestChecker_ProtocolImpl_ReturnTypeMismatch(t *testing.T) {
	checkErrorsExactly(t, protoUser+"impl Display for User {\n  fn show(self) -> Int { 1 }\n}",
		"impl Display for User: method 'show' returns Int, the protocol declares String")
}

func TestChecker_ProtocolImpl_SelfMeansTarget(t *testing.T) {
	checkOK(t, protoUser+"protocol Cloneable { fn clone_me(self) -> Self }\nimpl Cloneable for User {\n  fn clone_me(self) -> User { User { id: self.id } }\n}")
}

func TestChecker_ProtocolImpl_ExtraEffect(t *testing.T) {
	checkErrorsExactly(t, protoUser+"impl Display for User {\n  fn show(self) -> String effect [Log] {\n    Log.info(\"x\")\n    self.id\n  }\n}",
		"impl Display for User: method 'show' declares effect 'Log', which the protocol does not")
}

func TestChecker_ProtocolImpl_MethodNotInProtocol(t *testing.T) {
	checkErrorsExactly(t, protoUser+"impl Display for User {\n  fn show(self) -> String { self.id }\n  fn extra(self) -> String { \"x\" }\n}",
		"impl Display for User: method 'extra' is not part of protocol 'Display'")
}

func TestChecker_DuplicateImplMethod(t *testing.T) {
	checkErrorsExactly(t, protoUser+"impl User { fn show(self) -> String { \"a\" } }\nimpl User { fn show(self) -> String { \"b\" } }",
		"method 'show' is defined twice for User")
}

func TestChecker_ProtocolAsParameterType(t *testing.T) {
	checkOK(t, protoUser+"impl Display for User { fn show(self) -> String { self.id } }\nimpl Display for Product { fn show(self) -> String { self.sku } }\nfn render(d: Display) -> String { d.show() }\nfn main() {\n  println(render(User { id: \"u\" }))\n  println(render(Product { sku: \"p\" }))\n}")
}

func TestChecker_ProtocolArgument_TypeMustImplement(t *testing.T) {
	checkErrorsExactly(t, protoUser+"impl Display for User { fn show(self) -> String { self.id } }\nfn render(d: Display) -> String { d.show() }\nfn main() {\n  println(render(Product { sku: \"p\" }))\n}",
		"argument 1 of 'render': Product does not implement Display")
}

func TestChecker_ProtocolValue_UnknownMethod(t *testing.T) {
	checkErrorsExactly(t, protoUser+"fn render(d: Display) -> String { d.hide() }",
		"Display has no method 'hide'")
}

func TestChecker_ProtocolValue_MethodReturnType(t *testing.T) {
	checkErrorsExactly(t, protoUser+"fn render(d: Display) -> Int { d.show() }",
		"return type mismatch: expected Int, got String")
}

func TestChecker_MethodCall_PropagatesEffects(t *testing.T) {
	checkErrorsExactly(t, protoUser+"impl User {\n  fn log_me(self) -> String effect [Log] {\n    Log.info(self.id)\n    self.id\n  }\n}\nfn f(u: User) -> String effect [] {\n  u.log_me()\n}",
		"effect 'Log' used but not declared")
}

func TestChecker_StaticMethodCall(t *testing.T) {
	src := protoUser + "impl User {\n  fn make(id: String) -> User { User { id: id } }\n}\n"
	checkOK(t, src+"fn main() {\n  let u: User = User.make(\"u1\")\n}")
	checkErrorsExactly(t, src+"fn main() {\n  let u = User.make()\n}", "function 'make' expects 1 argument, got 0")
	checkErrorsExactly(t, src+"fn main() {\n  let u = User.nope()\n}", "User has no method 'nope'")
}

func TestChecker_UnknownParamAndReturnTypes(t *testing.T) {
	checkErrorsExactly(t, "fn f(x: Nope) -> Int { 1 }", "unknown type 'Nope'")
	checkErrorsExactly(t, "fn g() -> Nope2 { 1 }", "unknown type 'Nope2'")
}

func TestChecker_SelfOutsideImpl_IsUnknownType(t *testing.T) {
	checkErrorsExactly(t, "fn f() -> Self { 1 }", "unknown type 'Self'")
}
