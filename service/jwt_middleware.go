package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
)

// JWTMiddleware verifies the Authorization Bearer token against the given
// HMAC-SHA256 secret. On success it stamps the claims as an ObjectVal onto
// req.context under "jwt_claims" and lets the request through. On any
// failure (missing header, malformed token, bad signature, expired exp) it
// short-circuits with 401 Unauthorized.
//
// Token format is the one produced by service/auth.yr's jwt_sign:
//
//	header  = base64url(JSON.encode({"alg":"HS256","typ":"JWT"}))
//	payload = base64url(JSON.encode(claims))
//	sig     = base64url(hex(HMAC-SHA256(secret, header + "." + payload)))
//
// The signature is base64url(*hex*), not base64url(raw bytes) — that
// matches what jwt_sign emits in Yoru land. Internal-only quirk; if you
// need RFC 7519-compatible tokens, sign them with an external library and
// adapt the verifier.
func JWTMiddleware(secret string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authz := r.Header.Get("Authorization")
			if !strings.HasPrefix(authz, "Bearer ") {
				writeUnauthorized(w)
				return
			}
			token := strings.TrimPrefix(authz, "Bearer ")
			claims, ok := verifyJWT(token, secret)
			if !ok {
				writeUnauthorized(w)
				return
			}
			r = SetRequestContext(r, "jwt_claims", claimsToMap(claims))
			next.ServeHTTP(w, r)
		})
	}
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
}

// verifyJWT returns the decoded claims as an ObjectVal on success.
// All failure paths return (nil, false); the caller maps that to 401 and
// must not leak which check failed (avoids token-shape oracle attacks).
func verifyJWT(token, secret string) (*interpreter.ObjectVal, bool) {
	if secret == "" {
		// Fail closed when the middleware was registered without a secret —
		// safer than accidentally accepting every request.
		return nil, false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, false
	}
	signingInput := parts[0] + "." + parts[1]

	// Recompute the expected sig the same way auth.yr does:
	// base64url(hex(HMAC-SHA256(secret, signingInput))).
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signingInput))
	expectedSig := base64.RawURLEncoding.EncodeToString(
		[]byte(hex.EncodeToString(mac.Sum(nil))),
	)
	if !hmac.Equal([]byte(expectedSig), []byte(parts[2])) {
		return nil, false
	}

	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, false
	}
	var raw map[string]any
	if err := json.Unmarshal(payloadJSON, &raw); err != nil {
		return nil, false
	}

	// exp is mandatory and must be in the future. Missing exp → fail closed.
	expRaw, ok := raw["exp"]
	if !ok {
		return nil, false
	}
	var exp int64
	switch v := expRaw.(type) {
	case float64:
		exp = int64(v)
	case int64:
		exp = v
	default:
		return nil, false
	}
	if exp < time.Now().Unix() {
		return nil, false
	}

	// Surface claims as a MapVal so handlers can read them dynamically with
	// `claims.get("sub")` — same shape every other req.context value uses.
	// We return an ObjectVal here only inside `verifyJWT` for the unit test
	// helper's benefit; the caller (JWTMiddleware) re-wraps as a MapVal
	// before stamping onto req.context.
	fields := make(map[string]interpreter.Value, len(raw))
	for k, v := range raw {
		fields[k] = jsonClaimValue(v)
	}
	return &interpreter.ObjectVal{
		TypeName: "JWTClaims",
		Fields:   fields,
	}, true
}

// claimsToMap converts the ObjectVal returned by verifyJWT into a MapVal
// suitable for stamping onto req.context. Keeping the two shapes apart
// means verifyJWT stays usable for in-process Go callers that want the
// typed object, while handlers get the dynamic .get(k) interface.
func claimsToMap(claims *interpreter.ObjectVal) *interpreter.MapVal {
	entries := make(map[string]interpreter.Value, len(claims.Fields))
	var order []string
	for k, v := range claims.Fields {
		entries[k] = v
		order = append(order, k)
	}
	return &interpreter.MapVal{Entries: entries, Order: order}
}

func jsonClaimValue(v any) interpreter.Value {
	switch x := v.(type) {
	case string:
		return &interpreter.StringVal{V: x}
	case float64:
		if x == float64(int64(x)) {
			return &interpreter.IntVal{V: int64(x)}
		}
		return &interpreter.FloatVal{V: x}
	case bool:
		return &interpreter.BoolVal{V: x}
	case nil:
		return &interpreter.NilVal{}
	}
	return &interpreter.NilVal{}
}

func init() {
	RegisterMiddleware("JWT", func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware {
		var secret string
		if ref.Method == "verify" {
			if s, ok := middlewareStringArg(ref, 0, interp); ok {
				secret = s
			}
		}
		// `JWT` bare or `JWT.verify` without args → fail-closed middleware.
		return JWTMiddleware(secret)
	})
}
