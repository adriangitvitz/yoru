package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"

	"crypto/ed25519"
	"encoding/hex"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/typechecker"
)

func buildCmd(args []string) int {
	var target, output, sourceFile string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--target":
			if i+1 < len(args) {
				i++
				target = args[i]
			}
		case "--output", "-o":
			if i+1 < len(args) {
				i++
				output = args[i]
			}
		default:
			if strings.HasPrefix(args[i], "-") {
				fmt.Fprintf(os.Stderr, "yoru build: unknown flag %s\n", args[i])
				fmt.Fprintln(os.Stderr, "usage: yoru build --target <mcp|http|cli> [--output <path>] <source.yr>")
				return 1
			}
			sourceFile = args[i]
		}
	}

	if target != "mcp" && target != "http" && target != "cli" {
		fmt.Fprintln(os.Stderr, "usage: yoru build --target <mcp|http|cli> [--output <path>] <source.yr>")
		return 1
	}

	if sourceFile == "" {
		fmt.Fprintln(os.Stderr, "usage: yoru build --target <mcp|http|cli> [--output <path>] <source.yr>")
		return 1
	}

	data, err := os.ReadFile(sourceFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error reading %s: %s\n", sourceFile, err)
		return 1
	}
	src := string(data)

	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		for _, e := range p.Errors() {
			fmt.Fprintf(os.Stderr, "%s: parse error: %s\n", sourceFile, e)
		}
		return 2
	}

if hasImports(prog) {
	interp0 := interpreter.NewInterpreter()
	interp0.SetFileReader(&osFileReader{})
	interp0.SetBaseDir(filepath.Dir(absPath(sourceFile)))
	programs, cerr := interp0.CollectImportASTs(prog)
	if cerr != nil {
		fmt.Fprintf(os.Stderr, "%s: import error: %s\n", sourceFile, cerr)
		return 2
	}
	res := typechecker.CheckMultiFile(programs)
	if len(res.Errors) > 0 {
		for _, e := range res.Errors {
			msg := strings.TrimPrefix(e, "parse error: ")
			fmt.Fprintf(os.Stderr, "%s: type error: %s\n", sourceFile, msg)
		}
		return 2
	}
} else {
	c := typechecker.NewChecker()
	res := c.Check(prog)
	if len(res.Errors) > 0 {
		for _, e := range res.Errors {
			msg := strings.TrimPrefix(e, "parse error: ")
			fmt.Fprintf(os.Stderr, "%s: type error: %s\n", sourceFile, msg)
		}
		return 2
	}
}

	interp := interpreter.NewInterpreter()
	err = interp.LoadDeclarations(prog)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", sourceFile, err)
		return 2
	}
	mcpPins, err := interpreter.PinnedImports(prog, filepath.Join(filepath.Dir(absPath(sourceFile)), "yoru.mcp.lock"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %s (run yoru mcp lock %s)\n", err, sourceFile)
		return 2
	}

	var signingKey ed25519.PrivateKey
	var trustAnchor string
	if !hasImports(prog) {
		var err error
		if seed := os.Getenv("YORU_SIGNING_KEY"); seed != "" {
			if signingKey, err = manifest.KeyFromSeedHex(seed); err != nil {
				fmt.Fprintf(os.Stderr, "error: YORU_SIGNING_KEY %s\n", err)
				return 2
			}
		} else if signingKey, err = manifest.NewEphemeralKey(); err != nil {
			fmt.Fprintf(os.Stderr, "error: generating signing key: %s\n", err)
			return 2
		}
		trustAnchor = hex.EncodeToString(signingKey.Public().(ed25519.PublicKey))
	}

	var rc int
	switch target {
	case "mcp":
		rc = buildMCP(interp, src, sourceFile, output)
	case "http":
		rc = buildHTTP(interp, src, sourceFile, output)
	case "cli":
		rc = buildCLI(src, sourceFile, output, trustAnchor)
	default:
		return 1
	}
	if rc != 0 {
		return rc
	}

	if !hasImports(prog) {
		if mrc := emitManifest(prog, mcpPins, sourceFile, output, signingKey); mrc != 0 {
			return mrc
		}
	}
	return 0
}

func emitManifest(prog *parser.Program, mcpPins map[string]map[string]string, sourceFile, output string, key ed25519.PrivateKey) int {
	if output == "" {
		base := filepath.Base(sourceFile)
		output = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if !filepath.IsAbs(output) {
		cwd, _ := os.Getwd()
		output = filepath.Join(cwd, output)
	}

	m := manifest.FromProgram(prog)
	m.MCPPins = mcpPins
	if err := m.Sign(key); err != nil {
		fmt.Fprintf(os.Stderr, "error: signing manifest: %s\n", err)
		return 2
	}

	data, err := m.Marshal()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: encoding manifest: %s\n", err)
		return 2
	}
	path := output + ".manifest.json"
	if err := os.WriteFile(path, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error writing manifest: %s\n", err)
		return 2
	}
	fmt.Fprintf(os.Stderr, "Wrote governance manifest: %s\n", path)
	return 0
}

