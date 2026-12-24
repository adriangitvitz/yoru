# Protocols and `impl`

A **protocol** is a behavioural contract — like a Go interface or a Rust
trait — but it can also declare which effects its methods are allowed to
use. Methods attach to an object either through a protocol
(`impl Protocol for Type`) or through a plain `impl Type` block.

## Declaring a protocol

```yoru
protocol Serializable {
  fn serialize(self) -> Bytes effect [JSON]
  fn deserialize(data: Bytes) -> Result[Self, Error] effect [JSON]
}
```

Notes:

- `self` is **bare** — no capability annotation (no `self: ref`).
- `Self` refers to the implementing type.
- Methods may declare effects with `effect [...]`.

## Implementing a protocol

The syntax is `impl ProtocolName for TypeName { ... }`:

```yoru
protocol Serializable {
  fn serialize(self) -> Bytes effect [JSON]
  fn deserialize(data: Bytes) -> Result[Self, Error] effect [JSON]
}

object User {
  id: String,
  email: String,
}

impl Serializable for User {
  fn serialize(self) -> Bytes effect [JSON] {
    Bytes.from(JSON.encode(self))
  }
  fn deserialize(data: Bytes) -> Result[User, Error] effect [JSON] {
    Ok(JSON.decode(data.to_string(), "User")?)
  }
}
```

After this `impl`, any `User` value carries the `Serializable` methods.
A method without `self` is called on the type itself:

```yoru,ignore
let u = User { id: "u1", email: "a@example.com" }
let bytes = u.serialize()
let back = User.deserialize(bytes)   // Result.Ok(User { ... })
```

An `impl P for T` must match the protocol exactly, and `yoru check`
reports each difference:

| Difference | Error |
| --- | --- |
| a protocol method is not implemented | `impl Display for User is missing method 'show'` |
| a different number of parameters | `impl Display for User: method 'show' takes 1 parameter, the protocol declares 0` |
| a different return type (`Self` reads as the implementing type) | `impl Display for User: method 'show' returns Int, the protocol declares String` |
| an effect the protocol method does not declare | `impl Display for User: method 'show' declares effect 'Log', which the protocol does not` |
| a method the protocol does not list | `impl Display for User: method 'extra' is not part of protocol 'Display'` |

Defining the same method twice for one type, in one `impl` or across
several, is rejected too (`method 'show' is defined twice for User`).

## Depending on the shape

A protocol name is a type. A parameter typed with a protocol accepts any
value whose type implements it — directly or through a `delegate` field —
and calls on it are checked against the protocol's method signatures:

```yoru
object User { id: String }
object Product { sku: String }

protocol Display { fn show(self) -> String }

impl Display for User { fn show(self) -> String { "User " + self.id } }
impl Display for Product { fn show(self) -> String { "Product " + self.sku } }

fn render(d: Display) -> String { d.show() }

println(render(User { id: "u1" }))       // User u1
println(render(Product { sku: "p9" }))   // Product p9
```

Passing a type without an `impl Display` fails with
`argument 1 of 'render': Other does not implement Display`, and
`d.hide()` fails with `Display has no method 'hide'`. Calling a method
also adds its declared effects to the caller's effect set, so a caller
of `u.serialize()` must declare `JSON`.

## Plain `impl Type { ... }` is also valid

If you only need to attach methods to a single type (no polymorphism),
skip the protocol and use a plain impl block. Methods land on the type
directly:

```yoru
object User {
  id: String,
  email: String,
}

impl User {
  fn display(self) -> String { self.id + " <" + self.email + ">" }
}
```

Use a protocol when you need callers to depend on the *shape* across
multiple types. Use a plain impl for type-local helpers.

## When to reach for a protocol

- You have **two or more** object types that need to share a method
  signature.
- You want callers to depend on the **shape**, not the concrete type.
- You want effect annotations to be part of the contract.

If only one type ever implements a behaviour and you don't need
polymorphism, a regular top-level function is cleaner than introducing
a protocol just to define a method.
