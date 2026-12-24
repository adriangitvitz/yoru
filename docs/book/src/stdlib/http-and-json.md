# HTTP and JSON

## `HTTP`

```yoru
let r  = HTTP.get("https://example.com/users/1")
let r2 = HTTP.post("https://example.com/users",
                   JSON.encode(User { name: "Ada" }))
```

Both return a `Result`. On success, the value is:

```yoru,ignore
Response {
  status: Int,
  headers: Map<String, String>,
  body: String,
}
```

Both accept an **optional headers `Map`** as a final argument:

```yoru,ignore
let headers = Map.of("Authorization", "Bearer " + token,
                     "X-Trace-Id",     trace_id)
let r = HTTP.get(url, headers)
let r2 = HTTP.post(url, body, headers)
```

| Default | Value |
|---------|-------|
| Timeout       | 30 seconds |
| `User-Agent`  | `yoru/0.1` (`DefaultUserAgent` in `stdlib/http.go`) |

For custom timeouts or TLS config, construct an `HTTPProvider` in Go
before launching the interpreter (see `stdlib/http.go`).

### Common pattern

```yoru
fn fetch_status(url: String) -> Int effect [HTTP, Log] {
  let r = HTTP.get(url)
  match r {
    Err(e) => { Log.warn("http " + e.kind); -1 }
    resp   => resp.status
  }
}
```

## `JSON`

| Function | Purpose |
|----------|---------|
| `JSON.encode(v)`       | Any data value → JSON string. Functions are refused with `json_encode_failed`. |
| `JSON.decode(s)`       | JSON string → Yoru value (`ObjectVal`, `ListVal`, or primitive). Invalid JSON is `Result.Err{kind: "json_decode_failed"}`. |
| `JSON.get(v, key)`     | Read a field from a decoded JSON object. |
| `JSON.pretty(v)`       | Encode with indentation.            |
| `JSON.merge(a, b)`     | Shallow merge: keys from `b` override `a`. |

### Encoding

`JSON.encode` takes a named object, a bare `{ key: value }` literal, a
`Map`, a list or a primitive:

```yoru
object User { id: Int, name: String }

let s = JSON.encode(User { id: 1, name: "Ada" })   // {"id":1,"name":"Ada"}
let t = JSON.encode({ id: 1, name: "Ada" })        // same JSON
let u = JSON.encode(Map.of("id", 1, "name", "Ada"))
```

A value that has no JSON form (a function, anywhere inside the value)
returns `Result.Err{kind: "json_encode_failed"}` instead of a string.

### Decoding

```yoru
let s    = "{\"id\":1,\"name\":\"Ada\"}"
let back = JSON.decode(s)              // generic ObjectVal (TypeName="Object")
let nm   = JSON.get(back, "name")      // "Ada"
let id   = int(to_string(JSON.get(back, "id")))
```

### Decoding with a type name

A second argument naming a declared `object` type validates the JSON and
re-tags the resulting ObjectVal, so downstream code sees the typed value.
`yoru check` types the call as `User | Err`:

```yoru
object User { id: Int, name: String }

let name = match JSON.decode("{\"id\":1,\"name\":\"Ada\"}", "User") {
  Err(e) => "invalid: " + e.message,
  user => user.name
}
```

The success value is an `ObjectVal` with `TypeName="User"` and field
access that works the same way as `User { id: 1, name: "Ada" }`.
`let b: User = JSON.decode(s)` also decodes at run time, but `yoru check`
rejects it (`type mismatch: expected User, got Any | Err`): when the JSON
is invalid the binding would hold an `Err` under a `User` annotation.

The typed form checks every declared field against the JSON and
returns `Result.Err{kind: "json_decode_failed"}` naming the first
problem:

| JSON | Field | Result |
|------|-------|--------|
| field absent | `name: String` | `missing required field 'name'` |
| field absent or `null` | `nick: Option[String]` or a field with a default | accepted, the field is `nil` |
| `"x"` | `id: Int` | `field 'id': expected Int, got String` |
| `2` | `x: Float` | accepted as `2.0` |
| `{"city": 5}` | `addr: Addr` (declared object) | `field 'addr.city': expected String, got Int` |
| `["a", 2]` | `tags: List[String]` | `field 'tags[1]': expected String, got Int` |

Extra JSON fields are kept. Pair with `?`, `??`, or `match` at the call site:

```yoru,ignore
let u: User = JSON.decode(req.body)
match u {
  Err(e) => bad_request("invalid payload: " + e.message)
  user   => ok(user)
}
```

The annotation form is **passive** — if the RHS already produced a
typed ObjectVal (e.g. `let u: User = OtherType { ... }`), the
annotation does **not** clobber the existing tag. Use the explicit
two-arg form when you need the coercion to happen unconditionally.