func buildCLI(src, sourceFile, output, trustAnchor string) int {
	if output == "" {
		base := filepath.Base(sourceFile)
		ext := filepath.Ext(base)
		output = strings.TrimSuffix(base, ext)
	}
	templateData := struct {
		Source      string
		TrustAnchor string
	}{
		Source:      escapeBackticks(src),
		TrustAnchor: trustAnchor,
	}
	return generateAndBuild(cliMainTemplate, templateData, "yoru-cli-build-*", output, "CLI binary")
}

func buildMCP(interp *interpreter.Interpreter, src, sourceFile, output string) int {
	mcpDecls := interp.GetMCPDecls()
	if len(mcpDecls) == 0 {
		fmt.Fprintln(os.Stderr, "error: no mcp declaration found in source")
		return 2
	}
	if len(mcpDecls) > 1 {
		fmt.Fprintln(os.Stderr, "error: multiple mcp declarations found; exactly one expected")
		return 2
	}

	var mcpDecl *parser.MCPDecl
	for _, d := range mcpDecls {
		mcpDecl = d
		break
	}

	if output == "" {
		base := filepath.Base(sourceFile)
		ext := filepath.Ext(base)
		output = strings.TrimSuffix(base, ext)
	}

	type notifTmpl struct {
		Name   string
		Params []notifParamTmpl
	}
	notifs := make([]notifTmpl, 0, len(mcpDecl.Notifications))
	for _, n := range mcpDecl.Notifications {
		nt := notifTmpl{Name: n.Name}
		for _, p := range n.Params {
			nt.Params = append(nt.Params, notifParamTmpl{Name: p.Name, Type: p.TypeExpr})
		}
		notifs = append(notifs, nt)
	}

	templateData := struct {
		Source        string
		ServerName    string
		Version       string
		Tools         []string
		Notifications []notifTmpl
		Transport     string
		Port          int
		APIKey        bool
	}{
		Source:        escapeBackticks(src),
		ServerName:    mcpDecl.ServerName,
		Version:       mcpDecl.Version,
		Tools:         mcpDecl.Tools,
		Notifications: notifs,
		Transport:     mcpDecl.Transport,
		Port:          mcpDecl.Port,
		APIKey:        mcpDecl.Auth == "api_key",
	}

	return generateAndBuild(mcpMainTemplate, templateData, "yoru-mcp-build-*", output, "MCP server")
}

type notifParamTmpl struct {
	Name string
	Type string
}

func buildHTTP(interp *interpreter.Interpreter, src, sourceFile, output string) int {
	serviceDecls := interp.GetServiceDecls()
	if len(serviceDecls) == 0 {
		fmt.Fprintln(os.Stderr, "error: no service declaration found in source")
		return 2
	}
	if len(serviceDecls) > 1 {
		fmt.Fprintln(os.Stderr, "error: multiple service declarations found; exactly one expected")
		return 2
	}

	var serviceDecl *parser.ServiceDecl
	for _, d := range serviceDecls {
		serviceDecl = d
		break
	}

	env := interp.Env()
	for _, route := range serviceDecl.Routes {
		if _, ok := env.Get(route.Handler); !ok {
			fmt.Fprintf(os.Stderr, "error: service '%s' references unknown handler '%s'\n", serviceDecl.Name, route.Handler)
			return 2
		}
	}

	if output == "" {
		base := filepath.Base(sourceFile)
		ext := filepath.Ext(base)
		output = strings.TrimSuffix(base, ext)
	}

	templateData := struct {
		Source string
		Port   int
	}{
		Source: escapeBackticks(src),
		Port:   serviceDecl.Port,
	}

	return generateAndBuild(httpMainTemplate, templateData, "yoru-http-build-*", output, "HTTP server")
}

func escapeBackticks(s string) string {
	if !strings.Contains(s, "`") {
		return s
	}
	return strings.ReplaceAll(s, "`", "`+\"`\"+`")
}

