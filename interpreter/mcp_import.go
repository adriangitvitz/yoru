package interpreter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/flow"
	"github.com/adriangitvitz/yoru/mcp"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/tool"
)

type importConn struct {
	client *mcp.Client
	defs   map[string]mcp.ToolDefinition
	fail   Value
}

type mcpImports struct {
	mu         sync.Mutex
	decls      map[string]*parser.MCPImportDecl
	conns      map[string]*importConn
	lockDir    string
	signedPins map[string]map[string]string
	dial       func(*parser.MCPImportDecl) (*mcp.Client, error)
}

func (interp *Interpreter) SetMCPDialer(dial func(*parser.MCPImportDecl) (*mcp.Client, error)) {
	interp.imports().dial = dial
}

func (interp *Interpreter) imports() *mcpImports {
	if interp.mcpImports == nil {
		interp.mcpImports = &mcpImports{decls: map[string]*parser.MCPImportDecl{}, conns: map[string]*importConn{}}
	}
	return interp.mcpImports
}

func llmToolName(name string) string { return strings.Replace(name, ".", "__", 1) }

func (interp *Interpreter) registerMCPImport(decl *parser.MCPImportDecl) {
	im := interp.imports()
	if im.lockDir == "" {
		im.lockDir = interp.baseDir
	}
	im.decls[decl.Name] = decl
	for _, t := range decl.Tools {
		q := decl.Name + "." + t.Name
		interp.toolDecls[q] = &parser.ToolDecl{
			Name: q, Effects: t.Effects, EffectsDeclared: true,
			ImportedFrom: decl.Name, RemoteName: t.Name, Returns: t.Returns, ImportSink: t.Sink,
		}
	}
}

func (interp *Interpreter) ensureImport(name string) (*importConn, Value) {
	im := interp.imports()
	im.mu.Lock()
	defer im.mu.Unlock()
	if c, ok := im.conns[name]; ok {
		return c, c.fail
	}
	c := &importConn{}
	im.conns[name] = c
	dial := im.dial
	if dial == nil {
		dial = interp.dialImport
	}
	c.fail = im.connect(im.decls[name], c, dial)
	return c, c.fail
}

func (interp *Interpreter) dialImport(decl *parser.MCPImportDecl) (*mcp.Client, error) {
	if decl.URL == "" {
		return dialStdio(decl)
	}
	bearer := ""
	if decl.Auth != nil {
		v := interp.evalExpression(decl.Auth)
		if ev, ok := v.(*EnumVal); ok && ev.TypeName == "Result" {
			if ev.Variant != "Ok" {
				return nil, fmt.Errorf("auth: %s", errMessage(ev))
			}
			v = ev.Fields["value"]
		}
		switch tok := v.(type) {
		case *SecretVal:
			bearer = tok.V
		case *TokenVal:
			bearer = tok.V
		default:
			return nil, fmt.Errorf("auth: expected Token or Secret, got %s", v.Type())
		}
	}
	return mcp.NewHTTPClient(decl.URL, bearer, &http.Client{Timeout: 60 * time.Second}), nil
}

func errMessage(ev *EnumVal) string {
	if obj, ok := ev.Fields["error"].(*ObjectVal); ok {
		if m, ok := obj.Fields["message"].(*StringVal); ok {
			return m.V
		}
	}
	return ev.Inspect()
}

func (im *mcpImports) connect(decl *parser.MCPImportDecl, c *importConn, dial func(*parser.MCPImportDecl) (*mcp.Client, error)) Value {
	failed := func(msg string) Value {
		return makeErrResult("mcp_import_failed", "mcp_import '"+decl.Name+"': "+msg)
	}
	client, err := dial(decl)
	if err != nil {
		return failed(err.Error())
	}
	byName, err := listDefs(client)
	if err != nil {
		return failed(err.Error())
	}
	pinSet := im.signedPins
	if pinSet == nil {
		pinSet = loadPins(filepath.Join(im.lockDir, "yoru.mcp.lock"))
	}
	pins := pinSet[decl.Name]
	for _, t := range decl.Tools {
		q := decl.Name + "." + t.Name
		def, ok := byName[t.Name]
		if !ok {
			return makeErrResult("mcp_tool_missing", q)
		}
		pin, pinned := pins[t.Name]
		if !pinned {
			return makeErrResult("mcp_tool_unpinned", q+" has no pin in yoru.mcp.lock (run yoru mcp lock)")
		}
		if mcp.PinHash(def) != pin {
			return makeErrResult("mcp_tool_pin_mismatch", q+" description changed since lock")
		}
	}
	c.client = client
	c.defs = byName
	return nil
}

func dialStdio(decl *parser.MCPImportDecl) (*mcp.Client, error) {
	home, err := os.MkdirTemp("", "yoru-mcp-home-")
	if err != nil {
		return nil, err
	}
	return mcp.StartStdioClient(decl.Command, sandboxEnv(home, nil))
}

type LockedTool struct {
	SHA256      string `json:"sha256"`
	Description string `json:"description"`
}

type LockFile map[string]map[string]LockedTool

func ReadLock(path string) LockFile {
	lock := LockFile{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return lock
	}
	_ = json.Unmarshal(raw, &lock)
	return lock
}

