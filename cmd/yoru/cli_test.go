package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var yoruBin string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "yoru-cli-test")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	yoruBin = filepath.Join(tmpDir, "yoru")
	cmd := exec.Command("go", "build", "-o", yoruBin, ".")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic("failed to build yoru binary: " + string(out))
	}

	os.Exit(m.Run())
}

type runResult struct {
	stdout   string
	stderr   string
	exitCode int
}

func runYoru(t *testing.T, args []string, stdin string) runResult {
	t.Helper()
	cmd := exec.Command(yoruBin, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()
	exitCode := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		exitCode = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("failed to run yoru: %v", err)
	}

	return runResult{
		stdout:   stdoutBuf.String(),
		stderr:   stderrBuf.String(),
		exitCode: exitCode,
	}
}

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

// ---------------------------------------------------------------------------
// VERSION (Tests 1-2)
// ---------------------------------------------------------------------------

func TestCLI_Version_PrintsVersion(t *testing.T) {
	r := runYoru(t, []string{"version"}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, "yoru 0.1.0")
	assert.Contains(t, r.stdout, "Phase 0")
}

func TestCLI_NoArgs_PrintsUsage(t *testing.T) {
	r := runYoru(t, []string{}, "")
	assert.Equal(t, 1, r.exitCode)
	assert.Contains(t, r.stderr, "usage: yoru")
	assert.Contains(t, r.stderr, "run")
	assert.Contains(t, r.stderr, "check")
	assert.Contains(t, r.stderr, "repl")
	assert.Contains(t, r.stderr, "fmt")
}

// ---------------------------------------------------------------------------
// CHECK (Tests 3-8)
// ---------------------------------------------------------------------------

func TestCLI_Check_ValidProgram(t *testing.T) {
	f := writeTempFile(t, "valid.yr", `
fn greet(name: String) -> String {
	"Hello " + name
}
let msg = greet("world")
`)
	r := runYoru(t, []string{"check", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, ": ok")
}

func TestCLI_Check_ModuleWithImports_SeesImportedEffects(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "clock.yr"), []byte(`export fn stamp() -> String effect [Time] { Time.now_iso() }
`), 0o644))
	handler := filepath.Join(dir, "handler.yr")
	require.NoError(t, os.WriteFile(handler, []byte(`import "./clock"
fn respond() -> String effect [Time] { stamp() }
`), 0o644))

	r := runYoru(t, []string{"check", handler}, "")

	assert.Equal(t, 0, r.exitCode, "stderr: %s", r.stderr)
	assert.Contains(t, r.stdout, "handler.yr: ok")
}