func generateAndBuild(tmplStr string, data any, tmpPrefix, output, label string) int {
	tmplStr = tmplStr + auditTemplateSnippet
	yoruModPath := findYoruModPath()
	if yoruModPath == "" {
		fmt.Fprintln(os.Stderr, "error: cannot locate yoru module root")
		fmt.Fprintln(os.Stderr, "hint: set YORU_MOD_PATH=/path/to/yoru-source-checkout")
		return 1
	}

	tmpDir, err := os.MkdirTemp("", tmpPrefix)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error creating temp dir: %s\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	goModContent := fmt.Sprintf(`module yoru-generated-server

go 1.25.1

require github.com/adriangitvitz/yoru v0.0.0

replace github.com/adriangitvitz/yoru => %s
`, yoruModPath)

	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(goModContent), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "error writing go.mod: %s\n", err)
		return 1
	}

	tmpl, err := template.New("main").Parse(tmplStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error parsing template: %s\n", err)
		return 1
	}

	mainFile, err := os.Create(filepath.Join(tmpDir, "main.go"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error creating main.go: %s\n", err)
		return 1
	}

	if err := tmpl.Execute(mainFile, data); err != nil {
		_ = mainFile.Close()
		fmt.Fprintf(os.Stderr, "error generating main.go: %s\n", err)
		return 1
	}
	_ = mainFile.Close()

	if !filepath.IsAbs(output) {
		cwd, _ := os.Getwd()
		output = filepath.Join(cwd, output)
	}

	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = tmpDir
	tidy.Stderr = os.Stderr
	if err := tidy.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "go mod tidy failed: %s\n", err)
		return 1
	}

	cmd := exec.Command("go", "build", "-o", output, ".")
	cmd.Dir = tmpDir
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "go build failed: %s\n", err)
		return 1
	}

	fmt.Fprintf(os.Stderr, "Built %s: %s\n", label, output)
	return 0
}

func findYoruModPath() string {
	if env := strings.TrimSpace(os.Getenv("YORU_MOD_PATH")); env != "" {
		if isYoruModRoot(env) {
			return env
		}
	}

	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		for range 5 {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				return dir
			}
			dir = filepath.Dir(dir)
		}
	}

	gopath := os.Getenv("GOPATH")
	if gopath == "" {
		gopath = filepath.Join(homeDir(), "go")
	}
	modPath := filepath.Join(gopath, "src", "github.com", "adriangitvitz", "yoru")
	if _, err := os.Stat(filepath.Join(modPath, "go.mod")); err == nil {
		return modPath
	}

	cwd, _ := os.Getwd()
	dir := cwd
	for range 10 {
		goMod := filepath.Join(dir, "go.mod")
		if _, err := os.Stat(goMod); err == nil {
			data, err := os.ReadFile(goMod)
			if err == nil && strings.Contains(string(data), "github.com/adriangitvitz/yoru") {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return ""
}

func isYoruModRoot(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "github.com/adriangitvitz/yoru")
}

func homeDir() string {
	if runtime.GOOS == "windows" {
		return os.Getenv("USERPROFILE")
	}
	return os.Getenv("HOME")
}

const mcpMainTemplate = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	{{if eq .Transport "http"}}"net/http"{{end}}

	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/mcp"
	"github.com/adriangitvitz/yoru/stdlib"
	"github.com/adriangitvitz/yoru/tool"
)

const yoruSource = ` + "`" + `{{.Source}}` + "`" + `