func loadPins(path string) map[string]map[string]string {
	pins := map[string]map[string]string{}
	for server, tools := range ReadLock(path) {
		pins[server] = map[string]string{}
		for name, t := range tools {
			pins[server][name] = t.SHA256
		}
	}
	return pins
}

func (interp *Interpreter) importedSchema(name string, decl *parser.ToolDecl) *tool.ToolSchema {
	c, fail := interp.ensureImport(decl.ImportedFrom)
	if fail != nil {
		return nil
	}
	def := c.defs[decl.RemoteName]
	var in tool.InputSchema
	raw, _ := json.Marshal(def.InputSchema)
	_ = json.Unmarshal(raw, &in)
	if in.Type == "" {
		in.Type = "object"
	}
	return &tool.ToolSchema{Name: llmToolName(name), Description: def.Description, InputSchema: in}
}

func (interp *Interpreter) importFailureFor(decl *parser.AgentDecl) Value {
	for _, t := range decl.Tools {
		td, ok := interp.toolDecls[t]
		if !ok || td.ImportedFrom == "" {
			continue
		}
		if _, fail := interp.ensureImport(td.ImportedFrom); fail != nil {
			return fail
		}
	}
	return nil
}

func (interp *Interpreter) invokeImported(name string, decl *parser.ToolDecl, args json.RawMessage, in Label) (string, Label, error) {
	argVal := withLabels(&StringVal{V: string(args)}, in)
	if denial := interp.checkToolCapability(name, decl, in); denial != nil {
		return denial.Inspect(), 0, nil
	}
	interp.metricCounterInc("yoru_agent_tool_calls_total", "tool", name)
	defer interp.enterToolFrame(name, decl)()
	for _, e := range decl.Effects {
		interp.enforceEffectAllowed(e)
	}
	sink := flow.Egress
	if decl.ImportSink == "write" {
		sink = flow.Write
	}
	if denial := interp.checkSink(decl.ImportedFrom, decl.RemoteName, sink, []Value{argVal}); denial != nil {
		return denial.Inspect(), 0, nil
	}
	c, fail := interp.ensureImport(decl.ImportedFrom)
	if fail != nil {
		return fail.Inspect(), 0, nil
	}
	res, err := interp.journaledEffect(decl.ImportedFrom, decl.RemoteName, []Value{argVal}, func() (Value, error) {
		out, err := c.client.CallTool(decl.RemoteName, args)
		if err != nil {
			return nil, err
		}
		var text strings.Builder
		for _, block := range out.Content {
			text.WriteString(block.Text)
		}
		if out.IsError {
			return makeErrResult("mcp_tool_error", text.String()), nil
		}
		return &StringVal{V: text.String()}, nil
	})
	if err != nil {
		return "", 0, err
	}
	labels := LabelUntrusted
	for _, l := range decl.Returns {
		if l == "private" {
			labels |= LabelPrivate
		}
	}
	res = deepLabel(res, labels)
	return res.Inspect(), labelsOf(res), nil
}

func mcpImportDecls(prog *parser.Program) []*parser.MCPImportDecl {
	var decls []*parser.MCPImportDecl
	for _, stmt := range prog.Statements {
		if d, ok := stmt.(*parser.MCPImportDecl); ok {
			decls = append(decls, d)
		}
	}
	return decls
}

func (interp *Interpreter) FetchMCPImports(prog *parser.Program) (LockFile, error) {
	lock := LockFile{}
	for _, decl := range mcpImportDecls(prog) {
		client, err := interp.dialImport(decl)
		if err != nil {
			return nil, fmt.Errorf("mcp_import '%s': %w", decl.Name, err)
		}
		defs, err := listDefs(client)
		_ = client.Close()
		if err != nil {
			return nil, fmt.Errorf("mcp_import '%s': %w", decl.Name, err)
		}
		lock[decl.Name] = map[string]LockedTool{}
		for _, t := range decl.Tools {
			def, ok := defs[t.Name]
			if !ok {
				return nil, fmt.Errorf("mcp_import '%s': server has no tool '%s'", decl.Name, t.Name)
			}
			lock[decl.Name][t.Name] = LockedTool{SHA256: mcp.PinHash(def), Description: def.Description}
		}
	}
	return lock, nil
}

func listDefs(client *mcp.Client) (map[string]mcp.ToolDefinition, error) {
	if err := client.Initialize("yoru"); err != nil {
		return nil, err
	}
	defs, err := client.ListTools()
	if err != nil {
		return nil, err
	}
	byName := map[string]mcp.ToolDefinition{}
	for _, d := range defs {
		byName[d.Name] = d
	}
	return byName, nil
}

func PinnedImports(prog *parser.Program, lockPath string) (map[string]map[string]string, error) {
	decls := mcpImportDecls(prog)
	if len(decls) == 0 {
		return nil, nil
	}
	all := loadPins(lockPath)
	pins := map[string]map[string]string{}
	for _, decl := range decls {
		for _, t := range decl.Tools {
			if _, ok := all[decl.Name][t.Name]; !ok {
				return nil, fmt.Errorf("mcp_import '%s' is not pinned in yoru.mcp.lock", decl.Name)
			}
		}
		pins[decl.Name] = all[decl.Name]
	}
	return pins, nil
}