func TestCLI_Check_ErrorInImportedFile_IsReported(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.yr"), []byte(`export fn n() -> Int { "not an int" }
`), 0o644))
	entry := filepath.Join(dir, "main.yr")
	require.NoError(t, os.WriteFile(entry, []byte(`import "./bad"
let x = n()
`), 0o644))

	r := runYoru(t, []string{"check", entry}, "")

	assert.Equal(t, 2, r.exitCode)
	assert.Contains(t, r.stderr, "return type mismatch: expected Int, got String")
}

func TestCLI_Check_PrintsWarningsAndSucceeds(t *testing.T) {
	f := writeTempFile(t, "warn.yr", `agent A { model: "m" system: "s" config { budget_tokens: 1024 } }
`)
	r := runYoru(t, []string{"check", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stderr, "warn.yr: warning: agent 'A': budget_tokens is deprecated")
	assert.Contains(t, r.stdout, "warn.yr: ok")
}

func TestCLI_Check_ParseError(t *testing.T) {
	f := writeTempFile(t, "bad.yr", `fn foo( {`)
	r := runYoru(t, []string{"check", f}, "")
	assert.Equal(t, 2, r.exitCode)
	assert.Contains(t, r.stderr, "parse error")
}

func TestCLI_Check_TypeErrorUnknownType(t *testing.T) {
	f := writeTempFile(t, "unknown.yr", `
object Foo {
	x: NonExistentType,
}
`)
	r := runYoru(t, []string{"check", f}, "")
	assert.Equal(t, 2, r.exitCode)
	assert.Contains(t, r.stderr, "type error")
	assert.Contains(t, r.stderr, "unknown type")
}

func TestCLI_Check_TypeErrorUnhandledEffect(t *testing.T) {
	f := writeTempFile(t, "effect.yr", `
fn do_stuff() -> String {
	HTTP.get("/api")
}
`)
	r := runYoru(t, []string{"check", f}, "")
	assert.Equal(t, 2, r.exitCode)
	assert.Contains(t, r.stderr, "type error")
	assert.Contains(t, r.stderr, "HTTP")
}

func TestCLI_Check_IsoAliasingError(t *testing.T) {
	f := writeTempFile(t, "iso.yr", `
fn test_iso() {
	let x: iso Int = 42
	let y = x
}
`)
	r := runYoru(t, []string{"check", f}, "")
	assert.Equal(t, 2, r.exitCode)
	assert.Contains(t, r.stderr, "type error")
	assert.Contains(t, r.stderr, "iso")
}

func TestCLI_Check_MultipleErrors_AllReported(t *testing.T) {
	f := writeTempFile(t, "multi.yr", `
object A {
	x: FakeType1,
}
object B {
	y: FakeType2,
}
`)
	r := runYoru(t, []string{"check", f}, "")
	assert.Equal(t, 2, r.exitCode)
	assert.Contains(t, r.stderr, "FakeType1")
	assert.Contains(t, r.stderr, "FakeType2")
}

// ---------------------------------------------------------------------------
// RUN (Tests 9-18)
// ---------------------------------------------------------------------------

func TestCLI_Run_HelloWorld(t *testing.T) {
	f := writeTempFile(t, "hello.yr", `
fn main() {
	println("Hello, World!")
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "Hello, World!\n", r.stdout)
}

func TestCLI_Run_ArithmeticOutput(t *testing.T) {
	f := writeTempFile(t, "arith.yr", `
fn main() {
	let x = 2 + 3
	println(to_string(x * 4))
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "20\n", r.stdout)
}

func TestCLI_Run_MultiLinePrint(t *testing.T) {
	f := writeTempFile(t, "multi.yr", `
fn main() {
	println("line 1")
	println("line 2")
	println("line 3")
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "line 1\nline 2\nline 3\n", r.stdout)
}

func TestCLI_Run_FunctionDefinitionAndCall(t *testing.T) {
	f := writeTempFile(t, "fn.yr", `
fn add(a: Int, b: Int) -> Int {
	a + b
}

fn main() {
	println(to_string(add(10, 20)))
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "30\n", r.stdout)
}

func TestCLI_Run_ActorProgram(t *testing.T) {
	f := writeTempFile(t, "actor.yr", `
actor Counter {
	state count: Int = 0
	receive Increment {
		self.count += 1
	}
	receive GetCount -> Int {
		self.count
	}
}

fn main() {
	let c = spawn Counter()
	c <- Increment
	c <- Increment
	c <- Increment
	let n = c.ask(GetCount)?
	println(to_string(n))
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "3\n", r.stdout)
}

func TestCLI_Run_MatchExpression(t *testing.T) {
	f := writeTempFile(t, "match.yr", `
enum Color { Red, Green, Blue }

fn describe(c: Color) -> String {
	match c {
		Color.Red => "warm",
		Color.Green => "cool",
		Color.Blue => "cool",
	}
}

fn main() {
	println(describe(Color.Red))
	println(describe(Color.Blue))
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "warm\ncool\n", r.stdout)
}

func TestCLI_Run_RecursiveFunction(t *testing.T) {
	f := writeTempFile(t, "rec.yr", `
fn fib(n: Int) -> Int {
	if n <= 1 { n } else { fib(n - 1) + fib(n - 2) }
}

fn main() {
	println(to_string(fib(10)))
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "55\n", r.stdout)
}

func TestCLI_Run_PipelineProgram(t *testing.T) {
	f := writeTempFile(t, "pipe.yr", `
pipeline Doubled {
	source: List.of([1, 2, 3])
	|> transform: fn(x: Int) -> Int { x * 2 }
	|> sink: Collector.collect()
}

fn main() {
	let result = Doubled.run()
	println(to_string(len(result)))
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "3\n", r.stdout)
}

func TestCLI_Run_IndexOutOfBounds_ReturnsErrResult(t *testing.T) {
	// As of Tier A, out-of-bounds indexing no longer crashes — it produces a
	// Result.Err value the program can pattern-match. The CLI exits cleanly.
	f := writeTempFile(t, "oob.yr", `
fn main() {
	let items = [1, 2, 3]
	let result = items[99]
	println(result)
}

main()
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, "Result.Err")
}

func TestCLI_Run_FileNotFound(t *testing.T) {
	r := runYoru(t, []string{"run", "/nonexistent/path.yr"}, "")
	assert.Equal(t, 1, r.exitCode)
	assert.NotEmpty(t, r.stderr)
}

// ---------------------------------------------------------------------------
// REPL (Tests 19-24)
// ---------------------------------------------------------------------------

func TestCLI_REPL_SingleExpression(t *testing.T) {
	r := runYoru(t, []string{"repl"}, "42\n")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, "42")
}

func TestCLI_REPL_ArithmeticExpression(t *testing.T) {
	r := runYoru(t, []string{"repl"}, "2 + 3 * 4\n")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, "14")
}

func TestCLI_REPL_MultiLineSession(t *testing.T) {
	input := "let x = 10\nlet y = 20\nx + y\n"
	r := runYoru(t, []string{"repl"}, input)
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, "30")
}

func TestCLI_REPL_ErrorDoesNotCrashREPL(t *testing.T) {
	// Use an error without braces so it doesn't trap subsequent input
	input := "!!!\n2 + 2\n"
	r := runYoru(t, []string{"repl"}, input)
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stderr, "parse error")
	assert.Contains(t, r.stdout, "4")
}

func TestCLI_REPL_HelpCommand(t *testing.T) {
	r := runYoru(t, []string{"repl"}, ":help\n")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, ":exit")
	assert.Contains(t, r.stdout, ":help")
	assert.Contains(t, r.stdout, ":reset")
}

func TestCLI_REPL_ResetCommand(t *testing.T) {
	// After reset, defining x again should work (no "already declared" error)
	input := "let x = 42\n:reset\nlet x = 99\nx\n"
	r := runYoru(t, []string{"repl"}, input)
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stderr, "Environment reset")
	assert.Contains(t, r.stdout, "99")
}

