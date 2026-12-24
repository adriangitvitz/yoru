package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/service"
	"github.com/adriangitvitz/yoru/stdlib"
	"github.com/adriangitvitz/yoru/typechecker"
)

func writeAuditTrail(trail *audit.Trail) {
	if trail == nil || trail.Len() == 0 {
		return
	}
	data, err := json.MarshalIndent(trail.Entries(), "", "  ")
	if err != nil {
		return
	}
	if path := os.Getenv("YORU_AUDIT_FILE"); path != "" {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "error writing audit trail: %s\n", err)
		}
		return
	}
	fmt.Fprintf(os.Stderr, "=== governance audit trail (%d entries, chain %s) ===\n%s\n",
		trail.Len(), auditChainStatus(trail), data)
}

func auditChainStatus(trail *audit.Trail) string {
	if trail.Verify() {
		return "intact"
	}
	return "BROKEN"
}

func reportRuntimePanic(filename, src string, interp *interpreter.Interpreter, r any) {
	if interp == nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", filename, r)
		return
	}
	line, col, ok := interp.LastPosition()
	if !ok || line <= 0 {
		fmt.Fprintf(os.Stderr, "%s: %v\n", filename, r)
		return
	}

	fmt.Fprintf(os.Stderr, "%s:%d:%d: %v\n", filename, line, col, r)

	lines := strings.Split(src, "\n")
	if line > len(lines) {
		return
	}
	const gutter = "    "
	if line-1 >= 1 {
		fmt.Fprintf(os.Stderr, "%s%d | %s\n", gutter, line-1, lines[line-2])
	}
	fmt.Fprintf(os.Stderr, "  > %d | %s\n", line, lines[line-1])
}

func installLLMClient(interp *interpreter.Interpreter) (exitCode int) {
	if v := os.Getenv("YORU_LLM_DEBUG"); v != "" {
		sink, err := agent.WireDumpSinkFromEnv(v)
		if err != nil {
			fmt.Fprintf(os.Stderr, "yoru: YORU_LLM_DEBUG: %s\n", err)
			return 1
		}
		agent.SetWireDumpSink(sink)
	}
	if os.Getenv("OPENROUTER_API_KEY") != "" {
		interp.SetLLMClient(agent.NewOpenRouterClient())
		return 0
	}
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		interp.SetLLMClient(agent.NewAnthropicClient())
		return 0
	}
	return 0
}

func runCmd(filename string, scriptArgs []string) (exitCode int) {
	data, err := os.ReadFile(filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", filename, err)
		return 1
	}
	src := string(data)

	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		for _, e := range p.Errors() {
			fmt.Fprintf(os.Stderr, "%s: parse error: %s\n", filename, e)
		}
		return 2
	}

	if errs := typecheckProgram(filename, prog); len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		return 2
	}

	var interp *interpreter.Interpreter
	defer func() {
		if r := recover(); r != nil {
			reportRuntimePanic(filename, src, interp, r)
			exitCode = 3
		}
	}()

	interp = interpreter.NewInterpreter()
	stdlib.InstallAll(interp, os.Stderr)
	if code := installLLMClient(interp); code != 0 {
		return code
	}
	interp.SetScriptArgs(scriptArgs)

	if v := os.Getenv("YORU_AUDIT"); v != "" {
		corr := v
		if corr == "1" || corr == "true" {
			corr = "cli"
		}
		trail := audit.New(corr)
		if path := os.Getenv("YORU_AUDIT_FILE"); path != "" {
			t, f, err := audit.OpenFile(path, corr)
			if err != nil {
				fmt.Fprintf(os.Stderr, "yoru: YORU_AUDIT_FILE: %s\n", err)
				return 1
			}
			trail = t
			defer func() {
				_ = f.Sync()
				_ = f.Close()
			}()
		} else {
			defer writeAuditTrail(trail)
		}
		interp.SetAuditTrail(trail)
	}

	closeJournal, jerr := interp.JournalFromEnv()
	if jerr != nil {
		fmt.Fprintf(os.Stderr, "yoru: %s\n", jerr)
		return 1
	}
	defer closeJournal()

	if code := loadProgram(interp, filename, prog); code != 0 {
		return code
	}

	interp.StartTriggers()
	defer interp.StopTriggers()

	if hasFnMain(prog) {
		mainL := lexer.New("main()")
		mainP := parser.New(mainL)
		mainProg := mainP.ParseProgram()
		_, _ = interp.EvalProgram(mainProg)
	}

	if code := serveAll(filename, interp); code != 0 {
		return code
	}

	return 0
}

