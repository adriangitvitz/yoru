# Bindings and functions

## `let` and `mut`

Yoru has two binding forms.

```yoru
let x = 10            // immutable
let name = "ada"

mut counter = 0       // mutable
counter = counter + 1
counter += 5          // shorthand
```

`let` is the default; reach for `mut` only when you genuinely need to
reassign. Assigning to a `let` binding, a function or lambda parameter, a
destructured name or a `match` arm binding is a compile error:

```text
type error: cannot assign to immutable binding 'x'
```

`for` loop variables are mutable inside the body. Pattern matching, `for ... in`, and `match` are the idiomatic
ways to thread state through a program without `mut`.

## Functions

```yoru
fn add(a: Int, b: Int) -> Int {
  a + b
}
```

- Parameters require an explicit type.
- The return type goes after `->`.
- The **last expression** of a block is its value. No `return` needed for
  the simple case.

`return` exists for early exit:

```yoru
fn first_positive(xs: [Int]) -> Int {
  for x in xs {
    if x > 0 { return x }
  }
  return 0
}
```

## Calling a function

Arguments bind by position, by name, or both (positional first). A
parameter with a default may be left out; the default is evaluated in the
function's own scope, so it may refer to an earlier parameter.

```yoru
fn page(n: Int, size: Int = 10) -> Int {
  n * size
}

fn main() {
  println(page(3))              // 30
  println(page(3, 5))           // 15
  println(page(size: 2, n: 4))  // 8
}
```

A call with too few or too many arguments, an unknown argument name, or
a missing required argument is rejected by `yoru check`:

```text
type error: function 'page' expects 1 to 2 arguments, got 3
```

Calls the checker cannot see through (a lambda stored in a binding, a
callback passed to `map`, a handler an effect provider calls) are checked
when they run and stop the program with the same text prefixed by
`runtime error:`. That covers the argument count and, for parameters
declared `Int`, `Float`, `String` or `Bool`, the type of each value:
`runtime error: argument 's' of '<lambda>': expected String, got Int`.
Leave a parameter untyped (`fn report(label: String, r)`) when it really
takes any value, such as a tool result that may be `Result.Err`. The runtime also refuses
to reassign a `let`, read an undefined name, or apply an operator to
operands of different types, so a mistake never turns into a silent
`nil`.

## Numbers: the edge cases

There is no implicit conversion between `Int` and `Float`: `1 + 2.5` is a
type error. Convert explicitly with `float(n)`, `int(x)` or `round(x)`.

| Expression | Result | Why |
|---|---|---|
| `int(2.7)`, `int(-2.7)` | `2`, `-2` | truncates toward zero |
| `round(2.5)`, `round(-2.5)` | `3`, `-3` | half away from zero; already an `Int` |
| `-7 / 2`, `-7 % 2` | `-3`, `-1` | integer division truncates toward zero |
| `7.5 % 2.0` | `1.5` | floating-point remainder |
| `to_string(5.0)` | `5.0` | a whole `Float` keeps its `.0` |
| `int("12abc")` | runtime error | the whole string must be a number |
| `9223372036854775807 + 1` | runtime error | `integer overflow in '+'` |
| `n / 0`, `n % 0` | rejected by `yoru check` | `division by zero` / `modulo by zero` when the divisor is a literal zero |
| `n / d` with `d == 0` | runtime error | `integer division by zero` (`float division by zero` for Floats); check `d` first |

## Effects in the signature

Any function that performs I/O, talks to a database, calls an LLM, etc.,
declares the effect:

```yoru
fn fetch_user(id: String) -> String effect [HTTP] {
  let r = HTTP.get("/users/" + id)
  match r {
    Err(e) => "error: " + to_string(e)
    resp => resp.body
  }
}
```

The compiler infers and checks effects through every call site. If
`fetch_user` calls a function that also uses `[DB]`, the type checker
will require you to either declare `[HTTP, DB]` or handle the `DB` effect
somewhere along the chain. See [Why effects?](../effects/why-effects.md).

## `fn main`

If your file declares `fn main()`, `yoru run` will call it after evaluating
all top-level statements. You can put helpers, type declarations, and
constants at the top level, and use `main` for the entry point logic.

```yoru
let GREETING = "hello"

fn shout(s: String) -> String {
  uppercase(s) + "!"
}

fn main() {
  println(shout(GREETING))
}
```