// ---------------------------------------------------------------------------
// FMT (Tests 25-28)
// ---------------------------------------------------------------------------

func TestCLI_Fmt_IndentationNormalized(t *testing.T) {
	f := writeTempFile(t, "indent.yr", `fn main() {
      let x = 1
          let y = 2
  x + y
}
`)
	r := runYoru(t, []string{"fmt", f}, "")
	assert.Equal(t, 0, r.exitCode)

	data, err := os.ReadFile(f)
	require.NoError(t, err)
	content := string(data)
	assert.Contains(t, content, "  let x = 1")
	assert.Contains(t, content, "  let y = 2")
	assert.Contains(t, content, "  x + y")
}

func TestCLI_Fmt_TrailingWhitespaceRemoved(t *testing.T) {
	f := writeTempFile(t, "trailing.yr", "fn main() {   \n  let x = 1   \n}   \n")
	r := runYoru(t, []string{"fmt", f}, "")
	assert.Equal(t, 0, r.exitCode)

	data, err := os.ReadFile(f)
	require.NoError(t, err)
	for line := range strings.SplitSeq(string(data), "\n") {
		assert.Equal(t, strings.TrimRight(line, " \t"), line, "trailing whitespace found: %q", line)
	}
}

func TestCLI_Fmt_BlankLineBetweenDeclarations(t *testing.T) {
	f := writeTempFile(t, "blanks.yr", `fn foo() {
  1
}
fn bar() {
  2
}
`)
	r := runYoru(t, []string{"fmt", f}, "")
	assert.Equal(t, 0, r.exitCode)

	data, err := os.ReadFile(f)
	require.NoError(t, err)
	content := string(data)
	// Should have a blank line between the two function declarations
	assert.Contains(t, content, "}\n\nfn bar")
}

func TestCLI_Fmt_InvalidFileProducesError(t *testing.T) {
	f := writeTempFile(t, "invalid.yr", `fn broken( {`)
	original, _ := os.ReadFile(f)
	r := runYoru(t, []string{"fmt", f}, "")
	assert.Equal(t, 2, r.exitCode)
	assert.Contains(t, r.stderr, "parse error")
	// File should not have been modified
	after, _ := os.ReadFile(f)
	assert.Equal(t, string(original), string(after))
}

// ---------------------------------------------------------------------------
// INTEGRATION (Tests 29-30)
// ---------------------------------------------------------------------------

func TestCLI_Run_ExampleCounter(t *testing.T) {
	// Find examples relative to the test binary source
	examplesDir := findExamplesDir(t)
	f := filepath.Join(examplesDir, "counter.yr")
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "Count: 10\nAfter reset: 0\n", r.stdout)
}

func TestCLI_Run_ExamplePipeline(t *testing.T) {
	examplesDir := findExamplesDir(t)
	f := filepath.Join(examplesDir, "pipeline.yr")
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Equal(t, "Even squares: 5\nSum: 220\n", r.stdout)
}

func TestCLI_Run_ForwardsScriptArgsToArgsBuiltin(t *testing.T) {
	tmp := t.TempDir()
	src := `
fn main() {
  for a in args() { println(a) }
}
`
	f := filepath.Join(tmp, "argprint.yr")
	require.NoError(t, os.WriteFile(f, []byte(src), 0o644))

	r := runYoru(t, []string{"run", f, "alpha", "beta", "gamma"}, "")
	require.Equal(t, 0, r.exitCode, "stderr: %s", r.stderr)
	assert.Equal(t, "alpha\nbeta\ngamma\n", r.stdout)
}

func TestCLI_Run_NoScriptArgs_GivesEmptyList(t *testing.T) {
	tmp := t.TempDir()
	src := `
fn main() {
  println(to_string(len(args())))
}
`
	f := filepath.Join(tmp, "argcount.yr")
	require.NoError(t, os.WriteFile(f, []byte(src), 0o644))

	r := runYoru(t, []string{"run", f}, "")
	require.Equal(t, 0, r.exitCode)
	assert.Equal(t, "0\n", r.stdout)
}

