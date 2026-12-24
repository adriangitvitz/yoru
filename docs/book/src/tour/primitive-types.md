# Primitive types

The Yoru primitives match what you'd expect from a typical statically
typed language.

| Type | Examples | Notes |
|------|----------|-------|
| `Int` | `0`, `42`, `-7`, `0xff` | 64-bit signed; overflow is a runtime error |
| `Float` | `3.14`, `-0.5`, `1.0e6`, `2.5E-3` | 64-bit IEEE-754 |
| `Bool` | `true`, `false` | |
| `String` | `"hello"`, `"line\nbreak"` | UTF-8; `+` concatenates; indexed by code point |
| `Bytes` | `Bytes.from("abc")`, `Bytes.from_hex("deadbeef")` | Raw byte buffer |
| `nil` | `nil` | The unit-style absence value |

## String escapes

`\n`, `\t`, `\r`, `\\`, `\"`, and `\0` are the recognised escapes.

```yoru
println("first\nsecond\ttabbed")
```

## Numeric conversion

```yoru
let n: Int = int("42")          // String -> Int (runtime error on bad input)
let f: Float = float("3.14")    // String -> Float
let s: String = to_string(123)  // any value -> String
```

`int` and `float` parse the whole string: `int("12abc")`, `int("1.9")`
and `int(" 7")` are runtime errors. For input you do not control, use
`parse_int` / `parse_float`, which return a `Result` instead of stopping
the program:

```yoru
fn port_from(raw: String) -> Int {
  match parse_int(raw) {
    Ok(n) => n
    Err(e) => {
      println("bad port " + raw + ": " + e.message)
      8080
    }
  }
}
```

The error's `kind` is `parse_failed`. `parse_int(raw) ?? 8080` is the
short form when the reason does not matter.

`to_string` works on every Yoru value, including objects, lists, and
`Result`. A whole-valued `Float` keeps its decimal point (`to_string(5.0)`
is `"5.0"`), so an `Int` and a `Float` never print the same.

## Strings are sequences of code points

`len`, `char_at`, `index_of` and `slice` count Unicode code points, not
bytes:

```yoru
let s = "ñandú"
println(len(s))            // 5
println(char_at(s, 0))     // ñ
println(index_of(s, "d"))  // 3
println(slice(s, 1, 3))    // an
```

`char_at` outside `0..len(s)-1` is a runtime error. `slice` clamps its
bounds to the string (or list), so `slice("abc", 0, 99)` is `"abc"` and a
start past the end gives `""`. For the byte length, convert:
`Bytes.from(s).len()`.

## Math builtins

| Function | Accepts | Returns |
|---|---|---|
| `abs(x)` | `Int` or `Float` | same type as `x` |
| `min(a, b)`, `max(a, b)` | two `Int`s or two `Float`s | same type |
| `pow(a, b)`, `sqrt(x)` | `Int` or `Float` | `Float` |
| `floor(x)`, `ceil(x)`, `round(x)` | `Int` or `Float` | `Int` |

```yoru
let h = sqrt(pow(3.0, 2.0) + pow(4.0, 2.0))
println(to_string(h))    // 5.0
```

`max(1, 2.5)` is an error: convert one side with `float(...)` or `int(...)`.

## Bytes

Bytes ops are **methods on the byte value**, not namespaced functions.

```yoru
let b = Bytes.from("hello")
println(to_string(b.len()))   // 5
println(b.to_hex())           // 68656c6c6f
println(b.to_string())        // hello
let chunk = b.slice(1, 4)     // Bytes (not String); use .to_string()
println(chunk.to_string())    // ell
```

`Bytes.from(s)`, `Bytes.from_hex(s)`, and `Bytes.new(n)` are the
**constructors** in the `Bytes` namespace. Everything else hangs off
the value: `b.len()`, `b.to_string()`, `b.to_hex()`, `b.slice(lo, hi)`.
