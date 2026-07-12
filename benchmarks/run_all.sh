#!/bin/bash
set -euo pipefail

# Yoru Benchmark Suite — Performance & Expressiveness
# Compares Yoru vs Go vs Python

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
YORU="$ROOT_DIR/yoru"

RED='\033[0;31m'
GREEN='\033[0;32m'
CYAN='\033[0;36m'
BOLD='\033[1m'
DIM='\033[2m'
RESET='\033[0m'

# ─── Build ──────────────────────────────────────────────────

echo -e "${BOLD}Building Yoru...${RESET}"
(cd "$ROOT_DIR" && go build -o yoru ./cmd/yoru/)
echo -e "${GREEN}Built $YORU${RESET}"
echo ""

# ─── Performance Benchmarks ────────────────────────────────

declare -a PERF_NAMES=()
declare -a PERF_GO=()
declare -a PERF_PY=()
declare -a PERF_YR=()

time_cmd() {
    # Returns wall-clock time in seconds (3 decimal places)
    local start end elapsed
    start=$(python3 -c 'import time; print(f"{time.time():.6f}")')
    eval "$@" > /dev/null 2>&1
    end=$(python3 -c 'import time; print(f"{time.time():.6f}")')
    elapsed=$(python3 -c "print(f'{$end - $start:.3f}')")
    echo "$elapsed"
}

run_perf_benchmark() {
    local name="$1"
    local dir="$SCRIPT_DIR/perf/$2"
    local go_file="$3"
    local py_file="$4"
    local yr_file="$5"

    echo -e "${CYAN}[$name]${RESET}"

    # Go: compile and run
    local go_bin="$dir/bench_go"
    (cd "$dir" && go build -o bench_go "$go_file") 2>/dev/null
    local go_time
    go_time=$(time_cmd "$go_bin")
    rm -f "$go_bin"
    echo -e "  Go:     ${GREEN}${go_time}s${RESET}"

    # Python
    local py_time
    py_time=$(time_cmd python3 "$dir/$py_file")
    echo -e "  Python: ${GREEN}${py_time}s${RESET}"

    # Yoru
    local yr_time
    yr_time=$(time_cmd "$YORU" run "$dir/$yr_file")
    echo -e "  Yoru:   ${GREEN}${yr_time}s${RESET}"

    PERF_NAMES+=("$name")
    PERF_GO+=("$go_time")
    PERF_PY+=("$py_time")
    PERF_YR+=("$yr_time")
    echo ""
}

echo -e "${BOLD}═══ Performance Benchmarks ═══${RESET}"
echo ""

run_perf_benchmark "Fibonacci(30)" "fibonacci" "fib.go" "fib.py" "fib.yr"
run_perf_benchmark "Loop Sum 1M"   "loop_sum"  "sum.go" "sum.py" "sum.yr"
run_perf_benchmark "List Ops 10k"  "list_ops"  "ops.go" "ops.py" "ops.yr"
run_perf_benchmark "String Ops 10k" "string_ops" "str.go" "str.py" "str.yr"

# ─── Expressiveness Benchmarks ─────────────────────────────

declare -a EXPR_NAMES=()
declare -a EXPR_GO=()
declare -a EXPR_PY=()
declare -a EXPR_YR=()

count_loc() {
    # Count non-empty, non-comment lines
    local file="$1"
    grep -cvE '^\s*$|^\s*//|^\s*#' "$file" 2>/dev/null || echo "0"
}

run_expr_benchmark() {
    local name="$1"
    local dir="$SCRIPT_DIR/expressiveness/$2"
    local go_file="$3"
    local py_file="$4"
    local yr_file="$5"

    local go_loc py_loc yr_loc
    go_loc=$(count_loc "$dir/$go_file")
    py_loc=$(count_loc "$dir/$py_file")
    yr_loc=$(count_loc "$dir/$yr_file")

    echo -e "${CYAN}[$name]${RESET}"
    echo -e "  Go:     ${go_loc} lines"
    echo -e "  Python: ${py_loc} lines"
    echo -e "  Yoru:   ${yr_loc} lines"

    EXPR_NAMES+=("$name")
    EXPR_GO+=("$go_loc")
    EXPR_PY+=("$py_loc")
    EXPR_YR+=("$yr_loc")
    echo ""
}

echo -e "${BOLD}═══ Expressiveness Benchmarks (Lines of Code) ═══${RESET}"
echo ""

run_expr_benchmark "Worker Pool"    "worker_pool"    "pool.go" "pool.py" "pool.yr"
run_expr_benchmark "Effect Testing" "effect_testing"  "test.go" "test.py" "test.yr"
run_expr_benchmark "Pipeline ETL"   "pipeline_etl"    "etl.go"  "etl.py"  "etl.yr"
run_expr_benchmark "AI Agent + MCP" "ai_agent"        "agent.go" "agent.py" "agent.yr"

# ─── Summary Tables ────────────────────────────────────────

echo -e "${BOLD}═══════════════════════════════════════════════════${RESET}"
echo -e "${BOLD}                  RESULTS SUMMARY                  ${RESET}"
echo -e "${BOLD}═══════════════════════════════════════════════════${RESET}"
echo ""

# Performance table
printf "${BOLD}%-20s %10s %10s %10s${RESET}\n" "PERFORMANCE" "Go" "Python" "Yoru"
printf "%-20s %10s %10s %10s\n" "────────────────────" "──────────" "──────────" "──────────"
for i in "${!PERF_NAMES[@]}"; do
    printf "%-20s %9ss %9ss %9ss\n" "${PERF_NAMES[$i]}" "${PERF_GO[$i]}" "${PERF_PY[$i]}" "${PERF_YR[$i]}"
done
echo ""

# Expressiveness table
printf "${BOLD}%-20s %10s %10s %10s${RESET}\n" "EXPRESSIVENESS" "Go" "Python" "Yoru"
printf "%-20s %10s %10s %10s\n" "────────────────────" "──────────" "──────────" "──────────"
for i in "${!EXPR_NAMES[@]}"; do
    printf "%-20s %8s L %8s L %8s L\n" "${EXPR_NAMES[$i]}" "${EXPR_GO[$i]}" "${EXPR_PY[$i]}" "${EXPR_YR[$i]}"
done
echo ""

# Calculate totals
total_go_loc=0
total_py_loc=0
total_yr_loc=0
for i in "${!EXPR_GO[@]}"; do
    total_go_loc=$((total_go_loc + ${EXPR_GO[$i]}))
    total_py_loc=$((total_py_loc + ${EXPR_PY[$i]}))
    total_yr_loc=$((total_yr_loc + ${EXPR_YR[$i]}))
done
printf "%-20s %8s L %8s L %8s L\n" "TOTAL" "$total_go_loc" "$total_py_loc" "$total_yr_loc"

# Ratios
if [ "$total_yr_loc" -gt 0 ]; then
    go_ratio=$(python3 -c "print(f'{$total_go_loc / $total_yr_loc:.1f}')")
    py_ratio=$(python3 -c "print(f'{$total_py_loc / $total_yr_loc:.1f}')")
    echo ""
    echo -e "${BOLD}Expressiveness ratio:${RESET} Go is ${go_ratio}x more verbose | Python is ${py_ratio}x more verbose"
fi

echo ""
echo -e "${DIM}Note: Go is compiled and expected to be fastest. Yoru is a tree-walking"
echo -e "interpreter — performance parity with Python on compute tasks is the goal.${RESET}"