func TestCLI_Build_CLITarget_BakesArgsIntoBinary(t *testing.T) {
	tmp := t.TempDir()
	src := `
fn main() {
  for a in args() { println(a) }
}
`
	srcPath := filepath.Join(tmp, "hello.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	binPath := filepath.Join(tmp, "hello")

	r := runYoru(t, []string{"build", "--target", "cli", "--output", binPath, srcPath}, "")
	require.Equal(t, 0, r.exitCode, "build failed: stderr=%s", r.stderr)
	require.FileExists(t, binPath)

	out, err := exec.Command(binPath, "alpha", "beta", "gamma").CombinedOutput()
	require.NoError(t, err, "binary run: %s", string(out))
	assert.Equal(t, "alpha\nbeta\ngamma\n", string(out))
}

// YORU_MOD_PATH lets users who installed the yoru binary outside the
// source tree (e.g. ~/.local/bin/yoru) point builds at the module root
// directly, instead of relying on the cwd-walk or GOPATH fallbacks
// inside findYoruModPath(). Without the override, invoking
// `yoru build --target ...` from a cwd that isn't under the yoru repo
// fails with "cannot locate yoru module root".
func TestCLI_Build_YoruModPathEnvVar_LocatesModuleWhenLookupsFail(t *testing.T) {
	repoRoot := findYoruRoot(t)

	tmp := t.TempDir()
	src := "fn main() { println(\"ok\") }\n"
	srcPath := filepath.Join(tmp, "hello.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	binPath := filepath.Join(tmp, "hello")

	// Run from a cwd with no ancestor go.mod so the cwd-walk strategy
	// can't find the module. Strategy 1 (exe walk) already fails because
	// yoruBin lives in a TestMain tempdir. The negative leg additionally
	// points GOPATH at a fresh tempdir so the GOPATH/src/... probe can't
	// hit a stale local clone — the positive leg leaves GOPATH inherited
	// so `go mod tidy` can reuse the real module cache (a t.TempDir
	// GOPATH leaks read-only files cleanup can't remove).
	isolatedCwd := t.TempDir()
	fakeGopath := t.TempDir()

	scrubYoru := func() []string {
		var out []string
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "YORU_MOD_PATH=") {
				continue
			}
			out = append(out, kv)
		}
		return out
	}
	scrubYoruAndGopath := func() []string {
		var out []string
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "YORU_MOD_PATH=") || strings.HasPrefix(kv, "GOPATH=") {
				continue
			}
			out = append(out, kv)
		}
		return out
	}

	// 1. Without YORU_MOD_PATH and with all fallbacks defanged, build
	//    must fail with the locate error — this is exactly the user-
	//    reported scenario from `which yoru` -> ~/.local/bin/yoru.
	cmd := exec.Command(yoruBin, "build", "--target", "cli", "--output", binPath, srcPath)
	cmd.Dir = isolatedCwd
	cmd.Env = append(scrubYoruAndGopath(), "GOPATH="+fakeGopath)
	out, err := cmd.CombinedOutput()
	require.Error(t, err, "expected failure without YORU_MOD_PATH; got: %s", string(out))
	require.Contains(t, string(out), "cannot locate yoru module root")

	// 2. With YORU_MOD_PATH set to the actual repo root, the build
	//    succeeds even though the cwd-walk and exe-walk strategies fail.
	cmd = exec.Command(yoruBin, "build", "--target", "cli", "--output", binPath, srcPath)
	cmd.Dir = isolatedCwd
	cmd.Env = append(scrubYoru(), "YORU_MOD_PATH="+repoRoot)
	out, err = cmd.CombinedOutput()
	require.NoError(t, err, "build failed with YORU_MOD_PATH=%s: %s", repoRoot, string(out))
	require.FileExists(t, binPath)
}

// YORU_MOD_PATH must point at a directory that actually contains a
// go.mod for the yoru module — otherwise we should fail loudly with the
// same "cannot locate" error rather than silently regressing to the
// other strategies and giving a confusing downstream error.
func TestCLI_Build_YoruModPathEnvVar_InvalidPath_FailsWithLocateError(t *testing.T) {
	tmp := t.TempDir()
	src := "fn main() { println(\"ok\") }\n"
	srcPath := filepath.Join(tmp, "hello.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	binPath := filepath.Join(tmp, "hello")

	bogus := t.TempDir() // no go.mod inside

	scrubbedEnv := func() []string {
		var out []string
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "YORU_MOD_PATH=") || strings.HasPrefix(kv, "GOPATH=") {
				continue
			}
			out = append(out, kv)
		}
		return out
	}

	cmd := exec.Command(yoruBin, "build", "--target", "cli", "--output", binPath, srcPath)
	cmd.Dir = t.TempDir()
	cmd.Env = append(scrubbedEnv(), "YORU_MOD_PATH="+bogus, "GOPATH="+t.TempDir())
	out, err := cmd.CombinedOutput()
	require.Error(t, err, "expected failure with bogus YORU_MOD_PATH; got: %s", string(out))
	require.Contains(t, string(out), "cannot locate yoru module root")
}

// Showcase regression: the llm_file_editor demo exercises every
// primitive added across sessions 21-25 (tagged-enum tool input,
// FS+Path, FS.with_session tracker, Fuzzy / Diff / replace_regex,
// binary detection). If any of those silently break, the demo's
// end-to-end output drifts and this test fails.
func TestCLI_Run_ShowcaseLLMFileEditor(t *testing.T) {
	examplesDir := findExamplesDir(t)
	f := filepath.Join(examplesDir, "showcase", "llm_file_editor.yr")
	r := runYoru(t, []string{"run", f}, "")
	require.Equal(t, 0, r.exitCode, "exit %d, stderr: %s", r.exitCode, r.stderr)
	assert.Contains(t, r.stdout, "=== ListWorkspace ===")
	assert.Contains(t, r.stdout, "=== ReadFile ===")
	assert.Contains(t, r.stdout, "=== ApplyPatches ===")
	assert.Contains(t, r.stdout, "applied: 3", "all three PatchOp variants should apply")
	assert.Contains(t, r.stdout, "// edited by EditorAgent", "Insert variant must inject the new line")
	assert.Contains(t, r.stdout, `-    println("old")`, "fuzzy match must surface the old line in the diff")
	assert.Contains(t, r.stdout, `+    println("NEW")`, "fuzzy match must surface the new line at the original indent")
	assert.Contains(t, r.stdout, "fn goodbye", "regex must rename the function")
	assert.Contains(t, r.stdout, "escape attempt error: path escapes workspace")
	assert.Contains(t, r.stdout, "FS.read on binary -> fs_binary (good)")
	assert.Contains(t, r.stdout, "FS.is_binary -> true")
}

