package typechecker

import "testing"

func TestChecker_LocalLambdaCall_Arity(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let add = fn(a: Int, b: Int) -> Int { a + b }\n  println(add(1))\n}",
		"function 'add' expects 2 arguments, got 1")
}

func TestChecker_LocalLambdaCall_ArgType(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let inc = fn(x: Int) => x + 1\n  println(inc(\"x\"))\n}",
		"argument 1 of 'inc': expected Int, got String")
}

func TestChecker_LocalLambdaCall_ReturnType(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let inc = fn(x: Int) => x + 1\n  let s: String = inc(1)\n}",
		"type mismatch: expected String, got Int")
}

func TestChecker_Lambda_DeclaredReturnTypeChecked(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let f = fn(x: Int) -> String { x * 2 }\n}",
		"return type mismatch: expected String, got Int")
}

func TestChecker_Lambda_IsAFunctionValue(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  let f = fn(x: Int) => x + 1\n  let n: Int = f\n}",
		"type mismatch: expected Int, got Function")
}

func TestChecker_FunctionType_AcceptsLambdasAndNamedFns(t *testing.T) {
	checkOK(t, "fn double(x: Int) -> Int { x * 2 }\nfn apply(f: Function, x: Int) -> Int { f(x) }\nobject Hook { run: Function }\nfn main() {\n  println(apply(double, 4))\n  println(apply(fn(x: Int) => x + 1, 4))\n  let h = Hook { run: fn(x: Int) => x * 3 }\n  println(h.run(3))\n}")
}

func TestChecker_FunctionReturningLambda(t *testing.T) {
	checkOK(t, "fn make_adder(k: Int) -> Function {\n  fn(x: Int) => x + k\n}\nfn main() {\n  println(make_adder(10)(5))\n}")
}

func TestChecker_NamedFnAsValue_IsTyped(t *testing.T) {
	checkErrorsExactly(t, "fn two(a: Int, b: Int) -> Int { a + b }\nfn main() {\n  let f = two\n  f(1)\n}",
		"function 'f' expects 2 arguments, got 1")
}

func TestChecker_CallbackArity(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  println(map([1, 2], fn(a: Int, b: Int) => a + b))\n}",
		"callback of 'map' takes 1 argument, got a function of 2")
	checkErrorsExactly(t, "fn main() {\n  println(reduce([1], 0, fn(x: Int) => x))\n}",
		"callback of 'reduce' takes 2 arguments, got a function of 1")
}

func TestChecker_ClosureAssignsCapturedBinding(t *testing.T) {
	checkErrorsExactly(t, "fn main() {\n  mut n = 1\n  let bump = fn() => { n = n + 1 }\n  bump()\n}",
		"cannot assign to captured binding 'n' inside a closure")
}

func TestChecker_ClosureAssignsOwnLocal(t *testing.T) {
	checkOK(t, "fn main() {\n  let f = fn() => {\n    mut k = 1\n    k = k + 1\n    k\n  }\n  println(f())\n}")
}

func TestChecker_LetBoundLambdaRecursion(t *testing.T) {
	checkOK(t, "fn main() {\n  let fib = fn(n: Int) -> Int { if n < 2 { n } else { fib(n - 1) + fib(n - 2) } }\n  println(fib(10))\n}")
}
