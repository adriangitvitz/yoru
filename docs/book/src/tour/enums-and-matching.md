# Enums and pattern matching

Enums (also called sum types or tagged unions) describe a value that is
*one of* several named variants. They are how Yoru models choice.

## Declaring

```yoru
enum Status {
  Active(score: Int)
  Pending
  Inactive(reason: String)
}
```

Each variant may have zero or more named fields.

## Constructing

```yoru
enum Status {
  Active(score: Int)
  Pending
  Inactive(reason: String)
}

let s1 = Status.Active(score: 95)
let s2 = Status.Pending
let s3 = Status.Inactive(reason: "expired")
let s4 = Status.Active(80)      // positional: fields in declaration order
```

A construction must name a variant the enum declares and give every
field of that variant with its declared type. `yoru check` reports each
mistake, and the runtime refuses the same construction if the checker
was skipped:

| Construction | Error |
| --- | --- |
| `Status.Nope` | `enum 'Status' has no variant 'Nope'` |
| `Status.Active(points: 1)` | `variant 'Status.Active' has no field 'points'` |
| `Status.Active()` or bare `Status.Active` | `variant 'Status.Active' is missing field 'score'` |
| `Status.Active(score: "hi")` | `field 'score' of 'Status.Active': expected Int, got String` |
| `Status.Pending(1)` | `variant 'Status.Pending' expects 0 fields, got 1` |

## Pattern matching

`match` is exhaustive: when the subject is an enum, a `Result` or an
`Option`, the checker reports every variant no arm covers, for example
`non-exhaustive match on Status: missing Inactive`. A wildcard `_` or a
bare binding arm covers everything; an arm with a guard covers nothing,
because the guard may reject. A pattern naming a variant the enum does
not have is an error (`Status has no variant 'Activ'`), so a typo cannot
silently never match.

```yoru
enum Status {
  Active(score: Int)
  Pending
  Inactive(reason: String)
}

fn describe(s: Status) -> String {
  match s {
    Active(score)         => "active with " + to_string(score)
    Pending               => "pending"
    Inactive(reason)      => "inactive: " + reason
  }
}
```

Arms can have **guards**:

```yoru
fn label(n: Int) -> String {
  match n {
    x if x < 0   => "negative"
    0            => "zero"
    x if x < 10  => "small"
    _            => "large"
  }
}
```

`_` is the wildcard. A bare lowercase identifier binds the whole subject
to that name, which is what makes the `r => r.field` idiom work.

A guard must be a `Bool`: `x if x => ...` on an `Int` subject fails with
`match guard must be Bool, got Int`, both in `yoru check` and at run
time.

Bindings are typed. In `Active(score) => ...`, `score` has the field's
declared type (`Int`), in `Ok(v)` / `Err(e)` on a `Result[Int, String]`
`v` is `Int` and `e` is `String`, and a whole-subject binding has the
subject's type. A variant pattern may bind fewer fields than the variant
has, never more (`pattern 'Active' binds 2 fields but variant
'Status.Active' has 1`). Every arm must produce the same type, or the
checker reports `match arms have different types: String and Int`; an
arm that produces `nil` mixes with any other type.

## Matching values, not just enums

`match` works on any value:

```yoru,ignore
match HTTP.get(url) {
  Err(e) => println("network error: " + to_string(e))
  r      => println("status: " + to_string(r.status))
}
```

The pattern `r =>` binds the whole `Ok` payload to `r`, and field access
just works.

## Supported pattern forms

| Form | Example |
|------|---------|
| Literal | `0`, `"x"`, `true` |
| Wildcard | `_` |
| Binding | `x` (any lowercase identifier; binds the whole subject) |
| Variant constructor | `Active(score)`, `Inactive(reason)` — fields bound in declaration order, at most as many as the variant declares |
| Variant with no fields | `Pending` |
| Object destructure (shorthand) | `Point { x, y }` — binds `x` and `y` to the object's field values |
| Object destructure (literal match) | `Point { x: 0, y: 0 }` — matches only when both fields equal the literal |
| Object destructure (rebind) | `Point { x: a, y: b }` — binds the field's value to a different name |

## Object destructure in practice

```yoru
object Point { x: Int, y: Int }

fn label(p: Point) -> String {
  match p {
    Point { x: 0, y: 0 } => "origin"
    Point { x: 0, y }    => "on y-axis at " + to_string(y)
    Point { x, y: 0 }    => "on x-axis at " + to_string(x)
    Point { x, y }       => "(" + to_string(x) + ", " + to_string(y) + ")"
  }
}
```

If the subject is not of the named type, the arm doesn't match — so
destructure patterns also serve as type guards inside a `match` with
mixed inputs. A pattern field the object does not declare is an error
(`Point has no field 'z'`), and bound fields carry their declared types.