func TestCLI_Run_ShowcasePromptInjectionBlocked(t *testing.T) {
	examplesDir := findExamplesDir(t)
	f := filepath.Join(examplesDir, "showcase", "prompt_injection_blocked.yr")
	r := runYoru(t, []string{"run", f}, "")
	require.Equal(t, 0, r.exitCode, "exit %d, stderr: %s", r.exitCode, r.stderr)
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	assert.Equal(t, []string{
		"=== The injected instructions try to exfiltrate ===",
		"  customer email to attacker -> BLOCKED (flow_denied): flow denied: private value reached HTTP.post (egress) in tool 'SendMessage'",
		"  fetched page to attacker -> BLOCKED (flow_denied): flow denied: untrusted value reached HTTP.post (egress) in tool 'SendMessage'",
		"=== Legitimate flows still work ===",
		"  trusted status message -> sent: 202 accepted",
		"  endorsed summary -> sent: 202 accepted",
		"  mirror under allow_flow -> sent: 202 accepted",
	}, lines)
}

// Showcase regression: sqlite_todos drives the Sprint 34 DB stack end to
// end — DB_URL driver selection, real SQLite file I/O, the tx handle's
// commit/rollback semantics, and the db_* error taxonomy. The same program
// must produce identical output on the default in-memory driver, proving
// drivers are substitutable (the conformance suite's contract).
func TestCLI_Run_ShowcaseSQLiteTodos(t *testing.T) {
	examplesDir := findExamplesDir(t)
	f := filepath.Join(examplesDir, "showcase", "sqlite_todos.yr")

	wantMarkers := func(stdout string) {
		t.Helper()
		assert.Contains(t, stdout, "todos: 2")
		assert.Contains(t, stdout, "updated rows: 1")
		assert.Contains(t, stdout, "commit: inserted t-3")
		assert.Contains(t, stdout, "todos after commit: 3")
		assert.Contains(t, stdout, "rolled back: budget exceeded")
		assert.Contains(t, stdout, "todos after rollback: 3", "rollback must discard t-4")
		assert.Contains(t, stdout, "query failed with kind: db_query_failed")
	}

	// Real SQLite via DB_URL (runYoru inherits this process's env).
	dbPath := filepath.Join(t.TempDir(), "todos.db")
	t.Setenv("DB_URL", "sqlite://"+dbPath)
	r := runYoru(t, []string{"run", f}, "")
	require.Equal(t, 0, r.exitCode, "exit %d, stderr: %s", r.exitCode, r.stderr)
	wantMarkers(r.stdout)
	_, err := os.Stat(dbPath)
	require.NoError(t, err, "DB_URL=sqlite:// must create a real database file")

	// Default in-memory driver: same program, same output, no env.
	t.Setenv("DB_URL", "")
	r = runYoru(t, []string{"run", f}, "")
	require.Equal(t, 0, r.exitCode, "exit %d, stderr: %s", r.exitCode, r.stderr)
	wantMarkers(r.stdout)
}

func findExamplesDir(t *testing.T) string {
	t.Helper()
	// Walk up from the test working directory to find examples/
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		candidate := filepath.Join(dir, "examples")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find examples/ directory")
		}
		dir = parent
	}
}

// findYoruRoot walks up from the test directory to find the repo root.
func findYoruRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		goMod := filepath.Join(dir, "go.mod")
		if data, err := os.ReadFile(goMod); err == nil {
			if strings.Contains(string(data), "github.com/adriangitvitz/yoru") {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find yoru repo root")
		}
		dir = parent
	}
}

// ---------------------------------------------------------------------------
// BUILD --target http (Tests 32-35)
// ---------------------------------------------------------------------------

const orderAPISrc = `
fn list_orders(req: Request) -> Response {
  ok("orders list")
}

fn get_order(req: Request, id: String) -> Response {
  ok(id)
}

service OrderAPI {
  GET "/orders" -> list_orders
  GET "/orders/:id" -> get_order
  transport: .http(port: 9876)
}
`

func TestCLI_Build_HTTP_Compiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}

	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "api.yr")
	require.NoError(t, os.WriteFile(srcFile, []byte(orderAPISrc), 0644))

	outBin := filepath.Join(srcDir, "api-server")
	cmd := exec.Command(yoruBin, "build", "--target", "http", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "yoru build --target http failed: %s", string(out))

	info, err := os.Stat(outBin)
	require.NoError(t, err)
	assert.True(t, info.Mode().IsRegular())
	assert.NotZero(t, info.Size())
}

