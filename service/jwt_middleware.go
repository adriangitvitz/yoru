package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
)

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

func verifyJWT(token, secret string) (*interpreter.ObjectVal, bool) {
	if secret == "" {
		return nil, false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, false
	}
	signingInput := parts[0] + "." + parts[1]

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

	fields := make(map[string]interpreter.Value, len(raw))
	for k, v := range raw {
		fields[k] = jsonClaimValue(v)
	}
	return &interpreter.ObjectVal{
		TypeName: "JWTClaims",
		Fields:   fields,
	}, true
}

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
	RegisterCheckedMiddleware("JWT", func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) (Middleware, error) {
		if ref.Method != "verify" {
			return nil, fmt.Errorf("middleware JWT.%s: unknown form — use JWT.verify(secret)", ref.Method)
		}
		secret, ok := middlewareStringArg(ref, 0, interp)
		if !ok || secret == "" || len(ref.Args) != 1 {
			return nil, fmt.Errorf("middleware JWT.verify needs a non-empty String secret")
		}
		return JWTMiddleware(secret), nil
	})
}