func hasFnMain(prog *parser.Program) bool {
	for _, stmt := range prog.Statements {
		if fn, ok := stmt.(*parser.FnDecl); ok && fn.Name == "main" {
			return true
		}
		if es, ok := stmt.(*parser.ExportStatement); ok {
			if fn, ok := es.Inner.(*parser.FnDecl); ok && fn.Name == "main" {
				return true
			}
		}
	}
	return false
}

func hasImports(prog *parser.Program) bool {
	for _, stmt := range prog.Statements {
		if _, ok := stmt.(*parser.ImportStatement); ok {
			return true
		}
	}
	return false
}

func absPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

type osFileReader struct{}

func (r *osFileReader) ReadFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (r *osFileReader) ListDir(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}

func (r *osFileReader) IsDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func typecheckProgram(filename string, prog *parser.Program) []string {
	var res *typechecker.CheckResult
	if hasImports(prog) {
		interp0 := interpreter.NewInterpreter()
		interp0.SetFileReader(&osFileReader{})
		interp0.SetBaseDir(filepath.Dir(absPath(filename)))
		programs, cerr := interp0.CollectImportASTs(prog)
		if cerr != nil {
			return []string{fmt.Sprintf("%s: import error: %s", filename, cerr)}
		}
		res = typechecker.CheckMultiFile(programs)
	} else {
		res = typechecker.NewChecker().Check(prog)
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(os.Stderr, "%s: warning: %s\n", filename, w)
	}
	out := make([]string, len(res.Errors))
	for i, e := range res.Errors {
		out[i] = fmt.Sprintf("%s: type error: %s", filename, strings.TrimPrefix(e, "parse error: "))
	}
	return out
}

func loadProgram(interp *interpreter.Interpreter, filename string, prog *parser.Program) int {
	if hasImports(prog) {
		interp0 := interpreter.NewInterpreter()
		interp0.SetFileReader(&osFileReader{})
		interp0.SetBaseDir(filepath.Dir(absPath(filename)))
		programs, merr := interp0.CollectImportASTs(prog)
		if merr != nil {
			fmt.Fprintf(os.Stderr, "%s: import error: %s\n", filename, merr)
			return 2
		}
		interp.BindManifest(manifest.FromPrograms(programs))
	} else {
		interp.BindManifest(manifest.FromProgram(prog))
	}

	interp.SetBaseDir(filepath.Dir(absPath(filename)))
	interp.SetFileReader(&osFileReader{})

	if hasImports(prog) {
		if err := interp.ProcessImports(prog); err != nil {
			fmt.Fprintf(os.Stderr, "%s: import error: %s\n", filename, err)
			return 2
		}
	}

	_, _ = interp.EvalProgram(prog)
	return 0
}

func serveAll(filename string, interp *interpreter.Interpreter) int {
	decls := interp.GetServiceDecls()
	names := make([]string, 0, len(decls))
	for name := range decls {
		names = append(names, name)
	}
	sort.Strings(names)
	servers := make([]*service.Server, 0, len(names))
	ports := map[string]string{}
	for _, name := range names {
		decl := decls[name]
		addr := fmt.Sprintf("%s:%d", decl.Host, decl.Port)
		if other, clash := ports[addr]; clash {
			fmt.Fprintf(os.Stderr, "%s: service error: services '%s' and '%s' both listen on %s\n", filename, other, name, addr)
			return 3
		}
		ports[addr] = name
		srv, err := service.NewServer(service.ServiceConfig{Decl: decl, Interp: interp})
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: service error: %s\n", filename, err)
			return 3
		}
		servers = append(servers, srv)
	}
	if len(servers) == 0 {
		return 0
	}
	errs := make(chan error, len(servers))
	for i, srv := range servers {
		fmt.Fprintf(os.Stderr, "HTTP server listening on :%d\n", decls[names[i]].Port)
		go func(s *service.Server) { errs <- s.ListenAndServe() }(srv)
	}
	err := <-errs
	fmt.Fprintf(os.Stderr, "%s: server error: %s\n", filename, err)
	return 3
}
