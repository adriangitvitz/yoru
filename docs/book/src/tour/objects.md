# Objects

Objects are named records. They hold state. They do not have inheritance.

## Declaring

```yoru
object User {
  id: String,
  email: String,
  active: Bool,
}
```

## Constructing

Use the type name followed by `{ field: value, ... }`:

```yoru
object User {
  id: String,
  email: String,
  active: Bool,
}

let u = User { id: "u1", email: "a@example.com", active: true }
println(u.email)        // a@example.com
```

Field access uses dot notation. A typed literal must give every field
that has no default, no undeclared field, and values of the declared
type. `yoru check` reports each mistake, and the runtime refuses the
same literal if the checker was skipped:

| Literal | Error |
| --- | --- |
| `User { id: "u1", email: "e" }` | `object 'User' is missing field 'active'` |
| `User { id: "u1", email: "e", active: true, x: 1 }` | `object 'User' has no field 'x'` |
| `User { id: 1, email: "e", active: true }` | `field 'id' of 'User': expected String, got Int` |

A field declared with a default (`size: Int = 10`) may be omitted; the
default fills it. An `Option[T]` field accepts `nil`.

Reading a field the type does not declare is an error too:
`u.nope` fails with `User has no field 'nope'`, and calling a method no
`impl` defines fails with `User has no method 'missing'`.

Bare `{ key: value, ... }` literals also parse — they produce a generic
`Object` value (the same shape `JSON.decode` returns). A bare record has
no declared shape, so a missing key reads as `nil`, the same as a map.
Use a typed object when you want field-level checking; use a bare
literal for an ad-hoc record:

```yoru
let cfg = { host: "localhost", port: 8080 }
println(cfg.host)       // localhost
```

## Updating

An object value never changes in place. Through a `let` binding no field
can be assigned: `u.email = "x"` fails with
`cannot assign to immutable binding 'u'`. Through a `mut` binding, a
field assignment builds an updated copy and rebinds the variable, so any
other name that held the old value still sees the old value:

```yoru
object Counter {
  n: Int,
}

mut c = Counter { n: 1 }
let before = c
c.n += 4
println(c.n)            // 5
println(before.n)       // 1
```

The same holds for nested places: `b.items[1] = 9` on a `mut b` replaces
`b` with a copy whose list has the new element.

There is no spread syntax for field copy, so building a new value from
an old one lists every field explicitly:

```yoru,ignore
let archived = User {
  id: u.id,
  email: u.email,
  active: false,
}
```

## Methods via `impl`

Two impl shapes work. A plain `impl` attaches methods without a
protocol:

```yoru
object User {
  id: String,
  email: String,
  active: Bool,
}

impl User {
  fn display(self) -> String {
    self.email + (if self.active { " (active)" } else { " (archived)" })
  }
}

let u = User { id: "u1", email: "a@example.com", active: true }
println(u.display())    // a@example.com (active)
```

A protocol implementation is required when callers depend on the
behaviour-by-shape rather than the concrete type. The impl must define
every method the protocol lists, or the checker reports
`impl Display for User is missing method 'tag'`:

```yoru
object User {
  id: String,
  email: String,
  active: Bool,
}

protocol Display { fn show(self) -> String }

impl Display for User {
  fn show(self) -> String { "User(" + self.email + ")" }
}

println(User { id: "u1", email: "a@example.com", active: true }.show())
```

The first parameter is **bare `self`** (no capability annotation in the
source today), and it is the only way a method reaches its object. A
method body sees `self`, its parameters and top-level names; it does not
see the caller's local variables. `self` cannot be assigned, so a method
that wants to "change" its object returns a new one. Methods are called
with dot syntax, and the checker checks their arguments and return type
like any function call.

## Delegation (composition over inheritance)

You can embed one object inside another and automatically expose its
fields and methods.

```yoru
object User {
  id: String,
  email: String,
  active: Bool,
}

protocol Display { fn show(self) -> String }

impl Display for User {
  fn show(self) -> String { "User(" + self.email + ")" }
}

object AdminUser {
  delegate base: User,
  permissions: [String],
}

let a = AdminUser {
  base: User { id: "u2", email: "root@example.com", active: true },
  permissions: ["read", "write"],
}
println(a.show())       // User(root@example.com)
println(a.email)        // root@example.com
```

The `delegate` field makes the outer object behave as if it implemented
every protocol that `User` implements. If `User` has a `Display` impl,
`AdminUser` gets that impl for free, and `User`'s fields read through
`a` directly. The delegate itself is a required field of the literal.

## When to use an object vs. an enum

- **Object** when the shape is fixed and every instance has the same set
  of fields. (Users, requests, responses, config.)
- **Enum** when an instance is *one of* several variants with different
  fields. (Results, events, parser AST.) See
  [Enums and pattern matching](./enums-and-matching.md).