func main() {
	interp := interpreter.NewInterpreter()
	stdlib.InstallAll(interp, os.Stderr)

	trail, trailCleanup := setupAuditTrail(interp, "mcp")
	closeJournal, jerr := interp.JournalFromEnv()
	if jerr != nil {
		fmt.Fprintf(os.Stderr, "yoru: %%s\n", jerr)
		os.Exit(1)
	}
	defer closeJournal()
	defer trailCleanup()
	if trail != nil {
		interp.SetAuditTrail(trail)
	}

	_, err := interp.EvalSourceInto(yoruSource)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	var _ = json.RawMessage(nil)

	registry := tool.NewRegistry()
	{{range .Tools}}
	{
		name := "{{.}}"
		schema := interp.GetToolSchema(name)
		if schema != nil {
			registry.Register(schema, func(args json.RawMessage) (string, error) {
				out, _, err := interp.InvokeToolJSONLabelled(name, args, interpreter.LabelUntrusted)
				return out, err
			})
		}
	}
	{{end}}

	notifs := []mcp.MCPNotificationDef{
		{{range .Notifications}}
		{Name: "{{.Name}}", Params: []mcp.MCPNotificationParam{
			{{range .Params}}{Name: "{{.Name}}", Type: "{{.Type}}"},
			{{end}}
		}},
		{{end}}
	}

	server := mcp.NewServer(mcp.ServerConfig{
		Name:          "{{.ServerName}}",
		Version:       "{{.Version}}",
		Tools:         registry,
		Notifications: notifs,
	})

	interp.SetMCPPublisher(server.Publisher())
	interp.StartTriggers()
	defer interp.StopTriggers()

	{{if eq .Transport "http"}}
	apiKey := ""
	{{if .APIKey}}
	apiKey = os.Getenv("YORU_MCP_API_KEY")
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "yoru: auth .api_key needs the YORU_MCP_API_KEY environment variable")
		os.Exit(1)
	}
	{{end}}
	fmt.Fprintln(os.Stderr, "MCP server listening on :{{.Port}}")
	if err := http.ListenAndServe(":{{.Port}}", server.HTTPHandler(apiKey)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	{{else}}
	if err := server.ServeStdio(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	{{end}}
}
`

const httpMainTemplate = `package main

import (
	"fmt"
	"os"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/service"
	"github.com/adriangitvitz/yoru/stdlib"
	yoruLexer "github.com/adriangitvitz/yoru/lexer"
)

const yoruSource = ` + "`" + `{{.Source}}` + "`" + `

func main() {
	l := yoruLexer.New(yoruSource)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		for _, e := range p.Errors() {
			fmt.Fprintf(os.Stderr, "parse error: %s\n", e)
		}
		os.Exit(1)
	}

	interp := interpreter.NewInterpreter()
	stdlib.InstallAll(interp, os.Stderr)

	trail, trailCleanup := setupAuditTrail(interp, "http")
	closeJournal, jerr := interp.JournalFromEnv()
	if jerr != nil {
		fmt.Fprintf(os.Stderr, "yoru: %%s\n", jerr)
		os.Exit(1)
	}
	defer closeJournal()
	defer trailCleanup()
	if trail != nil {
		interp.SetAuditTrail(trail)
	}

	_, err := interp.EvalProgram(prog)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	serviceDecls := interp.GetServiceDecls()
	if len(serviceDecls) == 0 {
		fmt.Fprintln(os.Stderr, "error: no service declaration found")
		os.Exit(1)
	}

	var decl *parser.ServiceDecl
	for _, d := range serviceDecls {
		decl = d
		break
	}

	srv, err := service.NewServer(service.ServiceConfig{
		Decl:   decl,
		Interp: interp,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "HTTP server listening on :%d\n", {{.Port}})
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`

const cliMainTemplate = `package main

import (
	"fmt"
	"os"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/stdlib"
	yoruLexer "github.com/adriangitvitz/yoru/lexer"
)

const yoruSource = ` + "`" + `{{.Source}}` + "`" + `
const yoruTrustAnchor = "{{.TrustAnchor}}"

func main() {
	l := yoruLexer.New(yoruSource)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		for _, e := range p.Errors() {
			fmt.Fprintf(os.Stderr, "parse error: %s\n", e)
		}
		os.Exit(1)
	}

	interp := interpreter.NewInterpreter()
	stdlib.InstallAll(interp, os.Stderr)

	trail, trailCleanup := setupAuditTrail(interp, "cli")
	closeJournal, jerr := interp.JournalFromEnv()
	if jerr != nil {
		fmt.Fprintf(os.Stderr, "yoru: %%s\n", jerr)
		os.Exit(1)
	}
	defer closeJournal()
	defer trailCleanup()
	if trail != nil {
		interp.SetAuditTrail(trail)
	}

	if v := os.Getenv("YORU_LLM_DEBUG"); v != "" {
		sink, sinkErr := agent.WireDumpSinkFromEnv(v)
		if sinkErr != nil {
			fmt.Fprintf(os.Stderr, "YORU_LLM_DEBUG: %s\n", sinkErr)
			os.Exit(1)
		}
		agent.SetWireDumpSink(sink)
	}
	if os.Getenv("OPENROUTER_API_KEY") != "" {
		interp.SetLLMClient(agent.NewOpenRouterClient())
	} else if os.Getenv("ANTHROPIC_API_KEY") != "" {
		interp.SetLLMClient(agent.NewAnthropicClient())
	}

	interp.SetScriptArgs(os.Args[1:])

	exe, exeErr := os.Executable()
	if exeErr != nil {
		fmt.Fprintf(os.Stderr, "governance: cannot locate executable: %s\n", exeErr)
		os.Exit(4)
	}
	gm, gmErr := manifest.LoadAndVerify(exe+".manifest.json", yoruTrustAnchor)
	if gmErr != nil {
		fmt.Fprintf(os.Stderr, "governance: %s\n", gmErr)
		os.Exit(4)
	}
	interp.BindManifest(gm)

	_, err := interp.EvalProgram(prog)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	for _, stmt := range prog.Statements {
		fn, ok := stmt.(*parser.FnDecl)
		if !ok || fn.Name != "main" {
			continue
		}
		mainL := yoruLexer.New("main()")
		mainP := parser.New(mainL)
		mainProg := mainP.ParseProgram()
		_, _ = interp.EvalProgram(mainProg)
		return
	}
}
`
