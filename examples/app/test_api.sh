#!/usr/bin/env bash
# Integration test for examples/app multi-file HTTP API
# Uses `yoru run` which auto-starts the HTTP server from the service declaration.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
SERVER_PID=""
PASS=0
FAIL=0
TESTS=()

cleanup() {
  if [ -n "$SERVER_PID" ]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
}
trap cleanup EXIT

# --- Helpers ---

assert_status() {
  local label="$1" expected="$2" actual="$3"
  if [ "$expected" = "$actual" ]; then
    PASS=$((PASS + 1))
    TESTS+=("PASS: $label")
  else
    FAIL=$((FAIL + 1))
    TESTS+=("FAIL: $label (expected $expected, got $actual)")
  fi
}

assert_contains() {
  local label="$1" expected="$2" body="$3"
  if echo "$body" | grep -q "$expected"; then
    PASS=$((PASS + 1))
    TESTS+=("PASS: $label")
  else
    FAIL=$((FAIL + 1))
    TESTS+=("FAIL: $label (body missing '$expected')")
  fi
}

# --- Start server via yoru run ---

echo "Starting HTTP server via yoru run..."
cd "$PROJECT_ROOT"
go run ./cmd/yoru/ run examples/app/main.yr &
SERVER_PID=$!

# Wait for server to be ready
for i in $(seq 1 30); do
  if curl -s -o /dev/null http://localhost:9090/openapi.json 2>/dev/null; then
    break
  fi
  sleep 0.1
done

echo "Server ready (PID $SERVER_PID)"
echo ""

# --- Test 1: Login as regular user ---

RESP=$(curl -s -w "\n%{http_code}" -X POST http://localhost:9090/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"password123"}')
BODY=$(echo "$RESP" | sed '$d')
STATUS=$(echo "$RESP" | tail -1)

assert_status "POST /auth/login returns 200" "200" "$STATUS"
assert_contains "POST /auth/login returns token" "token" "$BODY"

TOKEN=$(echo "$BODY" | python3 -c "import sys,json; print(json.load(sys.stdin)['token'])" 2>/dev/null || echo "")

if [ -z "$TOKEN" ]; then
  echo "FATAL: Could not extract token from login response"
  exit 1
fi

# --- Test 2: List orders with valid token ---

RESP=$(curl -s -w "\n%{http_code}" http://localhost:9090/orders \
  -H "Authorization: Bearer $TOKEN")
BODY=$(echo "$RESP" | sed '$d')
STATUS=$(echo "$RESP" | tail -1)

assert_status "GET /orders with valid token returns 200" "200" "$STATUS"
assert_contains "GET /orders returns order list" "Keyboard" "$BODY"

# --- Test 3: List orders with bad token ---

RESP=$(curl -s -w "\n%{http_code}" http://localhost:9090/orders \
  -H "Authorization: Bearer invalid.token.here")
STATUS=$(echo "$RESP" | tail -1)

assert_status "GET /orders with bad token returns 401" "401" "$STATUS"

# --- Test 4: List orders with no auth header ---

RESP=$(curl -s -w "\n%{http_code}" http://localhost:9090/orders)
STATUS=$(echo "$RESP" | tail -1)

assert_status "GET /orders with no auth returns 401" "401" "$STATUS"

# --- Test 5: Create order with valid token ---

RESP=$(curl -s -w "\n%{http_code}" -X POST http://localhost:9090/orders \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"item":"Laptop","total":999}')
BODY=$(echo "$RESP" | sed '$d')
STATUS=$(echo "$RESP" | tail -1)

assert_status "POST /orders with valid token returns 201" "201" "$STATUS"
assert_contains "POST /orders returns created order" "Laptop" "$BODY"

# --- Test 6: Get specific order ---

RESP=$(curl -s -w "\n%{http_code}" http://localhost:9090/orders/ord-1 \
  -H "Authorization: Bearer $TOKEN")
BODY=$(echo "$RESP" | sed '$d')
STATUS=$(echo "$RESP" | tail -1)

assert_status "GET /orders/ord-1 with valid token returns 200" "200" "$STATUS"
assert_contains "GET /orders/ord-1 returns order" "Keyboard" "$BODY"

# --- Test 7: Login as admin ---

RESP=$(curl -s -w "\n%{http_code}" -X POST http://localhost:9090/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"admin@example.com","password":"password123"}')
BODY=$(echo "$RESP" | sed '$d')
STATUS=$(echo "$RESP" | tail -1)

assert_status "POST /auth/login as admin returns 200" "200" "$STATUS"

ADMIN_TOKEN=$(echo "$BODY" | python3 -c "import sys,json; print(json.load(sys.stdin)['token'])" 2>/dev/null || echo "")

# --- Test 8: Delete order as admin ---

RESP=$(curl -s -w "\n%{http_code}" -X DELETE http://localhost:9090/orders/ord-1 \
  -H "Authorization: Bearer $ADMIN_TOKEN")
BODY=$(echo "$RESP" | sed '$d')
STATUS=$(echo "$RESP" | tail -1)

assert_status "DELETE /orders/ord-1 as admin returns 200" "200" "$STATUS"
assert_contains "DELETE /orders/ord-1 returns deleted" "deleted" "$BODY"

# --- Test 9: Delete order as regular user (should be 403) ---

RESP=$(curl -s -w "\n%{http_code}" -X DELETE http://localhost:9090/orders/ord-1 \
  -H "Authorization: Bearer $TOKEN")
STATUS=$(echo "$RESP" | tail -1)

assert_status "DELETE /orders/ord-1 as user returns 403" "403" "$STATUS"

# --- Test 10: Invalid credentials ---

RESP=$(curl -s -w "\n%{http_code}" -X POST http://localhost:9090/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"wrong"}')
STATUS=$(echo "$RESP" | tail -1)

assert_status "POST /auth/login with wrong password returns 400" "400" "$STATUS"

# --- Summary ---

echo "=== Results ==="
for t in "${TESTS[@]}"; do
  echo "  $t"
done
echo ""
echo "$PASS passed, $FAIL failed out of $((PASS + FAIL)) tests"

if [ "$FAIL" -gt 0 ]; then
  exit 1
fi
echo "All tests passed!"