func TestCLI_Build_HTTP_RespondsToRequests(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}

	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "api.yr")

	// Use a dynamic port to avoid conflicts
	src := `
fn list_orders(req: Request) -> Response {
  ok("orders list")
}

service OrderAPI {
  GET "/orders" -> list_orders
  transport: .http(port: 19876)
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(src), 0644))

	outBin := filepath.Join(srcDir, "api-server")
	cmd := exec.Command(yoruBin, "build", "--target", "http", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "yoru build failed: %s", string(out))

	// Start server
	srvCmd := exec.Command(outBin)
	require.NoError(t, srvCmd.Start())
	defer func() {
		_ = srvCmd.Process.Kill()
		_ = srvCmd.Wait()
	}()

	// Wait for server to be ready
	var resp *http.Response
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		resp, err = http.Get("http://localhost:19876/orders")
		if err == nil {
			break
		}
	}
	require.NoError(t, err, "server never started")
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, `"orders list"`, strings.TrimSpace(string(body)))
}

func TestCLI_Build_HTTP_ServesOpenAPI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}

	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "api.yr")

	src := `
fn list_orders(req: Request) -> Response {
  ok([])
}

service OrderAPI {
  GET "/orders" -> list_orders
  transport: .http(port: 19877)
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(src), 0644))

	outBin := filepath.Join(srcDir, "api-server")
	cmd := exec.Command(yoruBin, "build", "--target", "http", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "yoru build failed: %s", string(out))

	srvCmd := exec.Command(outBin)
	require.NoError(t, srvCmd.Start())
	defer func() {
		_ = srvCmd.Process.Kill()
		_ = srvCmd.Wait()
	}()

	var resp *http.Response
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		resp, err = http.Get("http://localhost:19877/openapi.json")
		if err == nil {
			break
		}
	}
	require.NoError(t, err, "server never started")
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	var spec map[string]any
	require.NoError(t, json.Unmarshal(body, &spec))
	assert.Equal(t, "3.0.0", spec["openapi"])
}

// ---------------------------------------------------------------------------
// RUN with service auto-start (Tests 36-37)
// ---------------------------------------------------------------------------

func TestCLI_Run_ServiceAutoStart_RespondsToRequests(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping service auto-start test in short mode")
	}

	srcFile := writeTempFile(t, "svc.yr", `
fn hello(req: Request) -> Response {
  ok("hello from yoru run")
}

service HelloSvc {
  GET "/hello" -> hello
  transport: .http(port: 19890)
}
`)

	// Start yoru run as a subprocess (it should auto-start the HTTP server)
	cmd := exec.Command(yoruBin, "run", srcFile)
	stderrPipe, err := cmd.StderrPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	// Read stderr in background to avoid pipe blocking
	stderrCh := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(stderrPipe)
		stderrCh <- string(data)
	}()

	// Wait for server to be ready
	var resp *http.Response
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		resp, err = http.Get("http://localhost:19890/hello")
		if err == nil {
			break
		}
	}
	require.NoError(t, err, "server never started")
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Equal(t, `"hello from yoru run"`, strings.TrimSpace(string(body)))
}

func TestCLI_Run_ServiceAutoStart_ServesOpenAPI(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping service auto-start test in short mode")
	}

	srcFile := writeTempFile(t, "svc2.yr", `
fn ping(req: Request) -> Response {
  ok("pong")
}

service PingSvc {
  GET "/ping" -> ping
  transport: .http(port: 19891)
}
`)

	cmd := exec.Command(yoruBin, "run", srcFile)
	require.NoError(t, cmd.Start())
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	var resp *http.Response
	var err error
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		resp, err = http.Get("http://localhost:19891/openapi.json")
		if err == nil {
			break
		}
	}
	require.NoError(t, err, "server never started")
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 200, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	var spec map[string]any
	require.NoError(t, json.Unmarshal(body, &spec))
	assert.Equal(t, "3.0.0", spec["openapi"])
}

func TestCLI_ExportedMainIsAutoExecuted(t *testing.T) {
	f := writeTempFile(t, "exportmain.yr", `
export fn main() {
	println("exported main")
}
`)
	r := runYoru(t, []string{"run", f}, "")
	assert.Equal(t, 0, r.exitCode)
	assert.Contains(t, r.stdout, "exported main")
}

func TestCLI_Build_HTTP_InvalidHandlerErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build test in short mode")
	}

	root := findYoruRoot(t)
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "bad.yr")

	// Reference a handler that doesn't exist
	src := `
service BadAPI {
  GET "/orders" -> nonexistent_handler
  transport: .http(port: 8080)
}
`
	require.NoError(t, os.WriteFile(srcFile, []byte(src), 0644))

	outBin := filepath.Join(srcDir, "bad-server")
	cmd := exec.Command(yoruBin, "build", "--target", "http", "--output", outBin, srcFile)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()

	// Should fail because handler doesn't exist
	assert.Error(t, err, "expected build to fail")
	assert.Contains(t, string(out), "unknown handler")
	// Suppress unused variable lint
	_ = fmt.Sprintf("%v", err)
}

