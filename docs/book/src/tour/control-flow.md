# Control flow

## `if` / `else`

`if` is an expression. The condition must be a `Bool`: there is no
truthiness, so `if 1 { ... }`, `if "" { ... }` and `if nil { ... }` are
rejected by `yoru check` (`condition of 'if' must be Bool, got Int`) and
fail with the same message at run time. The same rule holds for `while`
conditions and for the operands of `&&`, `||` and `!`.

```yoru
fn grade(score: Int) -> String {
  let label = if score >= 70 { "pass" } else { "fail" }
  label
}
```

When an `if` produces a value, both branches must produce the same type
(`if branches have different types: String and Int`). A branch that ends
in `return`, `break` or `continue` produces no value and is left out of
that comparison. An `if` without `else` has no value on the false path,
so it can only be used as a statement: `let x: Int = if c { 1 }` is a
type error.

### `else if` chains

```yoru,ignore
if x < 0 {
  println("negative")
} else if x == 0 {
  println("zero")
} else {
  println("positive")
}
```

For multi-way decisions over one value, [`match`](./enums-and-matching.md)
with guards is often clearer — it is exhaustive and the indentation stays
flat.

## `for`

`for x in iterable` walks a list and binds each element to `x`, typed as
the list's element type. Anything else is rejected
(`for-in requires a list, got Int`); for a `Map`, iterate `m.keys()` or
`m.entries()`. `range(a, b)` with `a >= b` is empty.

```yoru
for n in [1, 2, 3] {
  println(to_string(n))
}

for i in range(5)    { println(to_string(i)) }   // 0..4
for i in range(2, 6) { println(to_string(i)) }   // 2..5
```

`continue` skips to the next iteration. `break` exits the innermost
loop. Both may be used as a `match` arm body inside a loop, and so may
`return`. Outside any loop — including inside a lambda written in a loop
body — they are rejected (`'break' outside loop`).

```yoru
for n in range(10) {
  if n == 3 { continue }
  if n == 7 { break }
  println(to_string(n))
}
```

## `while`

```yoru
mut i = 0
while i < 5 {
  println(to_string(i))
  i += 1
}
```

Same `break` and `continue` semantics as `for`.

## `match`

See [Enums and pattern matching](./enums-and-matching.md). `match` is the
exhaustive, type-checked structural form. Prefer it over `if`/`else`
chains whenever you are switching on a tagged value.

```yoru
fn digits(limit: Int) -> String {
  mut out = ""
  for n in range(10) {
    match n {
      3 => continue
      x if x >= limit => break
      _ => out = out + to_string(n)
    }
  }
  out
}
```

## Early `return`

`return` exits the enclosing `fn`; inside a lambda it exits the lambda.
There is no labelled break.

```yoru
fn first_negative(xs: [Int]) -> Int {
  for x in xs {
    if x < 0 { return x }
  }
  return 0
}
```
