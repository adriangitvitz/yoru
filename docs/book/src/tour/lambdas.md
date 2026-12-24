# Lambdas and closures

Lambdas are anonymous functions. They close over variables from their
enclosing scope.

## Full form

```yoru
let add = fn(a: Int, b: Int) -> Int { a + b }
println(add(2, 3))      // 5
```

## Shorthand

When the body is a single expression, use `=>`:

```yoru
let inc = fn(x: Int) => x + 1
let double = fn(x: Int) => x * 2
```

The two forms are equivalent. Use the shorthand for one-liners passed
inline to a higher-order function.

A lambda is checked like a named function: a declared return type must
match the body (`return type mismatch: expected String, got Int`), and
a call through a `let`-bound lambda is checked for arity and argument
types (`function 'add' expects 2 arguments, got 1`,
`argument 1 of 'inc': expected Int, got String`). Without a declared
return type, the lambda's result type is its body's type.

## Higher-order usage

```yoru
let nums = [1, 2, 3, 4, 5]

let squares = map(nums, fn(x: Int) -> Int { x * x })
let evens   = filter(nums, fn(x: Int) => x % 2 == 0)
let total   = reduce(nums, 0, fn(acc: Int, x: Int) => acc + x)
```

`map`, `filter` and `find` call their callback with one argument and
`reduce` with two; a lambda of another arity is rejected
(`callback of 'map' takes 1 argument, got a function of 2`).

## Functions as values

Named functions and lambdas are both values of type `Function`. Use
`Function` to type a parameter, a return value or an object field that
holds one:

```yoru
fn double(x: Int) -> Int { x * 2 }
fn apply(f: Function, x: Int) -> Int { f(x) }

fn make_adder(k: Int) -> Function {
  fn(x: Int) => x + k
}

println(apply(double, 4))              // 8
println(apply(fn(x: Int) => x + 1, 4)) // 5
println(make_adder(10)(5))             // 15
println(map([1, 2, 3], double))        // [2, 4, 6]
```

`Function` does not record parameter or return types, so a call through
a `Function`-typed parameter is checked only at run time.

A `let`-bound lambda may call itself by name:

```yoru
let fib = fn(n: Int) -> Int { if n < 2 { n } else { fib(n - 1) + fib(n - 2) } }
println(fib(10))                       // 55
```

## Capturing the environment

Lambdas capture surrounding bindings by reference: a closure that reads
a `mut` binding sees its current value, including reassignments made
after the closure was created. This is how the
`with_capability` builtin works (the `db_read` grant is declared elsewhere in
the program with `capability db_read { effect: [DB] }`):

```yoru,ignore
let id = "r-1"
let read = fn() => ReadRecord.run(id: id)
let record = with_capability("db_read", read)
```

`id` is in scope inside the lambda even after `with_capability` invokes
it from a different stack frame.

## Closures and mutation

A closure can read mutable bindings from its parent scope, but it cannot
reassign them: `let bump = fn() => { n = n + 1 }` is rejected with
`cannot assign to captured binding 'n' inside a closure`, by
`yoru check` and at run time. A closure may declare and reassign its own
`mut` locals. Named functions are not closures in this sense: a top-level
`fn` may update a top-level `mut` binding. If you need shared mutable
state across closures, use an actor (see
[Actors](../concurrency/actors.md)). The actor model is Yoru's official
answer to "what about `let mut counter`?"