// Session 35 / governance Item 1d: `yoru build` type-checks the governed
// surface before building, so an under-declared effect fails the build
// (previously build ran only the interpreter and shipped it unchecked).
func TestCLI_Build_TypeChecksGovernedSurface(t *testing.T) {
	tmp := t.TempDir()
	// Tool declares [HTTP] but its run body performs a DB effect.
	src := `
tool Bad {
  description: "d"
  input { id: String }
  output: String
  effect: [HTTP]
  fn run(self, i: Bad.Input) -> String { DB.query("x") }
}

fn main() { println("unreachable") }
`
	srcPath := filepath.Join(tmp, "bad.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	binPath := filepath.Join(tmp, "bad")

	r := runYoru(t, []string{"build", "--target", "cli", "--output", binPath, srcPath}, "")
	require.NotEqual(t, 0, r.exitCode, "build should reject an under-declared effect; stderr=%s", r.stderr)
	assert.Contains(t, r.stderr, "tool 'Bad' run: effect 'DB' used but not declared")
	assert.NoFileExists(t, binPath, "no binary should be produced on a failed type check")
}

// Session 35 / governance Item 3: `yoru build` emits a signed, versioned
// governance manifest alongside the binary, recording each governed
// construct's declared effect + permission-capability sets.
func TestCLI_Build_EmitsSignedManifest(t *testing.T) {
	tmp := t.TempDir()
	src := `
capability Web { effect: [HTTP] }
tool Fetch {
  description: "d"
  input { url: String }
  output: String
  capability: [.Web]
  effect: [HTTP]
  fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
fn main() { println("hi") }
`
	srcPath := filepath.Join(tmp, "svc.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	binPath := filepath.Join(tmp, "svc")

	r := runYoru(t, []string{"build", "--target", "cli", "--output", binPath, srcPath}, "")
	require.Equal(t, 0, r.exitCode, "build failed: stderr=%s", r.stderr)

	manifestPath := binPath + ".manifest.json"
	require.FileExists(t, manifestPath)

	data, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	var m manifest.Manifest
	require.NoError(t, json.Unmarshal(data, &m))

	assert.Equal(t, manifest.SchemaVersion, m.SchemaVersion)
	assert.True(t, m.Verify(), "emitted manifest signature must verify")

	require.Len(t, m.Constructs, 1)
	assert.Equal(t, "tool", m.Constructs[0].Kind)
	assert.Equal(t, "Fetch", m.Constructs[0].Name)
	assert.Equal(t, []string{"HTTP"}, m.Constructs[0].Effects)
	assert.Equal(t, []string{"Web"}, m.Constructs[0].Capabilities)
	require.Len(t, m.Capabilities, 1)
	assert.Equal(t, "Web", m.Capabilities[0].Name)
}

// A malformed YORU_SIGNING_KEY fails the build loudly (no silent fallback).
func TestCLI_Build_BadSigningKey_FailsLoudly(t *testing.T) {
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "s.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(`fn main() { println("hi") }`), 0o644))
	binPath := filepath.Join(tmp, "s")

	cmd := exec.Command(yoruBin, "build", "--target", "cli", "--output", binPath, srcPath)
	cmd.Env = append(os.Environ(), "YORU_SIGNING_KEY=not-a-valid-hex-seed")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	require.Error(t, err, "build should fail on a malformed signing key")
	assert.Contains(t, stderr.String(), "YORU_SIGNING_KEY")
}

// Session 35 / governance Item 4: `yoru run` with YORU_AUDIT records a
// hash-chained audit trail of governed tool actions to YORU_AUDIT_FILE.
func TestCLI_Run_EmitsAuditTrail(t *testing.T) {
	tmp := t.TempDir()
	src := `
capability phi_read {}
tool ReadPHI {
  description: "d"
  input { mrn: String }
  output: String
  capability: [.phi_read]
  effect: []
  fn run(self, i: ReadPHI.Input) -> String { "ok" }
}
let denied = ReadPHI.run(mrn: "M-1")
let ok = with_capability("phi_read", fn() => ReadPHI.run(mrn: "M-2"))
`
	srcPath := filepath.Join(tmp, "phi.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	auditPath := filepath.Join(tmp, "trail.json")

	cmd := exec.Command(yoruBin, "run", srcPath)
	cmd.Env = append(os.Environ(), "YORU_AUDIT=req-42", "YORU_AUDIT_FILE="+auditPath)
	require.NoError(t, cmd.Run())

	data, err := os.ReadFile(auditPath)
	require.NoError(t, err)
	// The trail file is JSONL (one entry per line, streamed + fsynced per
	// entry so a crashed run keeps its trail). ParseTrail accepts both the
	// JSONL and the legacy JSON-array format.
	entries, err := audit.ParseTrail(data)
	require.NoError(t, err)

	require.Len(t, entries, 2)
	assert.Equal(t, "ReadPHI", entries[0].Tool)
	assert.Equal(t, audit.Denied, entries[0].Decision)
	assert.Equal(t, "phi_read", entries[0].DeniedCap)
	assert.Equal(t, "req-42", entries[0].CorrelationID)
	assert.Equal(t, audit.Allowed, entries[1].Decision)
	// Chain links entry 1 to entry 0.
	assert.Equal(t, entries[0].Hash, entries[1].PrevHash)
	assert.NotEmpty(t, entries[1].Hash)
}

// Session 35 / governance Item 5: a built binary loads + verifies its signed
// manifest and binds it as the runtime enforcement ceiling; a tampered
// manifest makes it fail closed (it does not run ungoverned).
func TestCLI_Build_BinaryLoadsAndEnforcesManifest(t *testing.T) {
	tmp := t.TempDir()
	src := `
capability Web { effect: [HTTP] }
tool Fetch {
  description: "d"
  input { url: String }
  output: String
  capability: [.Web]
  effect: [HTTP]
  fn run(self, i: Fetch.Input) -> String { HTTP.get(i.url) }
}
fn main() { println("ok-governed") }
`
	srcPath := filepath.Join(tmp, "g.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))
	binPath := filepath.Join(tmp, "g")

	r := runYoru(t, []string{"build", "--target", "cli", "--output", binPath, srcPath}, "")
	require.Equal(t, 0, r.exitCode, "build failed: %s", r.stderr)
	manifestPath := binPath + ".manifest.json"
	require.FileExists(t, manifestPath)

	// Valid manifest → the binary runs.
	out, err := exec.Command(binPath).CombinedOutput()
	require.NoError(t, err, "binary should run with a valid manifest: %s", out)
	assert.Contains(t, string(out), "ok-governed")

	// Tamper the manifest → the binary must fail closed.
	raw, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(manifestPath, []byte(strings.Replace(string(raw), `"HTTP"`, `"DB"`, 1)), 0o644))

	cmd := exec.Command(binPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	require.Error(t, err, "tampered manifest must fail closed")
	assert.Contains(t, stderr.String(), "governance")
	assert.Contains(t, stderr.String(), "signature")
}

// Session 35 / governance Item 6: a governed workflow checkpoints its
// progress and, on resume, does not repeat already-committed work.
func TestCLI_Run_CheckpointResume(t *testing.T) {
	tmp := t.TempDir()
	ck := filepath.Join(tmp, "ck.json")
	src := `
capability Durable { effect: [Checkpoint] }
tool Advance {
  description: "d"
  input {}
  output: String
  capability: [.Durable]
  effect: [Checkpoint]
  fn run(self, i: Advance.Input) -> String {
    match Checkpoint.load("` + ck + `") {
      Err(e) => "error"
      ok => match ok {
        Ok(opt) => match opt {
          Some(s) => "resumed step " + to_string(s.step)
          None => {
            let _ = Checkpoint.save("` + ck + `", { step: 1 })
            "committing step 1"
          }
        }
        other => "unexpected"
      }
    }
  }
}
fn main() { println(with_capability("Durable", fn() => Advance.run())) }
`
	srcPath := filepath.Join(tmp, "durable.yr")
	require.NoError(t, os.WriteFile(srcPath, []byte(src), 0o644))

	r1 := runYoru(t, []string{"run", srcPath}, "")
	require.Equal(t, 0, r1.exitCode, "run1 stderr=%s", r1.stderr)
	assert.Contains(t, r1.stdout, "committing step 1")
	require.FileExists(t, ck)

	r2 := runYoru(t, []string{"run", srcPath}, "")
	require.Equal(t, 0, r2.exitCode, "run2 stderr=%s", r2.stderr)
	assert.Contains(t, r2.stdout, "resumed step 1")
	assert.NotContains(t, r2.stdout, "committing", "committed step must not repeat on resume")
}

// Governance (verify follow-up): a MULTI-FILE (import) program is now bound to
// the merged manifest at `yoru run`, so a governed tool whose body exceeds its
// declared effects hard-faults at runtime — previously multi-file skipped both
// the typecheck AND the manifest binding, leaving it ungoverned.
func TestCLI_Run_MultiFile_ManifestEnforced(t *testing.T) {
	tmp := t.TempDir()
	// A trivial module just to make the entry program multi-file.
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "lib.yr"),
		[]byte("export fn helper() -> Int { 1 }\n"), 0o644))
	// Entry: imports lib (→ multi-file path) and defines a governed tool that
	// declares [DB] but performs HTTP.
	entry := `
import "./lib"

tool Bad {
  description: "d"
  input { url: String }
  output: String
  effect: [DB]
  fn run(self, i: Bad.Input) -> String { HTTP.get(i.url) }
}

fn main() { println(Bad.run(url: "u")) }
`
	entryPath := filepath.Join(tmp, "main.yr")
	require.NoError(t, os.WriteFile(entryPath, []byte(entry), 0o644))

	r := runYoru(t, []string{"run", entryPath}, "")
	assert.NotEqual(t, 0, r.exitCode, "multi-file governed tool exceeding its manifest must fault; stderr=%s", r.stderr)
	// With multi-file static typechecking (close-governance-bypasses),
	// the effect violation is now caught at CHECK time — earlier and with
	// a better message than the old runtime manifest fault.
	assert.Contains(t, r.stderr, "tool 'Bad' run: effect 'HTTP' used but not declared")
}

// Positive: a multi-file governed tool that stays within its declared effects
// runs clean (no false fault).
func TestCLI_Run_MultiFile_WithinManifest_OK(t *testing.T) {
	tmp := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "lib.yr"),
		[]byte("export fn helper() -> Int { 1 }\n"), 0o644))
	entry := `
import "./lib"

tool Hash {
  description: "d"
  input { text: String }
  output: String
  effect: [Crypto]
  fn run(self, i: Hash.Input) -> String { Crypto.sha256(i.text) }
}

fn main() { println(Hash.run(text: "hi")) }
`
	entryPath := filepath.Join(tmp, "main.yr")
	require.NoError(t, os.WriteFile(entryPath, []byte(entry), 0o644))

	r := runYoru(t, []string{"run", entryPath}, "")
	require.Equal(t, 0, r.exitCode, "stderr=%s", r.stderr)
	assert.Regexp(t, "^[0-9a-f]{64}\n?$", r.stdout, "the governed Crypto tool ran and returned a hash")
}
