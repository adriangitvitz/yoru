package interpreter

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/tool"
	"github.com/adriangitvitz/yoru/typechecker"
)

type EvalResult struct {
	LastValue Value
}

type Interpreter struct {
	env                *Environment
	effectStack        *EffectStack
	runtimeEffects     map[string]bool
	objectDecls        map[string]*parser.ObjectDecl
	enumDecls          map[string]*parser.EnumDecl
	actorDecls         map[string]*parser.ActorDecl
	pipelineDecls      map[string]*parser.PipelineDecl
	toolDecls          map[string]*parser.ToolDecl
	capabilityDecls    map[string]*parser.CapabilityDecl
	agentDecls         map[string]*parser.AgentDecl
	mcpDecls           map[string]*parser.MCPDecl
	meshDecls          map[string]*parser.MeshDecl
	serviceDecls       map[string]*parser.ServiceDecl
	protocolDecls      map[string]*parser.ProtocolDecl
	implDecls          []*parser.ImplDecl
	fileReader         FileReader
	baseDir            string
	moduleCache        map[string]*Module
	importStack        []string
	hasExplicitExports bool
	exportedNames      map[string]bool
	llmClient          agent.LLMClient
	capabilityStack    []string
	auditTrail         *audit.Trail
	manifestEffects    map[string]map[string]bool
	manifestConstructs map[string]bool
	manifestFlows      map[string]map[string]Label
	evalDecls          []*parser.EvalDecl
	effectCalls        *effectCallLog
	journal            *journalState
	journalPath        string
	mcpImports         *mcpImports
	enforceManifest    bool
	constructScope     []constructFrame
	agentName          string
	fsSessionStack     []*FSSession
	scriptArgs         []string
	clock              Clock
	circuitBreakers    map[*parser.AgentDecl]*circuitBreaker
	circuitMu          *sync.Mutex
	mcpPublisher       MCPPublisher
	triggerDecls       map[string]*parser.TriggerDecl
	activeTriggers     map[string]*triggerRuntime
	triggerMu          *sync.Mutex
	approvalHandler    *FunctionVal
	approvalMu         *sync.Mutex
	approvalIOReader   io.Reader
	approvalIOWriter   io.Writer
	approvalCLIMu      *sync.Mutex
	curPosMu           *sync.Mutex
	curLine            int
	curCol             int
}

type MCPPublisher interface {
	Publish(method string, params json.RawMessage) error
}

func (interp *Interpreter) SetScriptArgs(a []string) {
	interp.scriptArgs = a
}

func defaultRuntimeEffects() map[string]bool {
	return map[string]bool{
		"HTTP": true, "DB": true, "IO": true, "LLM": true, "Log": true,
		"Agent": true, "Stream": true, "Spawn": true, "Metric": true, "Clock": true,
		"Crypto": true, "Time": true, "JSON": true, "Redis": true, "Rabbit": true, "SQS": true, "Kafka": true,
		"Subprocess": true, "Cred": true, "FS": true, "Path": true, "Fuzzy": true, "Diff": true,
		"Checkpoint": true, "Label": true,
	}
}

func EvalSource(src string) (*EvalResult, error) {
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("parse error: %s", strings.Join(p.Errors(), "; "))
	}

	res := typechecker.CheckSource(src)
	if len(res.Errors) > 0 {
		return nil, fmt.Errorf("type error: %s", strings.Join(res.Errors, "; "))
	}

	return Eval(prog)
}

func (interp *Interpreter) EvalSourceInto(src string) (*EvalResult, error) {
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("parse error: %s", strings.Join(p.Errors(), "; "))
	}

	res := typechecker.CheckSourceWithHostGlobals(src, interp.globalNames())
	if len(res.Errors) > 0 {
		return nil, fmt.Errorf("type error: %s", strings.Join(res.Errors, "; "))
	}

	return interp.EvalProgram(prog)
}

func (interp *Interpreter) EvalSourceRaw(src string) (*EvalResult, error) {
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("parse error: %s", strings.Join(p.Errors(), "; "))
	}
	return interp.EvalProgram(prog)
}

func Eval(prog *parser.Program) (*EvalResult, error) {
	interp := NewInterpreter()
	return interp.EvalProgram(prog)
}

func NewInterpreter() *Interpreter {
	interp := &Interpreter{
		env:              NewEnvironment(),
		effectStack:      NewEffectStack(),
		runtimeEffects:   defaultRuntimeEffects(),
		objectDecls:      make(map[string]*parser.ObjectDecl),
		enumDecls:        make(map[string]*parser.EnumDecl),
		actorDecls:       make(map[string]*parser.ActorDecl),
		pipelineDecls:    make(map[string]*parser.PipelineDecl),
		toolDecls:        make(map[string]*parser.ToolDecl),
		capabilityDecls:  make(map[string]*parser.CapabilityDecl),
		agentDecls:       make(map[string]*parser.AgentDecl),
		mcpDecls:         make(map[string]*parser.MCPDecl),
		meshDecls:        make(map[string]*parser.MeshDecl),
		serviceDecls:     make(map[string]*parser.ServiceDecl),
		protocolDecls:    make(map[string]*parser.ProtocolDecl),
		moduleCache:      make(map[string]*Module),
		exportedNames:    make(map[string]bool),
		clock:            realClock{},
		circuitBreakers:  make(map[*parser.AgentDecl]*circuitBreaker),
		circuitMu:        &sync.Mutex{},
		triggerDecls:     make(map[string]*parser.TriggerDecl),
		activeTriggers:   make(map[string]*triggerRuntime),
		triggerMu:        &sync.Mutex{},
		approvalMu:       &sync.Mutex{},
		approvalIOReader: os.Stdin,
		approvalIOWriter: os.Stderr,
		approvalCLIMu:    &sync.Mutex{},
		curPosMu:         &sync.Mutex{},
	}
	interp.registerBuiltins()
	interp.registerBuiltinEnums()
	interp.InstallProvider(labelProvider{})
	return interp
}

func (interp *Interpreter) EvalProgram(prog *parser.Program) (*EvalResult, error) {
	if err := interp.LoadDeclarations(prog); err != nil {
		return nil, err
	}
	return interp.runStatements(prog), nil
}

func (interp *Interpreter) LoadDeclarations(prog *parser.Program) error {
	interp.collectDeclarations(prog)

	for _, agentDecl := range interp.agentDecls {
		for _, toolRef := range agentDecl.Tools {
			if _, exists := interp.toolDecls[toolRef]; !exists {
				return fmt.Errorf("agent '%s' references undeclared tool '%s'", agentDecl.Name, toolRef)
			}
		}
	}

	for _, mcpDecl := range interp.mcpDecls {
		for _, toolRef := range mcpDecl.Tools {
			if _, exists := interp.toolDecls[toolRef]; !exists {
				return fmt.Errorf("mcp '%s' references undeclared tool '%s'", mcpDecl.Name, toolRef)
			}
		}
	}

	for _, meshDecl := range interp.meshDecls {
		if _, dup := interp.agentDecls[meshDecl.Name]; dup {
			return fmt.Errorf("mesh '%s' collides with agent declaration of the same name", meshDecl.Name)
		}
		if _, dup := interp.actorDecls[meshDecl.Name]; dup {
			return fmt.Errorf("mesh '%s' collides with actor declaration of the same name", meshDecl.Name)
		}
		if _, dup := interp.toolDecls[meshDecl.Name]; dup {
			return fmt.Errorf("mesh '%s' collides with tool declaration of the same name", meshDecl.Name)
		}
		if _, dup := interp.mcpDecls[meshDecl.Name]; dup {
			return fmt.Errorf("mesh '%s' collides with mcp declaration of the same name", meshDecl.Name)
		}
		if _, dup := interp.serviceDecls[meshDecl.Name]; dup {
			return fmt.Errorf("mesh '%s' collides with service declaration of the same name", meshDecl.Name)
		}
		for _, agentName := range meshDecl.Pipeline {
			if _, exists := interp.agentDecls[agentName]; !exists {
				return fmt.Errorf("mesh '%s' pipeline references undeclared agent '%s'", meshDecl.Name, agentName)
			}
		}
		interp.registerMesh(meshDecl)
	}

	return nil
}

func (interp *Interpreter) runStatements(prog *parser.Program) *EvalResult {
	interp.StartTriggers()

	var lastVal Value = &NilVal{}
	for _, stmt := range prog.Statements {
		line, col := nodeLineCol(stmt)
		interp.setCurPosition(line, col)
		val := interp.evalStatement(stmt)
		if rs, ok := val.(*ReturnSignal); ok && rs.Try {
			panic(fmt.Sprintf("runtime error: '?' cannot propagate %s out of the top level%s", tryWhat(rs.Value), tryDetail(rs.Value)))
		}
		if val != nil {
			lastVal = val
		}
	}

	return &EvalResult{LastValue: lastVal}
}

func (interp *Interpreter) setCurPosition(line, col int) {
	if interp.curPosMu == nil {
		return
	}
	interp.curPosMu.Lock()
	interp.curLine, interp.curCol = line, col
	interp.curPosMu.Unlock()
}

func (interp *Interpreter) LastPosition() (line, col int, ok bool) {
	if interp.curPosMu == nil {
		return 0, 0, false
	}
	interp.curPosMu.Lock()
	defer interp.curPosMu.Unlock()
	if interp.curLine <= 0 {
		return 0, 0, false
	}
	return interp.curLine, interp.curCol, true
}

func (interp *Interpreter) curPosition() (int, int) {
	if interp.curPosMu == nil {
		return 0, 0
	}
	interp.curPosMu.Lock()
	defer interp.curPosMu.Unlock()
	return interp.curLine, interp.curCol
}

func statementLineCol(stmt parser.Statement) (int, int) {
	switch s := stmt.(type) {
	case *parser.ExpressionStatement:
		return s.Token.Line, s.Token.Col
	case *parser.LetStatement:
		return s.Token.Line, s.Token.Col
	case *parser.MutStatement:
		return s.Token.Line, s.Token.Col
	case *parser.ReturnStatement:
		return s.Token.Line, s.Token.Col
	}
	return nodeLineCol(stmt)
}

func nodeLineCol(n parser.Node) (int, int) {
	if n == nil {
		return 0, 0
	}
	v := reflect.Indirect(reflect.ValueOf(n))
	if v.Kind() != reflect.Struct {
		return 0, 0
	}
	f := v.FieldByName("Token")
	if !f.IsValid() || f.Type().Name() != "Token" {
		return 0, 0
	}
	tok, ok := f.Interface().(lexer.Token)
	if !ok {
		return 0, 0
	}
	return tok.Line, tok.Col
}

func (interp *Interpreter) Reset() {
	interp.env = NewEnvironment()
	interp.effectStack = NewEffectStack()
	interp.runtimeEffects = defaultRuntimeEffects()
	interp.objectDecls = make(map[string]*parser.ObjectDecl)
	interp.enumDecls = make(map[string]*parser.EnumDecl)
	interp.actorDecls = make(map[string]*parser.ActorDecl)
	interp.pipelineDecls = make(map[string]*parser.PipelineDecl)
	interp.toolDecls = make(map[string]*parser.ToolDecl)
	interp.capabilityDecls = make(map[string]*parser.CapabilityDecl)
	interp.evalDecls = nil
	interp.agentDecls = make(map[string]*parser.AgentDecl)
	interp.mcpDecls = make(map[string]*parser.MCPDecl)
	interp.meshDecls = make(map[string]*parser.MeshDecl)
	interp.serviceDecls = make(map[string]*parser.ServiceDecl)
	interp.protocolDecls = make(map[string]*parser.ProtocolDecl)
	interp.implDecls = nil
	interp.hasExplicitExports = false
	interp.exportedNames = make(map[string]bool)
	interp.circuitMu.Lock()
	for _, b := range interp.circuitBreakers {
		b.close()
	}
	interp.circuitBreakers = make(map[*parser.AgentDecl]*circuitBreaker)
	interp.circuitMu.Unlock()
	if interp.clock == nil {
		interp.clock = realClock{}
	}
	interp.StopTriggers()
	interp.triggerMu.Lock()
	interp.triggerDecls = make(map[string]*parser.TriggerDecl)
	interp.triggerMu.Unlock()
	interp.registerBuiltins()
	interp.registerBuiltinEnums()
}

func (interp *Interpreter) SetClock(c Clock) {
	interp.clock = c
}

func (interp *Interpreter) SetMCPPublisher(p MCPPublisher) {
	interp.mcpPublisher = p
}

func (interp *Interpreter) InstallApprovalIO(r io.Reader, w io.Writer) {
	if r != nil {
		interp.approvalIOReader = r
	}
	if w != nil {
		interp.approvalIOWriter = w
	}
}

func (interp *Interpreter) cloneForChild(env *Environment) *Interpreter {
	return &Interpreter{
		env:                env,
		effectStack:        interp.effectStack,
		runtimeEffects:     interp.runtimeEffects,
		objectDecls:        interp.objectDecls,
		enumDecls:          interp.enumDecls,
		actorDecls:         interp.actorDecls,
		pipelineDecls:      interp.pipelineDecls,
		toolDecls:          interp.toolDecls,
		capabilityDecls:    interp.capabilityDecls,
		agentDecls:         interp.agentDecls,
		mcpDecls:           interp.mcpDecls,
		meshDecls:          interp.meshDecls,
		serviceDecls:       interp.serviceDecls,
		llmClient:          interp.llmClient,
		capabilityStack:    append([]string(nil), interp.capabilityStack...),
		auditTrail:         interp.auditTrail,
		manifestEffects:    interp.manifestEffects,
		manifestConstructs: interp.manifestConstructs,
		manifestFlows:      interp.manifestFlows,
		effectCalls:        interp.effectCalls,
		journal:            interp.journal,
		journalPath:        interp.journalPath,
		mcpImports:         interp.mcpImports,
		enforceManifest:    interp.enforceManifest,
		fsSessionStack:     interp.fsSessionStack,
		clock:              interp.clock,
		circuitBreakers:    interp.circuitBreakers,
		circuitMu:          interp.circuitMu,
		mcpPublisher:       interp.mcpPublisher,
		triggerDecls:       interp.triggerDecls,
		activeTriggers:     interp.activeTriggers,
		triggerMu:          interp.triggerMu,
		approvalHandler:    interp.approvalHandler,
		approvalMu:         interp.approvalMu,
		approvalIOReader:   interp.approvalIOReader,
		approvalIOWriter:   interp.approvalIOWriter,
		approvalCLIMu:      interp.approvalCLIMu,
	}
}

func (interp *Interpreter) inheritingChild(env *Environment) *Interpreter {
	child := interp.cloneForChild(env)
	child.constructScope = append([]constructFrame(nil), interp.constructScope...)
	return child
}

func (interp *Interpreter) collectDeclarations(prog *parser.Program) {
	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *parser.ObjectDecl:
			interp.objectDecls[s.Name] = s
		case *parser.EnumDecl:
			interp.enumDecls[s.Name] = s
		case *parser.FnDecl:
			fn := &FunctionVal{
				Name:       s.Name,
				Params:     s.Params,
				Body:       s.Body,
				Env:        interp.env,
				Effects:    s.Effects,
				ReturnType: s.ReturnType,
				Declared:   true,
			}
			interp.env.Set(s.Name, fn)
		case *parser.ActorDecl:
			interp.actorDecls[s.Name] = s
		case *parser.PipelineDecl:
			interp.pipelineDecls[s.Name] = s
		case *parser.ToolDecl:
			interp.toolDecls[s.Name] = s
		case *parser.CapabilityDecl:
			interp.capabilityDecls[s.Name] = s
		case *parser.EvalDecl:
			interp.evalDecls = append(interp.evalDecls, s)
		case *parser.MCPImportDecl:
			interp.registerMCPImport(s)
		case *parser.AgentDecl:
			interp.agentDecls[s.Name] = s
		case *parser.MCPDecl:
			interp.mcpDecls[s.Name] = s
		case *parser.MeshDecl:
			interp.meshDecls[s.Name] = s
		case *parser.ServiceDecl:
			interp.serviceDecls[s.Name] = s
		case *parser.ProtocolDecl:
			interp.protocolDecls[s.Name] = s
		case *parser.ImplDecl:
			interp.implDecls = append(interp.implDecls, s)
		case *parser.EffectDecl:
			interp.runtimeEffects[s.Name] = true
		case *parser.TriggerDecl:
			interp.triggerDecls[s.Name] = s
		case *parser.ExportStatement:
			interp.hasExplicitExports = true
			if name := nameOfDecl(s.Inner); name != "" {
				interp.exportedNames[name] = true
			}
			interp.collectSingleDeclaration(s.Inner)
		case *parser.ImportStatement:
		}
	}
}

func (interp *Interpreter) collectSingleDeclaration(stmt parser.Statement) {
	switch s := stmt.(type) {
	case *parser.ObjectDecl:
		interp.objectDecls[s.Name] = s
	case *parser.EnumDecl:
		interp.enumDecls[s.Name] = s
	case *parser.FnDecl:
		fn := &FunctionVal{
			Name:       s.Name,
			Params:     s.Params,
			Body:       s.Body,
			Env:        interp.env,
			Effects:    s.Effects,
			ReturnType: s.ReturnType,
			Declared:   true,
		}
		interp.env.Set(s.Name, fn)
	case *parser.ActorDecl:
		interp.actorDecls[s.Name] = s
	case *parser.PipelineDecl:
		interp.pipelineDecls[s.Name] = s
	case *parser.ToolDecl:
		interp.toolDecls[s.Name] = s
	case *parser.AgentDecl:
		interp.agentDecls[s.Name] = s
	case *parser.MCPDecl:
		interp.mcpDecls[s.Name] = s
	case *parser.MeshDecl:
		interp.meshDecls[s.Name] = s
	case *parser.ServiceDecl:
		interp.serviceDecls[s.Name] = s
	case *parser.ProtocolDecl:
		interp.protocolDecls[s.Name] = s
	case *parser.ImplDecl:
		interp.implDecls = append(interp.implDecls, s)
	case *parser.EffectDecl:
		interp.runtimeEffects[s.Name] = true
	case *parser.TriggerDecl:
		interp.triggerDecls[s.Name] = s
	}
}

func nameOfDecl(stmt parser.Statement) string {
	switch s := stmt.(type) {
	case *parser.FnDecl:
		return s.Name
	case *parser.ObjectDecl:
		return s.Name
	case *parser.EnumDecl:
		return s.Name
	case *parser.LetStatement:
		return s.Name
	case *parser.MutStatement:
		return s.Name
	case *parser.ActorDecl:
		return s.Name
	case *parser.PipelineDecl:
		return s.Name
	case *parser.ToolDecl:
		return s.Name
	case *parser.AgentDecl:
		return s.Name
	case *parser.MCPDecl:
		return s.Name
	case *parser.ServiceDecl:
		return s.Name
	case *parser.ProtocolDecl:
		return s.Name
	case *parser.ImplDecl:
		return s.Target
	case *parser.EffectDecl:
		return s.Name
	case *parser.TypeAliasDecl:
		return s.Name
	}
	return ""
}

func (interp *Interpreter) registerBuiltins() {
	oneArg := func(name string, build func(Value) Value) *BuiltinVal {
		return &BuiltinVal{Name: name, Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("%s() takes 1 argument, got %d", name, len(args))
			}
			return build(args[0]), nil
		}}
	}
	interp.env.Set("Ok", oneArg("Ok", func(v Value) Value { return makeOkResult(v) }))
	interp.env.Set("Err", oneArg("Err", func(v Value) Value {
		return &EnumVal{TypeName: "Result", Variant: "Err", Fields: map[string]Value{"error": v}}
	}))
	interp.env.Set("Some", oneArg("Some", func(v Value) Value { return makeSomeResult(v) }))
	interp.env.Set("None", makeNoneResult())
	interp.env.Set("print", &BuiltinVal{Name: "print", Fn: func(args []Value) (Value, error) {
		if len(args) > 0 {
			fmt.Print(args[0].Inspect())
		}
		return &NilVal{}, nil
	}})
	interp.env.Set("println", &BuiltinVal{Name: "println", Fn: func(args []Value) (Value, error) {
		if len(args) > 0 {
			fmt.Println(args[0].Inspect())
		} else {
			fmt.Println()
		}
		return &NilVal{}, nil
	}})
	interp.env.Set("len", &BuiltinVal{Name: "len", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("len() takes 1 argument, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *ListVal:
			return &IntVal{V: int64(len(v.Elements))}, nil
		case *StringVal:
			return &IntVal{V: int64(utf8.RuneCountInString(v.V))}, nil
		case *BytesVal:
			return &IntVal{V: int64(len(v.V))}, nil
		case *MapVal:
			return &IntVal{V: int64(len(v.Entries))}, nil
		default:
			return nil, fmt.Errorf("len() not supported for %s", v.Type())
		}
	}})
	interp.env.Set("range", &BuiltinVal{Name: "range", Fn: func(args []Value) (Value, error) {
		if len(args) < 1 || len(args) > 2 {
			return nil, fmt.Errorf("range() takes 1 or 2 arguments, got %d", len(args))
		}
		var lo, hi int64
		switch len(args) {
		case 1:
			n, ok := args[0].(*IntVal)
			if !ok {
				return nil, fmt.Errorf("range() requires Int argument")
			}
			lo, hi = 0, n.V
		case 2:
			a, ok := args[0].(*IntVal)
			if !ok {
				return nil, fmt.Errorf("range() requires Int arguments")
			}
			b, ok := args[1].(*IntVal)
			if !ok {
				return nil, fmt.Errorf("range() requires Int arguments")
			}
			lo, hi = a.V, b.V
		}
		if hi <= lo {
			return &ListVal{Elements: []Value{}}, nil
		}
		elems := make([]Value, 0, hi-lo)
		for i := lo; i < hi; i++ {
			elems = append(elems, &IntVal{V: i})
		}
		return &ListVal{Elements: elems}, nil
	}})
	interp.env.Set("assert", &BuiltinVal{Name: "assert", Fn: func(args []Value) (Value, error) {
		if len(args) < 1 {
			return nil, fmt.Errorf("assert() requires at least 1 argument")
		}
		b, ok := args[0].(*BoolVal)
		if !ok || !b.V {
			msg := "assertion failed"
			if len(args) >= 2 {
				if s, ok := args[1].(*StringVal); ok {
					msg = s.V
				}
			}
			return nil, fmt.Errorf("%s", msg)
		}
		return &NilVal{}, nil
	}})
	interp.env.Set("to_string", &BuiltinVal{Name: "to_string", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("to_string() takes 1 argument")
		}
		return &StringVal{V: args[0].Inspect()}, nil
	}})
	interp.env.Set("int", &BuiltinVal{Name: "int", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("int() takes 1 argument")
		}
		switch v := args[0].(type) {
		case *IntVal:
			return v, nil
		case *FloatVal:
			return &IntVal{V: int64(v.V)}, nil
		case *StringVal:
			n, err := strconv.ParseInt(v.V, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("cannot convert %q to Int", v.V)
			}
			return &IntVal{V: n}, nil
		default:
			return nil, fmt.Errorf("int() not supported for %s", v.Type())
		}
	}})
	interp.env.Set("parse_int", &BuiltinVal{Name: "parse_int", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("parse_int() takes 1 argument, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("parse_int() argument must be String, got %s", args[0].Type())
		}
		n, err := strconv.ParseInt(s.V, 10, 64)
		if err != nil {
			return makeErrResult("parse_failed", fmt.Sprintf("cannot convert %q to Int", s.V)), nil
		}
		return makeOkResult(&IntVal{V: n}), nil
	}})
	interp.env.Set("parse_float", &BuiltinVal{Name: "parse_float", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("parse_float() takes 1 argument, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("parse_float() argument must be String, got %s", args[0].Type())
		}
		f, err := strconv.ParseFloat(s.V, 64)
		if err != nil {
			return makeErrResult("parse_failed", fmt.Sprintf("cannot convert %q to Float", s.V)), nil
		}
		return makeOkResult(&FloatVal{V: f}), nil
	}})
	interp.env.Set("float", &BuiltinVal{Name: "float", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("float() takes 1 argument")
		}
		switch v := args[0].(type) {
		case *FloatVal:
			return v, nil
		case *IntVal:
			return &FloatVal{V: float64(v.V)}, nil
		case *StringVal:
			f, err := strconv.ParseFloat(v.V, 64)
			if err != nil {
				return nil, fmt.Errorf("cannot convert %q to Float", v.V)
			}
			return &FloatVal{V: f}, nil
		default:
			return nil, fmt.Errorf("float() not supported for %s", v.Type())
		}
	}})
	interp.env.Set("ok", &BuiltinVal{Name: "ok", Fn: func(args []Value) (Value, error) {
		body := Value(&NilVal{})
		if len(args) > 0 {
			body = args[0]
		}
		return successResponse(200, body), nil
	}})
	interp.env.Set("created", &BuiltinVal{Name: "created", Fn: func(args []Value) (Value, error) {
		body := Value(&NilVal{})
		if len(args) > 0 {
			body = args[0]
		}
		return successResponse(201, body), nil
	}})
	interp.env.Set("no_content", &BuiltinVal{Name: "no_content", Fn: func(args []Value) (Value, error) {
		return &ResponseVal{Status: 204, Body: &NilVal{}}, nil
	}})
	interp.env.Set("bad_request", &BuiltinVal{Name: "bad_request", Fn: func(args []Value) (Value, error) {
		body := Value(&StringVal{V: "bad request"})
		if len(args) > 0 {
			body = args[0]
		}
		return &ResponseVal{Status: 400, Body: body}, nil
	}})
	interp.env.Set("not_found", &BuiltinVal{Name: "not_found", Fn: func(args []Value) (Value, error) {
		body := Value(&StringVal{V: "not found"})
		if len(args) > 0 {
			body = args[0]
		}
		return &ResponseVal{Status: 404, Body: body}, nil
	}})
	interp.env.Set("internal_error", &BuiltinVal{Name: "internal_error", Fn: func(args []Value) (Value, error) {
		body := Value(&StringVal{V: "internal error"})
		if len(args) > 0 {
			body = args[0]
		}
		return &ResponseVal{Status: 500, Body: body}, nil
	}})
	interp.env.Set("unauthorized", &BuiltinVal{Name: "unauthorized", Fn: func(args []Value) (Value, error) {
		body := Value(&StringVal{V: "unauthorized"})
		if len(args) > 0 {
			body = args[0]
		}
		return &ResponseVal{Status: 401, Body: body}, nil
	}})
	interp.env.Set("forbidden", &BuiltinVal{Name: "forbidden", Fn: func(args []Value) (Value, error) {
		body := Value(&StringVal{V: "forbidden"})
		if len(args) > 0 {
			body = args[0]
		}
		return &ResponseVal{Status: 403, Body: body}, nil
	}})
	interp.env.Set("split", &BuiltinVal{Name: "split", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("split() takes 2 arguments, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("split() first argument must be String")
		}
		sep, ok := args[1].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("split() second argument must be String")
		}
		parts := strings.Split(s.V, sep.V)
		elems := make([]Value, len(parts))
		for i, p := range parts {
			elems[i] = &StringVal{V: p}
		}
		return &ListVal{Elements: elems}, nil
	}})
	interp.env.Set("min", &BuiltinVal{Name: "min", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("min() takes 2 arguments, got %d", len(args))
		}
		return pickNumber("min", args[0], args[1])
	}})
	interp.env.Set("max", &BuiltinVal{Name: "max", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("max() takes 2 arguments, got %d", len(args))
		}
		return pickNumber("max", args[0], args[1])
	}})
	interp.env.Set("slice", &BuiltinVal{Name: "slice", Fn: func(args []Value) (Value, error) {
		if len(args) < 2 || len(args) > 3 {
			return nil, fmt.Errorf("slice() takes 2-3 arguments, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *StringVal:
			start, ok := args[1].(*IntVal)
			if !ok {
				return nil, fmt.Errorf("slice() second argument must be Int")
			}
			runes := []rune(v.V)
			end := int64(len(runes))
			if len(args) == 3 {
				if e, ok := args[2].(*IntVal); ok {
					end = e.V
				}
			}
			s := int(start.V)
			e := int(end)
			if s < 0 {
				s = 0
			}
			if e > len(runes) {
				e = len(runes)
			}
			if s > e {
				return &StringVal{V: ""}, nil
			}
			return &StringVal{V: string(runes[s:e])}, nil
		case *ListVal:
			start, ok := args[1].(*IntVal)
			if !ok {
				return nil, fmt.Errorf("slice() second argument must be Int")
			}
			end := int64(len(v.Elements))
			if len(args) == 3 {
				if e, ok := args[2].(*IntVal); ok {
					end = e.V
				}
			}
			s := int(start.V)
			e := int(end)
			if s < 0 {
				s = 0
			}
			if e > len(v.Elements) {
				e = len(v.Elements)
			}
			if s > e {
				return &ListVal{Elements: nil}, nil
			}
			copied := make([]Value, e-s)
			copy(copied, v.Elements[s:e])
			return &ListVal{Elements: copied}, nil
		default:
			return nil, fmt.Errorf("slice() not supported for %s", v.Type())
		}
	}})
	interp.env.Set("char_at", &BuiltinVal{Name: "char_at", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("char_at() takes 2 arguments, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("char_at() first argument must be String")
		}
		i, ok := args[1].(*IntVal)
		if !ok {
			return nil, fmt.Errorf("char_at() second argument must be Int")
		}
		runes := []rune(s.V)
		if i.V < 0 || i.V >= int64(len(runes)) {
			return nil, fmt.Errorf("char_at() index %d out of range for length %d", i.V, len(runes))
		}
		return &StringVal{V: string(runes[i.V])}, nil
	}})
	interp.env.Set("contains_key", &BuiltinVal{Name: "contains_key", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("contains_key() takes 2 arguments, got %d", len(args))
		}
		obj, ok := args[0].(*ObjectVal)
		if !ok {
			return nil, fmt.Errorf("contains_key() first argument must be an Object")
		}
		key, ok := args[1].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("contains_key() second argument must be String")
		}
		_, exists := obj.Fields[key.V]
		return &BoolVal{V: exists}, nil
	}})
	interp.env.Set("keys", &BuiltinVal{Name: "keys", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("keys() takes 1 argument, got %d", len(args))
		}
		obj, ok := args[0].(*ObjectVal)
		if !ok {
			return nil, fmt.Errorf("keys() argument must be an Object")
		}
		var elems []Value
		for k := range obj.Fields {
			elems = append(elems, &StringVal{V: k})
		}
		sort.Slice(elems, func(i, j int) bool {
			return elems[i].(*StringVal).V < elems[j].(*StringVal).V
		})
		return &ListVal{Elements: elems}, nil
	}})
	interp.env.Set("append", &BuiltinVal{Name: "append", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("append() takes 2 arguments, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("append() first argument must be a List")
		}
		newElems := make([]Value, len(list.Elements)+1)
		copy(newElems, list.Elements)
		newElems[len(list.Elements)] = args[1]
		return &ListVal{Elements: newElems}, nil
	}})
	interp.env.Set("type_of", &BuiltinVal{Name: "type_of", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("type_of() takes 1 argument, got %d", len(args))
		}
		return &StringVal{V: args[0].Type()}, nil
	}})
	interp.env.Set("hash", &BuiltinVal{Name: "hash", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("hash() takes 1 argument, got %d", len(args))
		}
		s := args[0].Inspect()
		var h int64
		for _, c := range s {
			h = h*31 + int64(c)
		}
		if h < 0 {
			h = -h
		}
		return &IntVal{V: h}, nil
	}})
	interp.env.Set("abs", &BuiltinVal{Name: "abs", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("abs() takes 1 argument, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *IntVal:
			if v.V == math.MinInt64 {
				panic(intOverflow("abs"))
			}
			if v.V < 0 {
				return &IntVal{V: -v.V}, nil
			}
			return v, nil
		case *FloatVal:
			return &FloatVal{V: math.Abs(v.V)}, nil
		}
		return nil, fmt.Errorf("abs() requires Int or Float argument, got %s", args[0].Type())
	}})
	interp.env.Set("List", &ObjectVal{
		TypeName: "List",
		Fields: map[string]Value{
			"of": &BuiltinVal{Name: "List.of", Fn: func(args []Value) (Value, error) {
				if len(args) == 1 {
					if l, ok := args[0].(*ListVal); ok {
						return l, nil
					}
				}
				return &ListVal{Elements: args}, nil
			}},
		},
	})
	interp.env.Set("Bytes", &ObjectVal{
		TypeName: "Bytes",
		Fields: map[string]Value{
			"from": &BuiltinVal{Name: "Bytes.from", Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Bytes.from() takes 1 argument")
				}
				s, ok := args[0].(*StringVal)
				if !ok {
					return nil, fmt.Errorf("Bytes.from() requires String argument")
				}
				return &BytesVal{V: []byte(s.V)}, nil
			}},
			"from_hex": &BuiltinVal{Name: "Bytes.from_hex", Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Bytes.from_hex() takes 1 argument")
				}
				s, ok := args[0].(*StringVal)
				if !ok {
					return nil, fmt.Errorf("Bytes.from_hex() requires String argument")
				}
				decoded, err := hex.DecodeString(s.V)
				if err != nil {
					return nil, fmt.Errorf("Bytes.from_hex(): invalid hex string %q: %s", s.V, hexProblem(s.V))
				}
				return &BytesVal{V: decoded}, nil
			}},
			"new": &BuiltinVal{Name: "Bytes.new", Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Bytes.new() takes 1 argument")
				}
				n, ok := args[0].(*IntVal)
				if !ok {
					return nil, fmt.Errorf("Bytes.new() requires Int argument")
				}
				if n.V < 0 {
					return nil, fmt.Errorf("Bytes.new() size must be >= 0, got %d", n.V)
				}
				return &BytesVal{V: make([]byte, n.V)}, nil
			}},
		},
	})
	interp.env.Set("Collector", &ObjectVal{
		TypeName: "Collector",
		Fields: map[string]Value{
			"collect": &BuiltinVal{Name: "Collector.collect", Fn: func(args []Value) (Value, error) {
				return &BuiltinVal{Name: "collector_sink", Fn: func(items []Value) (Value, error) {
					return &ListVal{Elements: items}, nil
				}}, nil
			}},
		},
	})
	interp.env.Set("join", &BuiltinVal{Name: "join", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("join() takes 2 arguments, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("join() first argument must be a List")
		}
		sep, ok := args[1].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("join() second argument must be String")
		}
		parts := make([]string, len(list.Elements))
		for i, e := range list.Elements {
			parts[i] = e.Inspect()
		}
		return &StringVal{V: strings.Join(parts, sep.V)}, nil
	}})
	interp.env.Set("trim", &BuiltinVal{Name: "trim", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("trim() takes 1 argument, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("trim() requires String argument")
		}
		return &StringVal{V: strings.TrimSpace(s.V)}, nil
	}})
	interp.env.Set("replace", &BuiltinVal{Name: "replace", Fn: func(args []Value) (Value, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("replace() takes 3 arguments, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("replace() first argument must be String")
		}
		old, ok := args[1].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("replace() second argument must be String")
		}
		newStr, ok := args[2].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("replace() third argument must be String")
		}
		return &StringVal{V: strings.ReplaceAll(s.V, old.V, newStr.V)}, nil
	}})
	interp.env.Set("replace_regex", &BuiltinVal{Name: "replace_regex", Fn: func(args []Value) (Value, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("replace_regex() takes 3 arguments (content, pattern, replacement), got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("replace_regex() first argument must be String")
		}
		pattern, ok := args[1].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("replace_regex() second argument must be String")
		}
		repl, ok := args[2].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("replace_regex() third argument must be String")
		}
		re, err := regexp.Compile(pattern.V)
		if err != nil {
			return makeErrResult("regex_invalid", err.Error()), nil
		}
		return &StringVal{V: re.ReplaceAllString(s.V, repl.V)}, nil
	}})
	interp.env.Set("contains", &BuiltinVal{Name: "contains", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("contains() takes 2 arguments, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *StringVal:
			sub, ok := args[1].(*StringVal)
			if !ok {
				return nil, fmt.Errorf("contains() second argument must be String")
			}
			return &BoolVal{V: strings.Contains(v.V, sub.V)}, nil
		case *ListVal:
			for _, elem := range v.Elements {
				if elem.Equals(args[1]) {
					return &BoolVal{V: true}, nil
				}
			}
			return &BoolVal{V: false}, nil
		default:
			return nil, fmt.Errorf("contains() first argument must be String or List")
		}
	}})
	interp.env.Set("uppercase", &BuiltinVal{Name: "uppercase", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("uppercase() takes 1 argument, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("uppercase() requires String argument")
		}
		return &StringVal{V: strings.ToUpper(s.V)}, nil
	}})
	interp.env.Set("lowercase", &BuiltinVal{Name: "lowercase", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("lowercase() takes 1 argument, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("lowercase() requires String argument")
		}
		return &StringVal{V: strings.ToLower(s.V)}, nil
	}})
	interp.env.Set("starts_with", &BuiltinVal{Name: "starts_with", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("starts_with() takes 2 arguments, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("starts_with() first argument must be String")
		}
		prefix, ok := args[1].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("starts_with() second argument must be String")
		}
		return &BoolVal{V: strings.HasPrefix(s.V, prefix.V)}, nil
	}})
	interp.env.Set("ends_with", &BuiltinVal{Name: "ends_with", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("ends_with() takes 2 arguments, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("ends_with() first argument must be String")
		}
		suffix, ok := args[1].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("ends_with() second argument must be String")
		}
		return &BoolVal{V: strings.HasSuffix(s.V, suffix.V)}, nil
	}})
	interp.env.Set("index_of", &BuiltinVal{Name: "index_of", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("index_of() takes 2 arguments, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *StringVal:
			sub, ok := args[1].(*StringVal)
			if !ok {
				return nil, fmt.Errorf("index_of() second argument must be String")
			}
			byteIdx := strings.Index(v.V, sub.V)
			if byteIdx < 0 {
				return &IntVal{V: -1}, nil
			}
			return &IntVal{V: int64(utf8.RuneCountInString(v.V[:byteIdx]))}, nil
		case *ListVal:
			for i, elem := range v.Elements {
				if elem.Equals(args[1]) {
					return &IntVal{V: int64(i)}, nil
				}
			}
			return &IntVal{V: -1}, nil
		default:
			return nil, fmt.Errorf("index_of() first argument must be String or List")
		}
	}})
	interp.env.Set("reverse", &BuiltinVal{Name: "reverse", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("reverse() takes 1 argument, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *StringVal:
			runes := []rune(v.V)
			for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
				runes[i], runes[j] = runes[j], runes[i]
			}
			return &StringVal{V: string(runes)}, nil
		case *ListVal:
			n := len(v.Elements)
			result := make([]Value, n)
			for i, e := range v.Elements {
				result[n-1-i] = e
			}
			return &ListVal{Elements: result}, nil
		default:
			return nil, fmt.Errorf("reverse() requires String or List argument")
		}
	}})
	interp.env.Set("repeat", &BuiltinVal{Name: "repeat", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("repeat() takes 2 arguments, got %d", len(args))
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("repeat() first argument must be String")
		}
		n, ok := args[1].(*IntVal)
		if !ok {
			return nil, fmt.Errorf("repeat() second argument must be Int")
		}
		return &StringVal{V: strings.Repeat(s.V, int(n.V))}, nil
	}})
	interp.env.Set("map", &BuiltinVal{Name: "map", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("map() takes 2 arguments, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("map() first argument must be a List")
		}
		result := make([]Value, len(list.Elements))
		for i, elem := range list.Elements {
			result[i] = interp.applyCallback(args[1], []Value{elem})
		}
		return &ListVal{Elements: result}, nil
	}})
	interp.env.Set("filter", &BuiltinVal{Name: "filter", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("filter() takes 2 arguments, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("filter() first argument must be a List")
		}
		var result []Value
		for _, elem := range list.Elements {
			v := interp.applyCallback(args[1], []Value{elem})
			b, ok := v.(*BoolVal)
			if !ok {
				return nil, fmt.Errorf("filter() predicate must return Bool, got %s", v.Type())
			}
			if b.V {
				result = append(result, elem)
			}
		}
		return &ListVal{Elements: result}, nil
	}})
	interp.env.Set("reduce", &BuiltinVal{Name: "reduce", Fn: func(args []Value) (Value, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("reduce() takes 3 arguments, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("reduce() first argument must be a List")
		}
		acc := args[1]
		for _, elem := range list.Elements {
			acc = interp.applyCallback(args[2], []Value{acc, elem})
		}
		return acc, nil
	}})
	interp.env.Set("sort", &BuiltinVal{Name: "sort", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("sort() takes 1 argument, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("sort() argument must be a List")
		}
		copied := make([]Value, len(list.Elements))
		copy(copied, list.Elements)
		if err := checkSortable(copied); err != nil {
			return nil, err
		}
		sort.SliceStable(copied, func(i, j int) bool {
			switch a := copied[i].(type) {
			case *IntVal:
				return a.V < copied[j].(*IntVal).V
			case *FloatVal:
				return a.V < copied[j].(*FloatVal).V
			case *StringVal:
				return a.V < copied[j].(*StringVal).V
			}
			return false
		})
		return &ListVal{Elements: copied}, nil
	}})
	interp.env.Set("find", &BuiltinVal{Name: "find", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("find() takes 2 arguments, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("find() first argument must be a List")
		}
		for _, elem := range list.Elements {
			v := interp.applyCallback(args[1], []Value{elem})
			if b, ok := v.(*BoolVal); ok && b.V {
				return makeSomeResult(elem), nil
			}
		}
		return makeNoneResult(), nil
	}})
	interp.env.Set("flatten", &BuiltinVal{Name: "flatten", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("flatten() takes 1 argument, got %d", len(args))
		}
		list, ok := args[0].(*ListVal)
		if !ok {
			return nil, fmt.Errorf("flatten() argument must be a List")
		}
		var result []Value
		for _, elem := range list.Elements {
			if inner, ok := elem.(*ListVal); ok {
				result = append(result, inner.Elements...)
			} else {
				result = append(result, elem)
			}
		}
		return &ListVal{Elements: result}, nil
	}})
	interp.env.Set("zip", &BuiltinVal{Name: "zip", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("zip() takes 2 arguments, got %d", len(args))
		}
		a, aOk := args[0].(*ListVal)
		b, bOk := args[1].(*ListVal)
		if !aOk || !bOk {
			return nil, fmt.Errorf("zip() arguments must be Lists")
		}
		minLen := min(len(b.Elements), len(a.Elements))
		result := make([]Value, minLen)
		for i := range minLen {
			result[i] = &ListVal{Elements: []Value{a.Elements[i], b.Elements[i]}}
		}
		return &ListVal{Elements: result}, nil
	}})
	interp.env.Set("floor", &BuiltinVal{Name: "floor", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("floor() takes 1 argument, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *FloatVal:
			return &IntVal{V: int64(math.Floor(v.V))}, nil
		case *IntVal:
			return v, nil
		default:
			return nil, fmt.Errorf("floor() requires Float or Int argument")
		}
	}})
	interp.env.Set("ceil", &BuiltinVal{Name: "ceil", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("ceil() takes 1 argument, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *FloatVal:
			return &IntVal{V: int64(math.Ceil(v.V))}, nil
		case *IntVal:
			return v, nil
		default:
			return nil, fmt.Errorf("ceil() requires Float or Int argument")
		}
	}})
	interp.env.Set("sqrt", &BuiltinVal{Name: "sqrt", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("sqrt() takes 1 argument, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *FloatVal:
			return &FloatVal{V: math.Sqrt(v.V)}, nil
		case *IntVal:
			return &FloatVal{V: math.Sqrt(float64(v.V))}, nil
		default:
			return nil, fmt.Errorf("sqrt() requires numeric argument")
		}
	}})
	interp.env.Set("pow", &BuiltinVal{Name: "pow", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("pow() takes 2 arguments, got %d", len(args))
		}
		toFloat := func(v Value) (float64, bool) {
			if f, ok := v.(*FloatVal); ok {
				return f.V, true
			}
			if i, ok := v.(*IntVal); ok {
				return float64(i.V), true
			}
			return 0, false
		}
		base, ok1 := toFloat(args[0])
		exp, ok2 := toFloat(args[1])
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("pow() requires numeric arguments")
		}
		return &FloatVal{V: math.Pow(base, exp)}, nil
	}})
	interp.env.Set("round", &BuiltinVal{Name: "round", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("round() takes 1 argument, got %d", len(args))
		}
		switch v := args[0].(type) {
		case *FloatVal:
			return &IntVal{V: int64(math.Round(v.V))}, nil
		case *IntVal:
			return v, nil
		default:
			return nil, fmt.Errorf("round() requires Float or Int argument")
		}
	}})
	interp.env.Set("Map", &ObjectVal{
		TypeName: "Map",
		Fields: map[string]Value{
			"new": &BuiltinVal{Name: "Map.new", Fn: func(args []Value) (Value, error) {
				return &MapVal{Entries: make(map[string]Value), Order: nil}, nil
			}},
			"of": &BuiltinVal{Name: "Map.of", Fn: func(args []Value) (Value, error) {
				if len(args) == 1 {
					if ov, ok := args[0].(*ObjectVal); ok {
						m := &MapVal{Entries: make(map[string]Value, len(ov.Fields)), Order: nil}
						for k, v := range ov.Fields {
							m.Order = append(m.Order, k)
							m.Entries[k] = v
						}
						return m, nil
					}
				}
				if len(args)%2 != 0 {
					return nil, fmt.Errorf("expected even number of arguments to Map.of (k1, v1, k2, v2, ...) or a single Object, got %d", len(args))
				}
				m := &MapVal{Entries: make(map[string]Value, len(args)/2), Order: nil}
				for i := 0; i < len(args); i += 2 {
					k, ok := args[i].(*StringVal)
					if !ok {
						return nil, fmt.Errorf("expected String key for Map.of, got %s at position %d", args[i].Type(), i)
					}
					if _, exists := m.Entries[k.V]; !exists {
						m.Order = append(m.Order, k.V)
					}
					m.Entries[k.V] = args[i+1]
				}
				return m, nil
			}},
		},
	})
	interp.env.Set("Math", &ObjectVal{
		TypeName: "Math",
		Fields: map[string]Value{
			"PI": &FloatVal{V: math.Pi},
			"E":  &FloatVal{V: math.E},
		},
	})
	interp.env.Set("env", &BuiltinVal{Name: "env", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("env() takes 1 argument, got %d", len(args))
		}
		key, ok := args[0].(*StringVal)
		if !ok {
			return nil, fmt.Errorf("env() requires String argument")
		}
		val := os.Getenv(key.V)
		if val == "" {
			if _, exists := os.LookupEnv(key.V); !exists {
				return &NilVal{}, nil
			}
		}
		return withLabels(&StringVal{V: val}, LabelPrivate), nil
	}})
	interp.env.Set("args", &BuiltinVal{Name: "args", Fn: func(_ []Value) (Value, error) {
		elems := make([]Value, len(interp.scriptArgs))
		for i, a := range interp.scriptArgs {
			elems[i] = &StringVal{V: a}
		}
		return &ListVal{Elements: elems}, nil
	}})
	interp.env.Set("define_tool", &BuiltinVal{Name: "define_tool", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return makeErrResult("define_tool_bad_args",
				fmt.Sprintf("define_tool(source) takes 1 argument, got %d", len(args))), nil
		}
		s, ok := args[0].(*StringVal)
		if !ok {
			return makeErrResult("define_tool_bad_args", "source must be a String"), nil
		}
		l := lexer.New(s.V)
		p := parser.New(l)
		prog := p.ParseProgram()
		if errs := p.Errors(); len(errs) > 0 {
			return makeErrResult("define_tool_parse_failed", strings.Join(errs, "; ")), nil
		}
		if refusal := interp.refuseMintedTools(prog); refusal != nil {
			return refusal, nil
		}
		var registered []Value
		for _, stmt := range prog.Statements {
			switch d := stmt.(type) {
			case *parser.ObjectDecl:
				interp.objectDecls[d.Name] = d
			case *parser.EnumDecl:
				interp.enumDecls[d.Name] = d
			case *parser.ToolDecl:
				d.Minted = true
				interp.toolDecls[d.Name] = d
				registered = append(registered, &StringVal{V: d.Name})
			}
		}
		return &ListVal{Elements: registered}, nil
	}})

	interp.env.Set("degraded", &BuiltinVal{Name: "degraded", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return &BoolVal{V: false}, nil
		}
		obj, ok := args[0].(*ObjectVal)
		if !ok {
			return &BoolVal{V: false}, nil
		}
		return &BoolVal{V: obj.TypeName == "Degraded"}, nil
	}})

	interp.env.Set("agent_circuit_reset", &BuiltinVal{Name: "agent_circuit_reset", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return &BoolVal{V: false}, nil
		}
		name, ok := args[0].(*StringVal)
		if !ok {
			return &BoolVal{V: false}, nil
		}
		decl, ok := interp.agentDecls[name.V]
		if !ok {
			return &BoolVal{V: false}, nil
		}
		interp.circuitMu.Lock()
		b, exists := interp.circuitBreakers[decl]
		interp.circuitMu.Unlock()
		if !exists {
			return &BoolVal{V: false}, nil
		}
		b.reset()
		return &BoolVal{V: true}, nil
	}})

	interp.env.Set("set_approval_handler", &BuiltinVal{Name: "set_approval_handler", Fn: func(args []Value) (Value, error) {
		if len(args) != 1 {
			return &BoolVal{V: false}, nil
		}
		fn, ok := args[0].(*FunctionVal)
		if !ok {
			return &BoolVal{V: false}, nil
		}
		interp.approvalMu.Lock()
		interp.approvalHandler = fn
		interp.approvalMu.Unlock()
		return &BoolVal{V: true}, nil
	}})

	interp.env.Set("mcp_notify", &BuiltinVal{Name: "mcp_notify", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return makeErrResult("mcp_notify_bad_args",
				fmt.Sprintf("mcp_notify(method, payload) takes 2 arguments, got %d", len(args))), nil
		}
		method, ok := args[0].(*StringVal)
		if !ok {
			return makeErrResult("mcp_notify_bad_args", "method must be a String"), nil
		}
		if err := interp.emitToMCP(method.V, args[1]); err != nil {
			return makeErrResult(err.Error(), err.Error()), nil
		}
		return makeOkResult(&NilVal{}), nil
	}})

	supervisorNS := &ObjectVal{
		TypeName: "Supervisor",
		Fields:   map[string]Value{},
	}
	supervisorNS.Fields["new"] = &BuiltinVal{Name: "Supervisor.new", Fn: func(args []Value) (Value, error) {
		if len(args) < 1 {
			return makeErrResult("supervisor_bad_args",
				"Supervisor.new(names, strategy, max_restarts, window_seconds) requires at least 1 argument"), nil
		}
		nameList, ok := args[0].(*ListVal)
		if !ok {
			return makeErrResult("supervisor_bad_args",
				"first argument must be a list of actor/agent name strings"), nil
		}
		strategy := OneForOne
		if len(args) >= 2 {
			s, ok := args[1].(*StringVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "strategy must be a String"), nil
			}
			switch s.V {
			case "one_for_one":
				strategy = OneForOne
			case "one_for_all":
				strategy = OneForAll
			case "rest_for_one":
				strategy = RestForOne
			default:
				return makeErrResult("supervisor_bad_args", "unknown strategy: "+s.V), nil
			}
		}
		maxRestarts := 3
		if len(args) >= 3 {
			n, ok := args[2].(*IntVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "max_restarts must be an Int"), nil
			}
			maxRestarts = int(n.V)
		}
		windowSeconds := 60
		if len(args) >= 4 {
			n, ok := args[3].(*IntVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "window_seconds must be an Int"), nil
			}
			windowSeconds = int(n.V)
		}

		specs := make([]ChildSpec, 0, len(nameList.Elements))
		childNames := make([]string, 0, len(nameList.Elements))
		for _, elem := range nameList.Elements {
			name, ok := elem.(*StringVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "child names must be Strings"), nil
			}
			if decl, exists := interp.actorDecls[name.V]; exists {
				specs = append(specs, ChildSpec{Name: name.V, ActorDecl: decl})
			} else if decl, exists := interp.agentDecls[name.V]; exists {
				specs = append(specs, ChildSpec{Name: name.V, AgentDecl: decl})
			} else {
				return makeErrResult("supervisor_bad_args",
					"unknown actor or agent: "+name.V), nil
			}
			childNames = append(childNames, name.V)
		}

		sup := NewSupervisor(interp, SupervisorConfig{
			Strategy:      strategy,
			MaxRestarts:   maxRestarts,
			WindowSeconds: windowSeconds,
		}, specs)
		return &SupervisorVal{Sup: sup, ChildNames: childNames, interp: interp}, nil
	}}
	interp.env.Set("Supervisor", supervisorNS)

	interp.env.Set("supervise_agents", &BuiltinVal{Name: "supervise_agents", Fn: func(args []Value) (Value, error) {
		if len(args) < 1 {
			return makeErrResult("supervisor_bad_args", "supervise_agents(names, strategy, max_restarts, window_seconds) requires at least 1 argument"), nil
		}
		nameList, ok := args[0].(*ListVal)
		if !ok {
			return makeErrResult("supervisor_bad_args", "first argument must be a list of agent name strings"), nil
		}
		strategy := OneForOne
		if len(args) >= 2 {
			s, ok := args[1].(*StringVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "strategy must be a String"), nil
			}
			switch s.V {
			case "one_for_one":
				strategy = OneForOne
			case "one_for_all":
				strategy = OneForAll
			case "rest_for_one":
				strategy = RestForOne
			default:
				return makeErrResult("supervisor_bad_args", "unknown strategy: "+s.V), nil
			}
		}
		maxRestarts := 3
		if len(args) >= 3 {
			n, ok := args[2].(*IntVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "max_restarts must be an Int"), nil
			}
			maxRestarts = int(n.V)
		}
		windowSeconds := 60
		if len(args) >= 4 {
			n, ok := args[3].(*IntVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "window_seconds must be an Int"), nil
			}
			windowSeconds = int(n.V)
		}

		specs := make([]ChildSpec, 0, len(nameList.Elements))
		for _, elem := range nameList.Elements {
			name, ok := elem.(*StringVal)
			if !ok {
				return makeErrResult("supervisor_bad_args", "agent names must be Strings"), nil
			}
			decl, exists := interp.agentDecls[name.V]
			if !exists {
				return makeErrResult("supervisor_bad_args", "unknown agent: "+name.V), nil
			}
			specs = append(specs, ChildSpec{
				Name:      name.V,
				AgentDecl: decl,
			})
		}

		sup := NewSupervisor(interp, SupervisorConfig{
			Strategy:      strategy,
			MaxRestarts:   maxRestarts,
			WindowSeconds: windowSeconds,
		}, specs)
		if err := sup.Start(); err != nil {
			return makeErrResult("supervisor_start_failed", err.Error()), nil
		}

		result := &MapVal{Entries: make(map[string]Value)}
		refs := sup.Children()
		for i, child := range specs {
			result.Entries[child.Name] = refs[i]
			result.Order = append(result.Order, child.Name)
		}
		return result, nil
	}})

	interp.env.Set("with_capability", &BuiltinVal{Name: "with_capability", Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return makeErrResult("capability_bad_args",
				fmt.Sprintf("with_capability(name, fn) takes 2 arguments, got %d", len(args))), nil
		}
		name, ok := args[0].(*StringVal)
		if !ok {
			return makeErrResult("capability_bad_args", "with_capability name must be a String"), nil
		}
		if _, declared := interp.capabilityDecls[name.V]; !declared {
			return makeErrResult("capability_undeclared",
				"with_capability: capability '"+name.V+"' is not declared"), nil
		}
		switch args[1].(type) {
		case *FunctionVal, *BuiltinVal:
		default:
			return makeErrResult("capability_bad_args", "with_capability body must be a function"), nil
		}
		interp.capabilityStack = append(interp.capabilityStack, name.V)
		defer func() {
			interp.capabilityStack = interp.capabilityStack[:len(interp.capabilityStack)-1]
		}()
		return interp.applyCallback(args[1], nil), nil
	}})
}

func (interp *Interpreter) hasCapability(name string) bool {
	return slices.Contains(interp.capabilityStack, name)
}

func (interp *Interpreter) checkToolCapability(name string, decl *parser.ToolDecl, argLabels Label) Value {
	caps := decl.Capabilities
	if len(caps) == 0 && decl.Capability != "" {
		caps = []string{decl.Capability}
	}
	missing := ""
	for _, c := range caps {
		if !interp.hasCapability(c) {
			missing = c
			break
		}
	}
	if missing != "" {
		interp.metricCounterInc("yoru_agent_tool_denials_total", "reason", "capability_denied")
	}
	if interp.auditTrail != nil {
		e := interp.buildAuditEntry(name, decl, caps, missing)
		e.ArgLabels = argLabels.Names()
		interp.appendTrail(e)
	}
	if missing != "" {
		return makeErrResult("capability_denied",
			"tool '"+name+"' requires capability '"+missing+"'")
	}
	return nil
}

func (interp *Interpreter) buildAuditEntry(name string, decl *parser.ToolDecl, caps []string, missing string) audit.Entry {
	available := make([]string, 0, len(interp.toolDecls))
	for n := range interp.toolDecls {
		available = append(available, n)
	}
	sort.Strings(available)
	decision := audit.Allowed
	if missing != "" {
		decision = audit.Denied
	}
	return audit.Entry{
		Tool:           name,
		AvailableTools: available,
		Effects:        decl.Effects,
		Capabilities:   caps,
		Decision:       decision,
		DeniedCap:      missing,
		Context:        audit.Context{Agent: interp.agentName, GrantedCaps: append([]string(nil), interp.capabilityStack...)},
	}
}

func (interp *Interpreter) SetAuditTrail(t *audit.Trail) { interp.auditTrail = t }

func (interp *Interpreter) AuditTrail() *audit.Trail { return interp.auditTrail }

type constructFrame struct {
	kind           string
	name           string
	allowedEffects map[string]bool
	allowedFlows   map[string]Label
}

func (interp *Interpreter) BindManifest(m *manifest.Manifest) {
	effects := make(map[string]map[string]bool, len(m.Constructs))
	names := make(map[string]bool, len(m.Constructs))
	for _, c := range m.Constructs {
		set := make(map[string]bool, len(c.Effects))
		for _, e := range c.Effects {
			set[e] = true
		}
		effects[c.Name] = set
		names[c.Name] = true
	}
	interp.manifestEffects = effects
	interp.manifestConstructs = names
	interp.manifestFlows = grantFlowTable(m.Capabilities)
	if m.MCPPins != nil {
		interp.imports().signedPins = m.MCPPins
	}
	interp.enforceManifest = true
}

func (interp *Interpreter) enterToolFrame(name string, decl *parser.ToolDecl) func() {
	if !interp.enforceManifest {
		return func() {}
	}
	var frameEffects map[string]bool
	if decl.Minted {
		frameEffects = make(map[string]bool, len(decl.Effects))
		for _, e := range decl.Effects {
			frameEffects[e] = true
		}
	} else if !decl.Ungoverned && (decl.EffectsDeclared || len(decl.Capabilities) > 0) {
		allowed, hasEntry := interp.manifestEffects[name]
		if !hasEntry {
			interp.recordManifestFault(name, "")
			panic(fmt.Sprintf("runtime error: governed tool '%s' has no manifest entry", name))
		}
		frameEffects = allowed
	}
	interp.constructScope = append(interp.constructScope, constructFrame{
		kind: "tool", name: name, allowedEffects: frameEffects, allowedFlows: interp.grantedFlows(decl),
	})
	return func() { interp.constructScope = interp.constructScope[:len(interp.constructScope)-1] }
}

func (interp *Interpreter) BuildManifest() *manifest.Manifest {
	prog := &parser.Program{}
	for _, d := range interp.toolDecls {
		prog.Statements = append(prog.Statements, d)
	}
	for _, d := range interp.agentDecls {
		prog.Statements = append(prog.Statements, d)
	}
	for _, d := range interp.pipelineDecls {
		prog.Statements = append(prog.Statements, d)
	}
	for _, d := range interp.serviceDecls {
		prog.Statements = append(prog.Statements, d)
	}
	for _, d := range interp.capabilityDecls {
		prog.Statements = append(prog.Statements, d)
	}
	return manifest.FromProgram(prog)
}

func (interp *Interpreter) enterConstructFrame(kind, name string, declared []string) func() {
	if !interp.enforceManifest || len(declared) == 0 {
		return func() {}
	}
	allowed, hasEntry := interp.manifestEffects[name]
	if !hasEntry {
		interp.recordManifestFault(name, "")
		panic(fmt.Sprintf("runtime error: governed %s '%s' has no manifest entry", kind, name))
	}
	interp.constructScope = append(interp.constructScope, constructFrame{
		kind: kind, name: name, allowedEffects: allowed,
	})
	return func() { interp.constructScope = interp.constructScope[:len(interp.constructScope)-1] }
}

func (interp *Interpreter) CallGovernedHandler(fn *FunctionVal, args map[string]Value, service string, declared []string) (Value, error) {
	child := interp.cloneForChild(newCallEnv(fn))
	child.registerBuiltins()
	defer child.enterConstructFrame("service", service, declared)()

	for _, param := range fn.Params {
		if val, ok := args[param.Name]; ok {
			child.env.Set(param.Name, val)
		}
	}
	result := child.evalBlock(fn.Body)
	if rs, ok := result.(*ReturnSignal); ok {
		return rs.Value, nil
	}
	return result, nil
}

func (interp *Interpreter) enforceEffectAllowed(effect string) {
	if !interp.enforceManifest {
		return
	}
	for i := len(interp.constructScope) - 1; i >= 0; i-- {
		frame := interp.constructScope[i]
		if frame.allowedEffects == nil {
			continue
		}
		if !frame.allowedEffects[effect] {
			interp.recordManifestFault(frame.name, effect)
			panic(fmt.Sprintf("runtime error: %s '%s' performed effect '%s' not in its manifest",
				frame.kind, frame.name, effect))
		}
	}
}

func (interp *Interpreter) recordManifestFault(construct, effect string) {
	if interp.auditTrail == nil {
		return
	}
	e := audit.Entry{
		Tool:     construct,
		Decision: audit.Denied,
		Context:  audit.Context{Agent: interp.agentName, GrantedCaps: append([]string(nil), interp.capabilityStack...)},
	}
	if effect != "" {
		e.Effects = []string{effect}
	}
	interp.appendTrail(e)
}

func (interp *Interpreter) ApplyCallback(fn Value, args []Value) Value {
	return interp.applyCallback(fn, args)
}

func (interp *Interpreter) applyCallback(fn Value, args []Value) Value {
	switch f := fn.(type) {
	case *FunctionVal:
		if f.caller != nil && f.caller != interp {
			return f.caller.applyCallback(f, args)
		}
		bound := bindArguments(f, make([]string, len(args)), args)
		callerLine, callerCol := interp.curPosition()
		prev := interp.env
		interp.env = newCallEnv(f)
		if f.Self != nil {
			interp.env.SetImmutable("self", f.Self)
		}
		for _, p := range callableParams(f) {
			val, ok := bound[p.Name]
			if !ok {
				val = interp.evalExpression(p.Default)
			}
			interp.env.SetImmutable(p.Name, val)
		}
		result := interp.evalBlock(f.Body)
		interp.env = prev
		interp.setCurPosition(callerLine, callerCol)
		if rs, ok := result.(*ReturnSignal); ok {
			checkTryPropagation(f, rs)
			return rs.Value
		}
		return result
	case *BuiltinVal:
		return interp.applyBuiltin(f, args)
	default:
		panic("runtime error: not a callable value")
	}
}

func (interp *Interpreter) registerBuiltinEnums() {
	interp.enumDecls["Option"] = &parser.EnumDecl{
		Name: "Option",
		Variants: []parser.EnumVariant{
			{Name: "Some", Fields: []parser.Field{{Name: "value"}}},
			{Name: "None"},
		},
	}
	interp.enumDecls["Result"] = &parser.EnumDecl{
		Name: "Result",
		Variants: []parser.EnumVariant{
			{Name: "Ok", Fields: []parser.Field{{Name: "value"}}},
			{Name: "Err", Fields: []parser.Field{{Name: "error"}}},
		},
	}
}

func (interp *Interpreter) evalStatement(stmt parser.Statement) Value {
	switch s := stmt.(type) {
	case *parser.LetStatement:
		val := interp.evalExpression(s.Value)
		if rs, ok := val.(*ReturnSignal); ok {
			return rs
		}
		val = interp.maybeCoerceByLetAnnotation(s.TypeExpr, val)
		interp.env.SetImmutable(s.Name, val)
		return val
	case *parser.MutStatement:
		val := interp.evalExpression(s.Value)
		if rs, ok := val.(*ReturnSignal); ok {
			return rs
		}
		interp.env.Set(s.Name, val)
		return val
	case *parser.ReturnStatement:
		val := interp.evalExpression(s.Value)
		return &ReturnSignal{Value: val}
	case *parser.BreakStatement:
		return &BreakSignal{}
	case *parser.ContinueStatement:
		return &ContinueSignal{}
	case *parser.ExpressionStatement:
		return interp.evalExpression(s.Expression)
	case *parser.FnDecl:
		return nil
	case *parser.ObjectDecl:
		return nil
	case *parser.EnumDecl:
		return nil
	case *parser.ActorDecl:
		return nil
	case *parser.PipelineDecl:
		return nil
	case *parser.ToolDecl:
		return nil
	case *parser.AgentDecl:
		return nil
	case *parser.EvalDecl:
		return nil
	case *parser.MCPImportDecl:
		return nil
	case *parser.MCPDecl:
		return nil
	case *parser.ServiceDecl:
		return nil
	case *parser.ProtocolDecl:
		return nil
	case *parser.ImplDecl:
		return nil
	case *parser.EffectDecl:
		return nil
	case *parser.ImportStatement:
		return nil
	case *parser.LetDestructureStatement:
		return interp.evalLetDestructure(s)
	case *parser.ExportStatement:
		return interp.evalStatement(s.Inner)
	case *parser.TypeAliasDecl:
		return nil
	case *parser.TriggerDecl:
		return nil
	case *parser.EmitStatement:
		return interp.evalEmitStatement(s)
	}
	return &NilVal{}
}

func (interp *Interpreter) EvalExpressionPublic(expr parser.Expression) Value {
	return interp.evalExpression(expr)
}

func (interp *Interpreter) evalExpression(expr parser.Expression) Value {
	if expr == nil {
		return &NilVal{}
	}

	switch e := expr.(type) {
	case *parser.IntegerLiteral:
		return &IntVal{V: e.Value}
	case *parser.FloatLiteral:
		return &FloatVal{V: e.Value}
	case *parser.StringLiteral:
		return &StringVal{V: e.Value}
	case *parser.BooleanLiteral:
		return &BoolVal{V: e.Value}
	case *parser.NilLiteral:
		return &NilVal{}
	case *parser.LeadingDotExpression:
		return interp.evalLeadingDot(e)
	case *parser.Identifier:
		return interp.evalIdentifier(e)
	case *parser.SelfExpression:
		if val, ok := interp.env.Get("self"); ok {
			return val
		}
		return &NilVal{}
	case *parser.PrefixExpression:
		return interp.evalPrefix(e)
	case *parser.InfixExpression:
		return interp.evalInfix(e)
	case *parser.AssignmentExpression:
		return interp.evalAssignment(e)
	case *parser.IfExpression:
		return interp.evalIf(e)
	case *parser.BlockExpression:
		return interp.evalBlockScoped(e)
	case *parser.MatchExpression:
		return interp.evalMatch(e)
	case *parser.CallExpression:
		return interp.evalCall(e)
	case *parser.FieldAccessExpression:
		return interp.evalFieldAccess(e)
	case *parser.IndexExpression:
		return interp.evalIndex(e)
	case *parser.ListLiteral:
		return interp.evalList(e)
	case *parser.ObjectLiteral:
		return interp.evalObjectLiteral(e)
	case *parser.LambdaExpression:
		return interp.evalLambda(e)
	case *parser.SpawnExpression:
		return interp.evalSpawn(e)
	case *parser.HandleExpression:
		return interp.evalHandle(e)
	case *parser.ForInExpression:
		return interp.evalForIn(e)
	case *parser.WhileExpression:
		return interp.evalWhile(e)
	case *parser.PostfixExpression:
		return interp.evalPostfix(e)
	case *parser.SuperExpression:
		return interp.evalSuper()
	case *parser.SpreadExpression:
		return &NilVal{}
	}

	return &NilVal{}
}

func (interp *Interpreter) evalIdentifier(ident *parser.Identifier) Value {
	if v, ok := interp.resolveIdentifier(ident); ok {
		return v
	}
	panic(fmt.Sprintf("runtime error: undefined variable '%s'", ident.Value))
}

func (interp *Interpreter) resolveIdentifier(ident *parser.Identifier) (Value, bool) {
	v := interp.resolveIdentifierOrNil(ident)
	if _, isNil := v.(*NilVal); isNil {
		if _, defined := interp.env.Get(ident.Value); !defined {
			return nil, false
		}
	}
	return v, true
}

func (interp *Interpreter) resolveIdentifierOrNil(ident *parser.Identifier) Value {
	if interp.runtimeEffects[ident.Value] {
		return &EffectNamespaceVal{Name: ident.Value}
	}
	if val, ok := interp.env.Get(ident.Value); ok {
		return val
	}
	if _, ok := interp.toolDecls[ident.Value]; ok {
		return &ToolVal{Name: ident.Value, interp: interp}
	}
	if _, ok := interp.enumDecls[ident.Value]; ok {
		return &StringVal{V: "__enum__" + ident.Value}
	}
	if _, ok := interp.pipelineDecls[ident.Value]; ok {
		return &ObjectVal{
			TypeName: "__pipeline__",
			Fields: map[string]Value{
				"__name__": &StringVal{V: ident.Value},
			},
		}
	}
	return &NilVal{}
}

func (interp *Interpreter) evalPrefix(expr *parser.PrefixExpression) Value {
	right := interp.evalExpression(expr.Right)
	return withLabels(evalPrefixOp(expr.Operator, right), labelsOf(right))
}

func evalPrefixOp(operator string, right Value) Value {
	switch operator {
	case "!":
		if b, ok := right.(*BoolVal); ok {
			return &BoolVal{V: !b.V}
		}
		panic(fmt.Sprintf("runtime error: operator '!' requires Bool, got %s", right.Type()))
	case "-":
		switch v := right.(type) {
		case *IntVal:
			if v.V == math.MinInt64 {
				panic("runtime error: integer overflow in unary '-'")
			}
			return &IntVal{V: -v.V}
		case *FloatVal:
			return &FloatVal{V: -v.V}
		}
		panic(fmt.Sprintf("runtime error: operator '-' requires Int or Float, got %s", right.Type()))
	}
	return &NilVal{}
}

func (interp *Interpreter) evalPostfix(expr *parser.PostfixExpression) Value {
	if expr.Operator == "?" {
		val := interp.evalExpression(expr.Left)
		if rs, ok := val.(*ReturnSignal); ok {
			return rs
		}
		ev, ok := val.(*EnumVal)
		if !ok || (ev.TypeName != "Result" && ev.TypeName != "Option") {
			return val
		}
		if ev.Variant == "Ok" || ev.Variant == "Some" {
			return ev.Fields["value"]
		}
		return &ReturnSignal{Value: val, Try: true}
	}
	return &NilVal{}
}

func (interp *Interpreter) evalInfix(expr *parser.InfixExpression) Value {
	if expr.Operator == "<-" {
		return interp.evalSend(expr)
	}

	if expr.Operator == "??" {
		left := interp.evalExpression(expr.Left)
		if rs, ok := left.(*ReturnSignal); ok {
			return rs
		}
		if ev, ok := left.(*EnumVal); ok {
			if ev.TypeName == "Result" && ev.Variant == "Ok" {
				return ev.Fields["value"]
			}
			if ev.TypeName == "Result" && ev.Variant == "Err" {
				return interp.evalExpression(expr.Right)
			}
			if ev.TypeName == "Option" && ev.Variant == "Some" {
				return ev.Fields["value"]
			}
			if ev.TypeName == "Option" && ev.Variant == "None" {
				return interp.evalExpression(expr.Right)
			}
		}
		if _, ok := left.(*NilVal); ok {
			return interp.evalExpression(expr.Right)
		}
		return left
	}

	left := interp.evalExpression(expr.Left)
	if rs, ok := left.(*ReturnSignal); ok {
		return rs
	}

	if expr.Operator == "&&" || expr.Operator == "||" {
		shortCircuit := expr.Operator == "||"
		lb, ok := left.(*BoolVal)
		if ok && lb.V == shortCircuit {
			return withLabels(&BoolVal{V: shortCircuit}, labelsOf(left))
		}
		right := interp.evalExpression(expr.Right)
		if rs, isReturn := right.(*ReturnSignal); isReturn {
			return rs
		}
		rb, rok := right.(*BoolVal)
		if !ok || !rok {
			panic(fmt.Sprintf("runtime error: operator '%s' requires Bool operands, got %s and %s", expr.Operator, left.Type(), right.Type()))
		}
		return withLabels(&BoolVal{V: rb.V}, labelsOf(left)|labelsOf(right))
	}

	right := interp.evalExpression(expr.Right)
	if rs, ok := right.(*ReturnSignal); ok {
		return rs
	}
	return deepLabel(interp.evalBinary(expr, left, right), labelsOf(left)|labelsOf(right))
}

func (interp *Interpreter) evalBinary(expr *parser.InfixExpression, left, right Value) Value {

	if li, ok := left.(*IntVal); ok {
		if ri, ok := right.(*IntVal); ok {
			return interp.evalIntInfix(expr.Operator, li.V, ri.V)
		}
	}

	if lf, ok := left.(*FloatVal); ok {
		if rf, ok := right.(*FloatVal); ok {
			return interp.evalFloatInfix(expr.Operator, lf.V, rf.V)
		}
	}

	if lb, ok := left.(*BytesVal); ok {
		if rb, ok := right.(*BytesVal); ok {
			if expr.Operator == "+" {
				combined := make([]byte, len(lb.V)+len(rb.V))
				copy(combined, lb.V)
				copy(combined[len(lb.V):], rb.V)
				return &BytesVal{V: combined}
			}
			if expr.Operator == "==" {
				return &BoolVal{V: lb.Equals(rb)}
			}
			if expr.Operator == "!=" {
				return &BoolVal{V: !lb.Equals(rb)}
			}
		}
	}

	if ls, ok := left.(*StringVal); ok {
		if rs, ok := right.(*StringVal); ok {
			switch expr.Operator {
			case "+":
				return &StringVal{V: ls.V + rs.V}
			case "==":
				return &BoolVal{V: ls.V == rs.V}
			case "!=":
				return &BoolVal{V: ls.V != rs.V}
			case "<":
				return &BoolVal{V: ls.V < rs.V}
			case ">":
				return &BoolVal{V: ls.V > rs.V}
			case "<=":
				return &BoolVal{V: ls.V <= rs.V}
			case ">=":
				return &BoolVal{V: ls.V >= rs.V}
			}
		}
	}

	if lb, ok := left.(*BoolVal); ok {
		if rb, ok := right.(*BoolVal); ok {
			if expr.Operator == "==" {
				return &BoolVal{V: lb.V == rb.V}
			}
			if expr.Operator == "!=" {
				return &BoolVal{V: lb.V != rb.V}
			}
		}
	}

	if expr.Operator != "==" && expr.Operator != "!=" {
		_, lTok := left.(*TokenVal)
		_, rTok := right.(*TokenVal)
		if lTok || rTok {
			return makeErrResult("token_concat_invalid",
				"a Token cannot be concatenated or interpolated — attach it to a request via Cred.fetch_authed or a header map")
		}
		_, lSec := left.(*SecretVal)
		_, rSec := right.(*SecretVal)
		if lSec || rSec {
			return makeErrResult("secret_use_invalid",
				"a Secret cannot participate in string operations")
		}
	}

	if expr.Operator == "==" {
		return &BoolVal{V: left.Equals(right)}
	}
	if expr.Operator == "!=" {
		return &BoolVal{V: !left.Equals(right)}
	}

	panic(fmt.Sprintf("runtime error: cannot apply '%s' to %s and %s", expr.Operator, left.Type(), right.Type()))
}

func (interp *Interpreter) evalIntInfix(op string, l, r int64) Value {
	switch op {
	case "+":
		return &IntVal{V: checkedAdd(l, r, "+")}
	case "-":
		return &IntVal{V: checkedSub(l, r, "-")}
	case "*":
		return &IntVal{V: checkedMul(l, r)}
	case "/":
		if r == 0 {
			panic("runtime error: integer division by zero")
		}
		if l == math.MinInt64 && r == -1 {
			panic(intOverflow("/"))
		}
		return &IntVal{V: l / r}
	case "%":
		if r == 0 {
			panic("runtime error: integer modulo by zero")
		}
		return &IntVal{V: l % r}
	case "<":
		return &BoolVal{V: l < r}
	case ">":
		return &BoolVal{V: l > r}
	case "<=":
		return &BoolVal{V: l <= r}
	case ">=":
		return &BoolVal{V: l >= r}
	case "==":
		return &BoolVal{V: l == r}
	case "!=":
		return &BoolVal{V: l != r}
	}
	return &NilVal{}
}

func checkSortable(elems []Value) error {
	if len(elems) == 0 {
		return nil
	}
	first := elems[0].Type()
	switch elems[0].(type) {
	case *IntVal, *FloatVal, *StringVal:
	default:
		return fmt.Errorf("sort() requires elements of one type (Int, Float or String), got %s", first)
	}
	for _, e := range elems[1:] {
		if e.Type() != first {
			return fmt.Errorf("sort() requires elements of one type (Int, Float or String), got %s and %s", first, e.Type())
		}
	}
	return nil
}

func hexProblem(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return fmt.Sprintf("bad character %q at index %d", rune(c), i)
		}
	}
	return "odd length"
}

func pickNumber(name string, a, b Value) (Value, error) {
	keepFirst := func(cmp int) bool { return (name == "min") == (cmp <= 0) || cmp == 0 }
	if ai, ok := a.(*IntVal); ok {
		if bi, ok := b.(*IntVal); ok {
			if keepFirst(cmpOrdered(ai.V, bi.V)) {
				return ai, nil
			}
			return bi, nil
		}
	}
	if af, ok := a.(*FloatVal); ok {
		if bf, ok := b.(*FloatVal); ok {
			if keepFirst(cmpOrdered(af.V, bf.V)) {
				return af, nil
			}
			return bf, nil
		}
	}
	return nil, fmt.Errorf("%s() requires two Int or two Float arguments, got %s and %s", name, a.Type(), b.Type())
}

func cmpOrdered[T int64 | float64](x, y T) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

func intOverflow(op string) string {
	return fmt.Sprintf("runtime error: integer overflow in '%s'", op)
}

func checkedAdd(l, r int64, op string) int64 {
	sum := l + r
	if (l > 0 && r > 0 && sum < 0) || (l < 0 && r < 0 && sum >= 0) {
		panic(intOverflow(op))
	}
	return sum
}

func checkedSub(l, r int64, op string) int64 {
	diff := l - r
	if (l >= 0 && r < 0 && diff < 0) || (l < 0 && r > 0 && diff >= 0) {
		panic(intOverflow(op))
	}
	return diff
}

func checkedMul(l, r int64) int64 {
	if l == 0 || r == 0 {
		return 0
	}
	product := l * r
	if product/r != l || (l == -1 && r == math.MinInt64) || (r == -1 && l == math.MinInt64) {
		panic(intOverflow("*"))
	}
	return product
}

func (interp *Interpreter) evalFloatInfix(op string, l, r float64) Value {
	switch op {
	case "+":
		return &FloatVal{V: l + r}
	case "-":
		return &FloatVal{V: l - r}
	case "*":
		return &FloatVal{V: l * r}
	case "/":
		if r == 0 {
			panic("runtime error: float division by zero")
		}
		return &FloatVal{V: l / r}
	case "%":
		if r == 0 {
			panic("runtime error: float modulo by zero")
		}
		return &FloatVal{V: math.Mod(l, r)}
	case "<":
		return &BoolVal{V: l < r}
	case ">":
		return &BoolVal{V: l > r}
	case "<=":
		return &BoolVal{V: l <= r}
	case ">=":
		return &BoolVal{V: l >= r}
	case "==":
		return &BoolVal{V: l == r}
	case "!=":
		return &BoolVal{V: l != r}
	}
	return &NilVal{}
}

func (interp *Interpreter) evalSend(expr *parser.InfixExpression) Value {
	target := interp.evalExpression(expr.Left)
	ref, ok := target.(*ActorRef)
	if !ok {
		return &NilVal{}
	}

	msg := interp.buildActorMessage(ref, expr.Right)
	ref.Mailbox <- msg
	return &NilVal{}
}

func (interp *Interpreter) buildActorMessage(ref *ActorRef, msgExpr parser.Expression) ActorMessage {
	msg := ActorMessage{Args: make(map[string]Value)}
	var callArgs []parser.CallArg
	switch r := msgExpr.(type) {
	case *parser.Identifier:
		msg.Method = r.Value
	case *parser.CallExpression:
		if ident, ok := r.Function.(*parser.Identifier); ok {
			msg.Method = ident.Value
		}
		callArgs = r.Args
	}
	decl, isActor := interp.actorDecls[ref.Name]
	if !isActor {
		for _, arg := range callArgs {
			msg.Args[arg.Name] = interp.evalExpression(arg.Value)
		}
		return msg
	}
	var rb *parser.ReceiveBlock
	for i := range decl.Receives {
		if decl.Receives[i].MessageType == msg.Method {
			rb = &decl.Receives[i]
			break
		}
	}
	if rb == nil {
		panic(fmt.Sprintf("runtime error: actor %s has no receive '%s'", decl.Name, msg.Method))
	}
	if len(callArgs) > len(rb.Params) {
		panic(fmt.Sprintf("runtime error: message '%s' expects %s, got %d", msg.Method, fmt.Sprintf("%d %s", len(rb.Params), plural(len(rb.Params), "argument", "arguments")), len(callArgs)))
	}
	for i, arg := range callArgs {
		name := arg.Name
		if name == "" {
			name = rb.Params[i].Name
		}
		idx := slices.IndexFunc(rb.Params, func(p parser.Param) bool { return p.Name == name })
		if idx < 0 {
			panic(fmt.Sprintf("runtime error: message '%s' has no parameter '%s'", msg.Method, name))
		}
		v := interp.evalExpression(arg.Value)
		switch want := rb.Params[idx].TypeExpr; want {
		case "Int", "Float", "String", "Bool":
			if v.Type() != want {
				panic(fmt.Sprintf("runtime error: argument '%s' of message '%s': expected %s, got %s", name, msg.Method, want, v.Type()))
			}
		}
		msg.Args[name] = v
	}
	for _, p := range rb.Params {
		if _, ok := msg.Args[p.Name]; ok {
			continue
		}
		if p.Default == nil {
			panic(fmt.Sprintf("runtime error: message '%s' is missing argument '%s'", msg.Method, p.Name))
		}
		msg.Args[p.Name] = interp.evalExpression(p.Default)
	}
	return msg
}

func (interp *Interpreter) evalAssignment(expr *parser.AssignmentExpression) Value {
	val := interp.evalExpression(expr.Value)

	compute := func(cur Value) Value {
		switch expr.Operator {
		case "+=":
			return interp.addValues(cur, val)
		case "-=":
			return interp.subValues(cur, val)
		}
		return val
	}

	interp.updatePlace(expr.Left, compute)

	return val
}

func (interp *Interpreter) updatePlace(target parser.Expression, compute func(Value) Value) {
	switch t := target.(type) {
	case *parser.Identifier:
		cur, ok := interp.env.Get(t.Value)
		if !ok {
			panic(fmt.Sprintf("runtime error: undefined variable '%s'", t.Value))
		}
		switch interp.env.Assign(t.Value, compute(cur)) {
		case assignImmutable:
			panic(fmt.Sprintf("runtime error: cannot assign to immutable binding '%s'", t.Value))
		case assignCaptured:
			panic(fmt.Sprintf("runtime error: cannot assign to captured binding '%s' inside a closure", t.Value))
		case assignUndefined:
			panic(fmt.Sprintf("runtime error: undefined variable '%s'", t.Value))
		}
	case *parser.IndexExpression:
		interp.updatePlace(t.Left, func(container Value) Value {
			return withElement(container, interp.evalExpression(t.Index), compute)
		})
	case *parser.SelfExpression:
		panic("runtime error: cannot assign to immutable binding 'self'")
	case *parser.FieldAccessExpression:
		if isSelfRef(t.Left) {
			if selfProxy, ok := interp.env.Get("self"); ok {
				if actor, ok := selfProxy.(*actorSelf); ok {
					cur, _ := actor.GetField(t.Field)
					actor.SetField(t.Field, compute(cur))
					return
				}
			}
		}
		interp.updatePlace(t.Left, func(container Value) Value {
			return withField(container, t.Field, compute)
		})
	default:
		panic("runtime error: invalid assignment target")
	}
}

func isSelfRef(e parser.Expression) bool {
	if _, ok := e.(*parser.SelfExpression); ok {
		return true
	}
	ident, ok := e.(*parser.Identifier)
	return ok && ident.Value == "self"
}

func withField(container Value, field string, compute func(Value) Value) Value {
	obj, ok := container.(*ObjectVal)
	if !ok {
		panic(fmt.Sprintf("runtime error: %s has no field '%s'", container.Type(), field))
	}
	cur, exists := obj.Fields[field]
	if !exists {
		panic(fmt.Sprintf("runtime error: %s has no field '%s'", obj.TypeName, field))
	}
	fields := make(map[string]Value, len(obj.Fields))
	for k, v := range obj.Fields {
		fields[k] = v
	}
	fields[field] = compute(cur)
	updated := *obj
	updated.Fields = fields
	return &updated
}

func withElement(container, idx Value, compute func(Value) Value) Value {
	switch c := container.(type) {
	case *ListVal:
		i, ok := idx.(*IntVal)
		if !ok {
			panic(fmt.Sprintf("runtime error: list index must be Int, got %s", idx.Type()))
		}
		if i.V < 0 || i.V >= int64(len(c.Elements)) {
			panic(fmt.Sprintf("runtime error: list index %d out of range (len %d)", i.V, len(c.Elements)))
		}
		elems := make([]Value, len(c.Elements))
		copy(elems, c.Elements)
		elems[i.V] = compute(elems[i.V])
		return &ListVal{Elements: elems}
	case *MapVal:
		k, ok := idx.(*StringVal)
		if !ok {
			panic(fmt.Sprintf("runtime error: map key must be String, got %s", idx.Type()))
		}
		cur, exists := c.Entries[k.V]
		if !exists {
			cur = &NilVal{}
		}
		entries := make(map[string]Value, len(c.Entries)+1)
		for kk, vv := range c.Entries {
			entries[kk] = vv
		}
		entries[k.V] = compute(cur)
		order := append([]string(nil), c.Order...)
		if !exists {
			order = append(order, k.V)
		}
		return &MapVal{Entries: entries, Order: order}
	}
	panic(fmt.Sprintf("runtime error: cannot assign to an element of %s", container.Type()))
}

func (interp *Interpreter) addValues(a, b Value) Value {
	return withLabels(addValuesRaw(a, b), labelsOf(a)|labelsOf(b))
}

func addValuesRaw(a, b Value) Value {
	if ai, ok := a.(*IntVal); ok {
		if bi, ok := b.(*IntVal); ok {
			return &IntVal{V: checkedAdd(ai.V, bi.V, "+=")}
		}
	}
	if af, ok := a.(*FloatVal); ok {
		if bf, ok := b.(*FloatVal); ok {
			return &FloatVal{V: af.V + bf.V}
		}
	}
	if as, ok := a.(*StringVal); ok {
		if bs, ok := b.(*StringVal); ok {
			return &StringVal{V: as.V + bs.V}
		}
	}
	panic(fmt.Sprintf("runtime error: cannot apply '+=' to %s and %s", a.Type(), b.Type()))
}

func (interp *Interpreter) subValues(a, b Value) Value {
	return withLabels(subValuesRaw(a, b), labelsOf(a)|labelsOf(b))
}

func subValuesRaw(a, b Value) Value {
	if ai, ok := a.(*IntVal); ok {
		if bi, ok := b.(*IntVal); ok {
			return &IntVal{V: checkedSub(ai.V, bi.V, "-=")}
		}
	}
	if af, ok := a.(*FloatVal); ok {
		if bf, ok := b.(*FloatVal); ok {
			return &FloatVal{V: af.V - bf.V}
		}
	}
	panic(fmt.Sprintf("runtime error: cannot apply '-=' to %s and %s", a.Type(), b.Type()))
}

func (interp *Interpreter) evalIf(expr *parser.IfExpression) Value {
	cond := interp.evalExpression(expr.Condition)
	b, ok := cond.(*BoolVal)
	if !ok {
		panic(fmt.Sprintf("runtime error: condition of 'if' must be Bool, got %s", cond.Type()))
	}
	if b.V {
		return interp.evalBlockScoped(expr.Consequence)
	}
	if expr.Alternative != nil {
		return interp.evalBlockScoped(expr.Alternative)
	}
	return &NilVal{}
}

func (interp *Interpreter) evalBlock(block *parser.BlockExpression) Value {
	if block == nil {
		return &NilVal{}
	}
	var result Value = &NilVal{}
	for _, stmt := range block.Statements {
		if line, col := statementLineCol(stmt); line > 0 {
			interp.setCurPosition(line, col)
		}
		result = interp.evalStatement(stmt)
		switch result.(type) {
		case *ReturnSignal, *BreakSignal, *ContinueSignal:
			return result
		}
	}
	return result
}

func (interp *Interpreter) evalBlockScoped(block *parser.BlockExpression) Value {
	prev := interp.env
	interp.env = NewEnclosedEnvironment(interp.env)
	result := interp.evalBlock(block)
	interp.env = prev
	return result
}

func (interp *Interpreter) evalMatch(expr *parser.MatchExpression) Value {
	subject := interp.evalExpression(expr.Subject)

	for _, arm := range expr.Arms {
		matched, bindings := interp.matchPattern(subject, arm.Pattern)
		if !matched {
			continue
		}
		prev := interp.env
		interp.env = NewEnclosedEnvironment(interp.env)
		for k, v := range bindings {
			interp.env.SetImmutable(k, v)
		}
		if arm.Guard != nil {
			cond := interp.evalExpression(arm.Guard)
			interp.env = prev
			b, ok := cond.(*BoolVal)
			if !ok {
				panic(fmt.Sprintf("runtime error: match guard must be Bool, got %s", cond.Type()))
			}
			if !b.V {
				continue
			}
			interp.env = NewEnclosedEnvironment(prev)
			for k, v := range bindings {
				interp.env.SetImmutable(k, v)
			}
		}
		result := interp.evalExpression(arm.Body)
		interp.env = prev
		return result
	}
	panic(fmt.Sprintf("runtime error: match expression matched no arm for %s", subject.Type()))
}

func (interp *Interpreter) matchPattern(subject Value, pat parser.MatchPattern) (bool, map[string]Value) {
	bindings := make(map[string]Value)

	switch pat.Kind {
	case "wildcard":
		return true, bindings

	case "literal":
		switch sv := subject.(type) {
		case *IntVal:
			return fmt.Sprintf("%d", sv.V) == pat.Value, bindings
		case *FloatVal:
			return fmt.Sprintf("%g", sv.V) == pat.Value, bindings
		case *StringVal:
			return sv.V == pat.Value, bindings
		}
		return false, bindings

	case "identifier":
		if pat.Value == "nil" {
			_, isNil := subject.(*NilVal)
			return isNil, bindings
		}
		if pat.Value == "true" {
			if bv, ok := subject.(*BoolVal); ok {
				return bv.V, bindings
			}
			return false, bindings
		}
		if pat.Value == "false" {
			if bv, ok := subject.(*BoolVal); ok {
				return !bv.V, bindings
			}
			return false, bindings
		}

		if strings.Contains(pat.Value, ".") {
			if ev, ok := subject.(*EnumVal); ok {
				parts := strings.SplitN(pat.Value, ".", 2)
				return ev.TypeName == parts[0] && ev.Variant == parts[1], bindings
			}
			return false, bindings
		}

		if len(pat.Value) > 0 && pat.Value[0] >= 'A' && pat.Value[0] <= 'Z' {
			if ev, ok := subject.(*EnumVal); ok {
				return ev.Variant == pat.Value, bindings
			}
			if iv, ok := subject.(*IntVal); ok {
				return fmt.Sprintf("%d", iv.V) == pat.Value, bindings
			}
			return false, bindings
		}

		bindings[pat.Value] = subject
		return true, bindings

	case "destructure":
		ev, ok := subject.(*EnumVal)
		if !ok {
			return false, bindings
		}

		var variantMatch bool
		if strings.Contains(pat.Value, ".") {
			parts := strings.SplitN(pat.Value, ".", 2)
			variantMatch = ev.TypeName == parts[0] && ev.Variant == parts[1]
		} else {
			variantMatch = ev.Variant == pat.Value
		}

		if !variantMatch {
			return false, bindings
		}

		if decl, ok := interp.enumDecls[ev.TypeName]; ok {
			for _, variant := range decl.Variants {
				if variant.Name == ev.Variant {
					if len(pat.Bindings) > len(variant.Fields) {
						panic(fmt.Sprintf("runtime error: pattern '%s' binds %d fields but variant '%s.%s' has %d",
							pat.Value, len(pat.Bindings), ev.TypeName, ev.Variant, len(variant.Fields)))
					}
					for i, binding := range pat.Bindings {
						if i < len(variant.Fields) {
							fieldName := variant.Fields[i].Name
							if val, exists := ev.Fields[fieldName]; exists {
								bindings[binding] = val
							}
						}
					}
					break
				}
			}
		}

		return true, bindings

	case "object_destructure":
		ov, ok := subject.(*ObjectVal)
		if !ok {
			return false, bindings
		}
		if ov.TypeName != pat.Value {
			return false, bindings
		}
		for _, of := range pat.ObjectFields {
			fieldVal, exists := ov.Fields[of.Field]
			if !exists {
				return false, bindings
			}
			if of.Subpattern == nil {
				bindings[of.Field] = fieldVal
				continue
			}
			ok, sub := interp.matchPattern(fieldVal, *of.Subpattern)
			if !ok {
				return false, bindings
			}
			maps.Copy(bindings, sub)
		}
		return true, bindings
	}

	return false, bindings
}

func (interp *Interpreter) evalCall(expr *parser.CallExpression) Value {
	if fa, ok := expr.Function.(*parser.FieldAccessExpression); ok {
		if ident, ok := fa.Left.(*parser.Identifier); ok {
			if _, isEnum := interp.enumDecls[ident.Value]; isEnum {
				return interp.evalEnumConstruction(ident.Value, fa.Field, expr.Args)
			}
			if _, isObject := interp.objectDecls[ident.Value]; isObject {
				if _, shadowed := interp.env.Get(ident.Value); !shadowed {
					return interp.evalStaticMethodCall(ident.Value, fa.Field, expr.Args)
				}
			}
		}
	}

	if fa, ok := expr.Function.(*parser.FieldAccessExpression); ok {
		if fa.Field == "ask" {
			left := interp.evalExpression(fa.Left)
			if ref, ok := left.(*ActorRef); ok {
				return interp.evalActorAskFromAST(ref, expr.Args)
			}
		}
	}

	if fa, ok := expr.Function.(*parser.FieldAccessExpression); ok {
		if fa.Field == "chat" {
			left := interp.evalExpression(fa.Left)
			if ref, ok := left.(*ActorRef); ok {
				return interp.evalAgentChat(ref, expr.Args)
			}
		}
	}

	if fa, ok := expr.Function.(*parser.FieldAccessExpression); ok {
		if fa.Field == "run" {
			if ident, ok := fa.Left.(*parser.Identifier); ok {
				if _, isPipeline := interp.pipelineDecls[ident.Value]; isPipeline {
					return interp.evalPipeline(ident.Value)
				}
			}
		}
	}

	if fa, ok := expr.Function.(*parser.FieldAccessExpression); ok {
		if ident, ok := fa.Left.(*parser.Identifier); ok {
			if _, isTool := interp.toolDecls[ident.Value]; isTool {
				switch fa.Field {
				case "run":
					return interp.evalToolRun(ident.Value, expr.Args)
				case "schema":
					return interp.evalToolSchema(ident.Value)
				}
			}
		}
	}

	var fn Value
	if ident, ok := expr.Function.(*parser.Identifier); ok {
		v, found := interp.resolveIdentifier(ident)
		if !found {
			panic(fmt.Sprintf("runtime error: undefined function '%s'", ident.Value))
		}
		fn = v
	} else {
		fn = interp.evalExpression(expr.Function)
	}
	if rs, ok := fn.(*ReturnSignal); ok {
		return rs
	}

	args := make([]Value, len(expr.Args))
	for i, a := range expr.Args {
		args[i] = interp.evalExpression(a.Value)
	}

	switch f := fn.(type) {
	case *FunctionVal:
		return interp.callFunction(f, expr.Args, args)
	case *BuiltinVal:
		return interp.applyBuiltin(f, args)
	}

	if ident, ok := expr.Function.(*parser.Identifier); ok {
		if _, defined := interp.env.Get(ident.Value); !defined {
			panic(fmt.Sprintf("runtime error: undefined function '%s'", ident.Value))
		}
		panic(fmt.Sprintf("runtime error: '%s' is not a function (%s)", ident.Value, fn.Type()))
	}
	panic(fmt.Sprintf("runtime error: cannot call a value of type %s", fn.Type()))
}

func (interp *Interpreter) rootEnv() *Environment {
	root := interp.env
	for root.outer != nil {
		root = root.outer
	}
	return root
}

func (interp *Interpreter) globalNames() []string {
	root := interp.env
	for root.outer != nil {
		root = root.outer
	}
	names := make([]string, 0, len(root.store))
	for name := range root.store {
		names = append(names, name)
	}
	return names
}

func BuiltinNames() []string {
	var names []string
	for name, val := range NewInterpreter().env.store {
		if _, ok := val.(*BuiltinVal); ok && (name[0] >= 'a' && name[0] <= 'z' || name == "Ok" || name == "Err" || name == "Some") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (interp *Interpreter) callFunction(fn *FunctionVal, callArgs []parser.CallArg, args []Value) Value {
	fnEnv := newCallEnv(fn)

	if fn.Self != nil {
		fnEnv.SetImmutable("self", fn.Self)
	}

	names := make([]string, len(callArgs))
	for i, a := range callArgs {
		names[i] = a.Name
	}
	bound := bindArguments(fn, names, args)
	callerLine, callerCol := interp.curPosition()
	prev := interp.env
	interp.env = fnEnv
	for _, param := range callableParams(fn) {
		val, ok := bound[param.Name]
		if !ok {
			val = interp.evalExpression(param.Default)
		}
		fnEnv.SetImmutable(param.Name, val)
	}
	result := interp.evalBlock(fn.Body)
	interp.env = prev
	interp.setCurPosition(callerLine, callerCol)

	if rs, ok := result.(*ReturnSignal); ok {
		checkTryPropagation(fn, rs)
		return rs.Value
	}
	if _, ok := result.(*BreakSignal); ok {
		panic("runtime error: 'break' outside loop")
	}
	if _, ok := result.(*ContinueSignal); ok {
		panic("runtime error: 'continue' outside loop")
	}
	return result
}

func checkTryPropagation(fn *FunctionVal, rs *ReturnSignal) {
	if !rs.Try {
		return
	}
	rt := fn.ReturnType
	carriesNone := tryWhat(rs.Value) == "None"
	if strings.HasPrefix(rt, "Result") && !carriesNone {
		return
	}
	if strings.HasPrefix(rt, "Option") && carriesNone {
		return
	}
	if rt == "" && !fn.Declared {
		return
	}
	returns := "it returns " + rt
	if rt == "" {
		returns = "it returns nothing"
	}
	panic(fmt.Sprintf("runtime error: '?' cannot propagate %s out of '%s' (%s)%s", tryWhat(rs.Value), fn.Name, returns, tryDetail(rs.Value)))
}

func tryWhat(v Value) string {
	if ev, ok := v.(*EnumVal); ok && ev.TypeName == "Option" {
		return "None"
	}
	return "Err"
}

func tryDetail(v Value) string {
	ev, ok := v.(*EnumVal)
	if !ok || ev.TypeName != "Result" {
		return ""
	}
	payload := ev.Fields["error"]
	if obj, ok := payload.(*ObjectVal); ok {
		kind, kok := obj.Fields["kind"].(*StringVal)
		msg, mok := obj.Fields["message"].(*StringVal)
		if kok && mok {
			return ": " + kind.V + ": " + msg.V
		}
	}
	if payload == nil {
		return ""
	}
	return ": " + payload.Inspect()
}

func successResponse(status int, body Value) *ResponseVal {
	if ev, ok := body.(*EnumVal); ok && ev.TypeName == "Result" {
		if ev.Variant == "Ok" {
			return &ResponseVal{Status: status, Body: ev.Fields["value"]}
		}
		kind := Value(&StringVal{V: "internal_error"})
		if e, isObj := ev.Fields["error"].(*ObjectVal); isObj {
			if k, isStr := e.Fields["kind"].(*StringVal); isStr {
				kind = &StringVal{V: k.V}
			}
		}
		return &ResponseVal{Status: 500, Body: &ObjectVal{Fields: map[string]Value{"error": kind}}}
	}
	return &ResponseVal{Status: status, Body: body}
}

func callableParams(fn *FunctionVal) []parser.Param {
	params := make([]parser.Param, 0, len(fn.Params))
	for _, p := range fn.Params {
		if p.Name != "self" {
			params = append(params, p)
		}
	}
	return params
}

func runtimeArityText(params []parser.Param) string {
	required := 0
	for _, p := range params {
		if p.Default == nil {
			required++
		}
	}
	total := len(params)
	if required == total {
		if total == 1 {
			return "1 argument"
		}
		return fmt.Sprintf("%d arguments", total)
	}
	return fmt.Sprintf("%d to %d arguments", required, total)
}

func bindArguments(fn *FunctionVal, names []string, args []Value) map[string]Value {
	params := callableParams(fn)
	arityErr := func() string {
		return fmt.Sprintf("runtime error: function '%s' expects %s, got %d", fn.Name, runtimeArityText(params), len(args))
	}
	bound := make(map[string]Value, len(args))
	positional, named := 0, false
	for i, name := range names {
		if name == "" {
			if positional >= len(params) {
				panic(arityErr())
			}
			bound[params[positional].Name] = args[i]
			positional++
			continue
		}
		named = true
		if !slices.ContainsFunc(params, func(p parser.Param) bool { return p.Name == name }) {
			panic(fmt.Sprintf("runtime error: function '%s' has no parameter '%s'", fn.Name, name))
		}
		bound[name] = args[i]
	}
	for _, p := range params {
		if v, ok := bound[p.Name]; ok {
			switch p.TypeExpr {
			case "Int", "Float", "String", "Bool":
				if v.Type() != p.TypeExpr {
					panic(fmt.Sprintf("runtime error: argument '%s' of '%s': expected %s, got %s", p.Name, fn.Name, p.TypeExpr, v.Type()))
				}
			}
			continue
		}
		if p.Default != nil {
			continue
		}
		if named {
			panic(fmt.Sprintf("runtime error: function '%s' is missing argument '%s'", fn.Name, p.Name))
		}
		panic(arityErr())
	}
	return bound
}

func (interp *Interpreter) evalFieldAccess(expr *parser.FieldAccessExpression) Value {
	if ident, ok := expr.Left.(*parser.Identifier); ok {
		if decl, isEnum := interp.enumDecls[ident.Value]; isEnum {
			if _, shadowed := interp.env.Get(ident.Value); !shadowed {
				return interp.evalEnumConstructionFor(decl, expr.Field, nil)
			}
		}
	}

	left := interp.evalExpression(expr.Left)

	if ns, ok := left.(*EffectNamespaceVal); ok {
		interp.enforceEffectAllowed(ns.Name)
		handler, found := interp.effectStack.Resolve(ns.Name)
		if !found {
			panic(fmt.Sprintf("runtime error: effect '%s' used but no handler installed", ns.Name))
		}
		if obj, ok := handler.(*ObjectVal); ok {
			if method, exists := obj.Fields[expr.Field]; exists {
				return interp.flowWrapMethod(ns.Name, expr.Field, method)
			}
			panic(fmt.Sprintf("runtime error: handler for effect '%s' has no operation '%s'", ns.Name, expr.Field))
		}
		return &NilVal{}
	}

	if _, ok := left.(*ActorRef); ok {
		if expr.Field == "ask" {
			ref := left.(*ActorRef)
			return &BuiltinVal{Name: "__actor_ask__", Fn: func(args []Value) (Value, error) {
				_ = ref
				return &NilVal{}, nil
			}}
		}
	}

	if selfProxy, ok := left.(*actorSelf); ok {
		if val, found := selfProxy.GetField(expr.Field); found {
			return val
		}
		return &NilVal{}
	}

	if bv, ok := left.(*BytesVal); ok {
		switch expr.Field {
		case "len":
			return &BuiltinVal{Name: "Bytes.len", Fn: func(args []Value) (Value, error) {
				return &IntVal{V: int64(len(bv.V))}, nil
			}}
		case "to_string":
			return &BuiltinVal{Name: "Bytes.to_string", Fn: func(args []Value) (Value, error) {
				return &StringVal{V: string(bv.V)}, nil
			}}
		case "to_hex":
			return &BuiltinVal{Name: "Bytes.to_hex", Fn: func(args []Value) (Value, error) {
				return &StringVal{V: bv.ToHex()}, nil
			}}
		case "slice":
			return &BuiltinVal{Name: "Bytes.slice", Fn: func(args []Value) (Value, error) {
				if len(args) != 2 {
					return nil, fmt.Errorf("Bytes.slice() takes 2 arguments")
				}
				start, ok1 := args[0].(*IntVal)
				end, ok2 := args[1].(*IntVal)
				if !ok1 || !ok2 {
					return nil, fmt.Errorf("Bytes.slice() requires Int arguments")
				}
				s, e := int(start.V), int(end.V)
				if s < 0 {
					s = 0
				}
				if e > len(bv.V) {
					e = len(bv.V)
				}
				if s > e {
					return &BytesVal{V: nil}, nil
				}
				sliced := make([]byte, e-s)
				copy(sliced, bv.V[s:e])
				return &BytesVal{V: sliced}, nil
			}}
		}
		return &NilVal{}
	}

	if mv, ok := left.(*MapVal); ok {
		switch expr.Field {
		case "get":
			return &BuiltinVal{Name: "Map.get", Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Map.get() takes 1 argument")
				}
				k, ok := args[0].(*StringVal)
				if !ok {
					return nil, fmt.Errorf("Map.get() key must be String")
				}
				if v, exists := mv.Entries[k.V]; exists {
					return v, nil
				}
				return &NilVal{}, nil
			}}
		case "set":
			return &BuiltinVal{Name: "Map.set", Fn: func(args []Value) (Value, error) {
				if len(args) != 2 {
					return nil, fmt.Errorf("Map.set() takes 2 arguments")
				}
				k, ok := args[0].(*StringVal)
				if !ok {
					return nil, fmt.Errorf("Map.set() key must be String")
				}
				newEntries := make(map[string]Value, len(mv.Entries)+1)
				maps.Copy(newEntries, mv.Entries)
				newOrder := make([]string, len(mv.Order))
				copy(newOrder, mv.Order)
				if _, exists := newEntries[k.V]; !exists {
					newOrder = append(newOrder, k.V)
				}
				newEntries[k.V] = args[1]
				return &MapVal{Entries: newEntries, Order: newOrder}, nil
			}}
		case "has":
			return &BuiltinVal{Name: "Map.has", Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Map.has() takes 1 argument")
				}
				k, ok := args[0].(*StringVal)
				if !ok {
					return nil, fmt.Errorf("Map.has() key must be String")
				}
				_, exists := mv.Entries[k.V]
				return &BoolVal{V: exists}, nil
			}}
		case "delete":
			return &BuiltinVal{Name: "Map.delete", Fn: func(args []Value) (Value, error) {
				if len(args) != 1 {
					return nil, fmt.Errorf("Map.delete() takes 1 argument")
				}
				k, ok := args[0].(*StringVal)
				if !ok {
					return nil, fmt.Errorf("Map.delete() key must be String")
				}
				newEntries := make(map[string]Value, len(mv.Entries))
				for kk, vv := range mv.Entries {
					if kk != k.V {
						newEntries[kk] = vv
					}
				}
				newOrder := make([]string, 0, len(mv.Order))
				for _, key := range mv.Order {
					if key != k.V {
						newOrder = append(newOrder, key)
					}
				}
				return &MapVal{Entries: newEntries, Order: newOrder}, nil
			}}
		case "keys":
			return &BuiltinVal{Name: "Map.keys", Fn: func(args []Value) (Value, error) {
				elems := make([]Value, len(mv.Order))
				for i, k := range mv.Order {
					elems[i] = &StringVal{V: k}
				}
				return &ListVal{Elements: elems}, nil
			}}
		case "values":
			return &BuiltinVal{Name: "Map.values", Fn: func(args []Value) (Value, error) {
				elems := make([]Value, len(mv.Order))
				for i, k := range mv.Order {
					elems[i] = mv.Entries[k]
				}
				return &ListVal{Elements: elems}, nil
			}}
		case "entries":
			return &BuiltinVal{Name: "Map.entries", Fn: func(args []Value) (Value, error) {
				elems := make([]Value, len(mv.Order))
				for i, k := range mv.Order {
					elems[i] = &ListVal{Elements: []Value{&StringVal{V: k}, mv.Entries[k]}}
				}
				return &ListVal{Elements: elems}, nil
			}}
		case "size":
			return &BuiltinVal{Name: "Map.size", Fn: func(args []Value) (Value, error) {
				return &IntVal{V: int64(len(mv.Entries))}, nil
			}}
		}
		panic(fmt.Sprintf("runtime error: Map has no method '%s'", expr.Field))
	}

	if tv, ok := left.(*ToolVal); ok {
		switch expr.Field {
		case "run":
			return &BuiltinVal{Name: tv.Name + ".run", Fn: func(args []Value) (Value, error) {
				return tv.interp.evalToolRunFromValues(tv.Name, args), nil
			}}
		case "schema":
			return &BuiltinVal{Name: tv.Name + ".schema", Fn: func(args []Value) (Value, error) {
				return tv.interp.evalToolSchema(tv.Name), nil
			}}
		case "name":
			return &BuiltinVal{Name: tv.Name + ".name", Fn: func(args []Value) (Value, error) {
				return &StringVal{V: tv.Name}, nil
			}}
		case "description":
			return &BuiltinVal{Name: tv.Name + ".description", Fn: func(args []Value) (Value, error) {
				if decl, ok := tv.interp.toolDecls[tv.Name]; ok {
					return &StringVal{V: decl.Description}, nil
				}
				return &StringVal{V: ""}, nil
			}}
		case "input_schema":
			return &BuiltinVal{Name: tv.Name + ".input_schema", Fn: func(args []Value) (Value, error) {
				return tv.interp.evalToolInputSchema(tv.Name), nil
			}}
		case "output_schema":
			return &BuiltinVal{Name: tv.Name + ".output_schema", Fn: func(args []Value) (Value, error) {
				return tv.interp.evalToolOutputSchema(tv.Name), nil
			}}
		}
		return &NilVal{}
	}

	if sv, ok := left.(*SupervisorVal); ok {
		switch expr.Field {
		case "start":
			return &BuiltinVal{Name: "Supervisor.start", Fn: func(args []Value) (Value, error) {
				if err := sv.Sup.Start(); err != nil {
					return makeErrResult("supervisor_start_failed", err.Error()), nil
				}
				return makeOkResult(&NilVal{}), nil
			}}
		case "stop":
			return &BuiltinVal{Name: "Supervisor.stop", Fn: func(args []Value) (Value, error) {
				sv.Sup.Stop()
				return &NilVal{}, nil
			}}
		case "children":
			return &BuiltinVal{Name: "Supervisor.children", Fn: func(args []Value) (Value, error) {
				refs := sv.Sup.Children()
				entries := make(map[string]Value)
				var order []string
				for i, ref := range refs {
					if ref == nil {
						continue
					}
					name := ""
					if i < len(sv.ChildNames) {
						name = sv.ChildNames[i]
					}
					if name == "" {
						continue
					}
					if _, exists := entries[name]; !exists {
						order = append(order, name)
					}
					entries[name] = ref
				}
				return &MapVal{Entries: entries, Order: order}, nil
			}}
		case "add_child":
			return &BuiltinVal{Name: "Supervisor.add_child", Fn: func(args []Value) (Value, error) {
				if len(args) < 1 {
					return makeErrResult("supervisor_bad_args",
						"add_child(name) requires the actor/agent name as a String"), nil
				}
				name, ok := args[0].(*StringVal)
				if !ok {
					return makeErrResult("supervisor_bad_args", "name must be a String"), nil
				}
				var spec ChildSpec
				if decl, exists := sv.interp.actorDecls[name.V]; exists {
					spec = ChildSpec{Name: name.V, ActorDecl: decl}
				} else if decl, exists := sv.interp.agentDecls[name.V]; exists {
					spec = ChildSpec{Name: name.V, AgentDecl: decl}
				} else {
					return makeErrResult("supervisor_bad_args",
						"unknown actor or agent: "+name.V), nil
				}
				ref := sv.Sup.AddChild(spec)
				sv.ChildNames = append(sv.ChildNames, name.V)
				if ref == nil {
					return makeErrResult("supervisor_start_failed",
						"failed to spawn child "+name.V), nil
				}
				return makeOkResult(ref), nil
			}}
		}
		return &NilVal{}
	}

	if obj, ok := left.(*ObjectVal); ok {
		if val, exists := obj.Fields[expr.Field]; exists {
			if _, isFn := val.(*BuiltinVal); isFn && obj.HandleNamespace != "" {
				interp.enforceEffectAllowed(obj.HandleNamespace)
				return interp.flowWrapMethod(obj.HandleNamespace, expr.Field, val)
			}
			return val
		}
		if method := interp.resolveImplMethod(obj.TypeName, expr.Field); method != nil {
			return &FunctionVal{
				Name:       method.Name,
				ReturnType: method.ReturnType,
				Declared:   true,
				Params:     method.Params,
				Body:       method.Body,
				Env:        interp.rootEnv(),
				Self:       obj,
			}
		}
		if result := interp.resolveFieldOnDelegate(obj, expr.Field, make(map[string]bool)); result != nil {
			return result
		}
		if obj.TypeName == "__namespace__" {
			panic(fmt.Sprintf("runtime error: imported module has no export '%s'", expr.Field))
		}
		if _, declared := interp.objectDecls[obj.TypeName]; declared {
			panic(fmt.Sprintf("runtime error: %s has no field '%s'", obj.TypeName, expr.Field))
		}
		return &NilVal{}
	}

	panic(fmt.Sprintf("runtime error: %s has no field '%s'", left.Type(), expr.Field))
}

func (interp *Interpreter) evalLeadingDot(expr *parser.LeadingDotExpression) Value {
	positional := make([]Value, 0, len(expr.Args))
	named := make(map[string]Value, len(expr.Args))
	var namedOrder []string
	for _, a := range expr.Args {
		v := interp.evalExpression(a.Value)
		if a.Name == "" {
			positional = append(positional, v)
		} else {
			if _, exists := named[a.Name]; !exists {
				namedOrder = append(namedOrder, a.Name)
			}
			named[a.Name] = v
		}
	}
	return &ObjectVal{
		TypeName: "Policy",
		Fields: map[string]Value{
			"tag":   &StringVal{V: expr.Name},
			"args":  &ListVal{Elements: positional},
			"named": &MapVal{Entries: named, Order: namedOrder},
		},
	}
}

func (interp *Interpreter) maybeCoerceByLetAnnotation(typeExpr string, val Value) Value {
	if typeExpr == "" {
		return val
	}
	ov, ok := val.(*ObjectVal)
	if !ok || ov.TypeName != "Object" {
		return val
	}
	decl, exists := interp.objectDecls[typeExpr]
	if !exists {
		return val
	}
	for _, f := range decl.Fields {
		if _, present := ov.Fields[f.Name]; !present {
			return makeErrResult("json_decode_failed",
				"let "+typeExpr+": missing required field '"+f.Name+"'")
		}
	}
	ov.TypeName = typeExpr
	return ov
}

func (interp *Interpreter) GetObjectFields(typeName string) ([]parser.Field, bool) {
	decl, ok := interp.objectDecls[typeName]
	if !ok {
		return nil, false
	}
	return decl.Fields, true
}

func (interp *Interpreter) evalStaticMethodCall(typeName, methodName string, callArgs []parser.CallArg) Value {
	method := interp.resolveImplMethod(typeName, methodName)
	if method == nil {
		panic(fmt.Sprintf("runtime error: %s has no method '%s'", typeName, methodName))
	}
	fn := &FunctionVal{
		Name:       method.Name,
		ReturnType: method.ReturnType,
		Declared:   true,
		Params:     method.Params,
		Body:       method.Body,
		Env:        interp.rootEnv(),
	}
	args := make([]Value, len(callArgs))
	for i, a := range callArgs {
		args[i] = interp.evalExpression(a.Value)
	}
	return interp.callFunction(fn, callArgs, args)
}

func (interp *Interpreter) resolveImplMethod(typeName, methodName string) *parser.FnDecl {
	for _, impl := range interp.implDecls {
		if impl.Target == typeName {
			for _, m := range impl.Methods {
				if m.Name == methodName {
					return m
				}
			}
		}
	}
	return nil
}

func (interp *Interpreter) resolveFieldOnDelegate(obj *ObjectVal, field string, visited map[string]bool) Value {
	if visited[obj.TypeName] {
		return nil
	}
	visited[obj.TypeName] = true

	decl, ok := interp.objectDecls[obj.TypeName]
	if !ok {
		return nil
	}

	for _, del := range decl.Delegates {
		delegateVal, exists := obj.Fields[del.Name]
		if !exists {
			continue
		}
		delegateObj, ok := delegateVal.(*ObjectVal)
		if !ok {
			continue
		}
		if val, exists := delegateObj.Fields[field]; exists {
			return val
		}
		if method := interp.resolveImplMethod(delegateObj.TypeName, field); method != nil {
			return &FunctionVal{
				Name:       method.Name,
				ReturnType: method.ReturnType,
				Declared:   true,
				Params:     method.Params,
				Body:       method.Body,
				Env:        interp.rootEnv(),
				Self:       delegateObj,
			}
		}
		if result := interp.resolveFieldOnDelegate(delegateObj, field, visited); result != nil {
			return result
		}
	}
	return nil
}

func (interp *Interpreter) evalActorAskFromAST(ref *ActorRef, callArgs []parser.CallArg) Value {
	msg := ActorMessage{Args: make(map[string]Value)}
	if len(callArgs) > 0 {
		msg = interp.buildActorMessage(ref, callArgs[0].Value)
	}
	msg.ReplyCh = make(chan Value, 1)

	if sendErr := safeMailboxSend(ref.Mailbox, msg); sendErr != nil {
		return makeErrResult("actor_stopped", "actor mailbox is closed")
	}

	select {
	case result := <-msg.ReplyCh:
		if ev, isResult := result.(*EnumVal); isResult && ev.TypeName == "Result" {
			return ev
		}
		return makeOkResult(result)
	case <-time.After(AskTimeout):
		return makeErrResult("ask_timeout", "actor ask exceeded "+AskTimeout.String())
	case <-ref.Done:
		if reason := ref.CrashReason(); reason != "" {
			return makeErrResult("actor_stopped", "actor stopped before replying: "+reason)
		}
		return makeErrResult("actor_stopped", "actor stopped before replying")
	}
}

func safeMailboxSend(mailbox chan ActorMessage, msg ActorMessage) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("send on closed mailbox: %v", r)
		}
	}()
	mailbox <- msg
	return nil
}

func (interp *Interpreter) evalIndex(expr *parser.IndexExpression) Value {
	left := interp.evalExpression(expr.Left)
	idx := interp.evalExpression(expr.Index)
	derived := labelsOf(idx)
	switch left.(type) {
	case *StringVal, *BytesVal:
		derived |= labelsOf(left)
	}
	return deepLabel(indexValue(left, idx), derived)
}

func indexValue(left, idx Value) Value {

	if list, ok := left.(*ListVal); ok {
		if i, ok := idx.(*IntVal); ok {
			if i.V >= 0 && int(i.V) < len(list.Elements) {
				return list.Elements[i.V]
			}
			return makeErrResult("index_out_of_bounds",
				fmt.Sprintf("list index %d out of range (len %d)", i.V, len(list.Elements)))
		}
	}
	if str, ok := left.(*StringVal); ok {
		if i, ok := idx.(*IntVal); ok {
			runes := []rune(str.V)
			if i.V >= 0 && int(i.V) < len(runes) {
				return &StringVal{V: string(runes[i.V])}
			}
			return makeErrResult("index_out_of_bounds",
				fmt.Sprintf("string index %d out of range (len %d)", i.V, len(runes)))
		}
	}
	if mv, ok := left.(*MapVal); ok {
		k, ok := idx.(*StringVal)
		if !ok {
			panic(fmt.Sprintf("runtime error: map key must be String, got %s", idx.Type()))
		}
		if v, exists := mv.Entries[k.V]; exists {
			return v
		}
		return &NilVal{}
	}
	if bv, ok := left.(*BytesVal); ok {
		if i, ok := idx.(*IntVal); ok {
			if i.V >= 0 && int(i.V) < len(bv.V) {
				return &IntVal{V: int64(bv.V[i.V])}
			}
			return makeErrResult("index_out_of_bounds",
				fmt.Sprintf("bytes index %d out of range (len %d)", i.V, len(bv.V)))
		}
	}
	if obj, ok := left.(*ObjectVal); ok {
		if s, ok := idx.(*StringVal); ok {
			if val, exists := obj.Fields[s.V]; exists {
				return val
			}
			return &NilVal{}
		}
	}
	return &NilVal{}
}

func (interp *Interpreter) evalList(expr *parser.ListLiteral) Value {
	var elems []Value
	for _, e := range expr.Elements {
		if spread, ok := e.(*parser.SpreadExpression); ok {
			val := interp.evalExpression(spread.Value)
			if list, ok := val.(*ListVal); ok {
				elems = append(elems, list.Elements...)
			} else {
				panic("runtime error: spread requires a list value, got " + val.Type())
			}
			continue
		}
		elems = append(elems, interp.evalExpression(e))
	}
	return &ListVal{Elements: elems}
}

func (interp *Interpreter) evalObjectLiteral(expr *parser.ObjectLiteral) Value {
	fields := make(map[string]Value)
	for _, f := range expr.Fields {
		fields[f.Name] = interp.evalExpression(f.Value)
	}
	typeName := expr.Name
	if typeName == "" {
		typeName = "Object"
	}
	if decl, ok := interp.objectDecls[expr.Name]; ok {
		interp.validateObjectLiteral(decl, fields)
	}
	return &ObjectVal{TypeName: typeName, Fields: fields}
}

func (interp *Interpreter) validateObjectLiteral(decl *parser.ObjectDecl, fields map[string]Value) {
	declared := make(map[string]bool, len(decl.Fields)+len(decl.Delegates))
	for _, d := range decl.Delegates {
		declared[d.Name] = true
		if _, ok := fields[d.Name]; !ok {
			panic(fmt.Sprintf("runtime error: object '%s' is missing field '%s'", decl.Name, d.Name))
		}
	}
	for _, f := range decl.Fields {
		declared[f.Name] = true
		v, ok := fields[f.Name]
		if !ok {
			if f.Default == nil {
				panic(fmt.Sprintf("runtime error: object '%s' is missing field '%s'", decl.Name, f.Name))
			}
			fields[f.Name] = interp.evalExpression(f.Default)
			continue
		}
		switch f.TypeExpr {
		case "Int", "Float", "String", "Bool":
			if v.Type() != f.TypeExpr {
				panic(fmt.Sprintf("runtime error: field '%s' of '%s': expected %s, got %s", f.Name, decl.Name, f.TypeExpr, v.Type()))
			}
		}
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !declared[name] {
			panic(fmt.Sprintf("runtime error: object '%s' has no field '%s'", decl.Name, name))
		}
	}
}

func (interp *Interpreter) evalLambda(expr *parser.LambdaExpression) Value {
	return &FunctionVal{
		Name:       "<lambda>",
		ReturnType: expr.ReturnType,
		Params:     expr.Params,
		Body:       expr.Body,
		Env:        interp.env,
	}
}

func (interp *Interpreter) evalSpawn(expr *parser.SpawnExpression) Value {
	var actorName string
	args := make(map[string]Value)

	switch call := expr.Call.(type) {
	case *parser.CallExpression:
		if ident, ok := call.Function.(*parser.Identifier); ok {
			actorName = ident.Value
		}
		for _, arg := range call.Args {
			val := interp.evalExpression(arg.Value)
			if arg.Name != "" {
				args[arg.Name] = val
			}
		}
	case *parser.Identifier:
		actorName = call.Value
	}

	if agentDecl, ok := interp.agentDecls[actorName]; ok {
		return interp.spawnAgent(agentDecl)
	}

	decl, ok := interp.actorDecls[actorName]
	if !ok {
		return &NilVal{}
	}

	return interp.spawnActor(decl, args)
}

func (interp *Interpreter) evalHandle(expr *parser.HandleExpression) Value {
	handler := interp.evalExpression(expr.Handler)

	interp.effectStack.Push(EffectHandler{
		EffectName: expr.EffectName,
		Provider:   handler,
	})

	result := interp.evalBlockScoped(expr.Body)

	interp.effectStack.Pop()

	if rs, ok := result.(*ReturnSignal); ok {
		return rs.Value
	}
	return result
}

func (interp *Interpreter) evalForIn(expr *parser.ForInExpression) Value {
	iterable := interp.evalExpression(expr.Iterable)
	list, ok := iterable.(*ListVal)
	if !ok {
		if _, isMap := iterable.(*MapVal); isMap {
			panic("runtime error: for-in requires a list, got Map (iterate m.keys() or m.entries())")
		}
		panic("runtime error: for-in requires a list, got " + iterable.Type())
	}

	var result Value = &NilVal{}
	for _, elem := range list.Elements {
		prev := interp.env
		interp.env = NewEnclosedEnvironment(interp.env)
		if expr.Variable != "_" {
			interp.env.Set(expr.Variable, elem)
		}
		result = interp.evalBlock(expr.Body)
		interp.env = prev
		switch result.(type) {
		case *ReturnSignal:
			return result
		case *BreakSignal:
			return &NilVal{}
		case *ContinueSignal:
			result = &NilVal{}
		}
	}
	return result
}

func (interp *Interpreter) evalWhile(expr *parser.WhileExpression) Value {
	var result Value = &NilVal{}
	for {
		cond := interp.evalExpression(expr.Condition)
		b, ok := cond.(*BoolVal)
		if !ok {
			panic(fmt.Sprintf("runtime error: condition of 'while' must be Bool, got %s", cond.Type()))
		}
		if !b.V {
			break
		}
		prev := interp.env
		interp.env = NewEnclosedEnvironment(interp.env)
		result = interp.evalBlock(expr.Body)
		interp.env = prev
		switch result.(type) {
		case *ReturnSignal:
			return result
		case *BreakSignal:
			return &NilVal{}
		case *ContinueSignal:
			result = &NilVal{}
		}
	}
	return result
}

func (interp *Interpreter) evalLetDestructure(stmt *parser.LetDestructureStatement) Value {
	val := interp.evalExpression(stmt.Value)
	if rs, ok := val.(*ReturnSignal); ok {
		return rs
	}

	list, ok := val.(*ListVal)
	if !ok {
		panic("runtime error: list destructuring requires a list value, got " + val.Type())
	}

	named := len(stmt.Pattern.Names)
	if stmt.Pattern.RestName != "" && len(list.Elements) < named {
		panic(fmt.Sprintf("runtime error: list destructuring expects at least %d elements, got %d", named, len(list.Elements)))
	}
	if stmt.Pattern.RestName == "" && len(list.Elements) != named {
		panic(fmt.Sprintf("runtime error: list destructuring expects %d elements, got %d", named, len(list.Elements)))
	}
	for i, name := range stmt.Pattern.Names {
		interp.env.SetImmutable(name, list.Elements[i])
	}

	if stmt.Pattern.RestName != "" {
		start := stmt.Pattern.RestIdx
		if start < len(list.Elements) {
			rest := make([]Value, len(list.Elements)-start)
			copy(rest, list.Elements[start:])
			interp.env.SetImmutable(stmt.Pattern.RestName, &ListVal{Elements: rest})
		} else {
			interp.env.SetImmutable(stmt.Pattern.RestName, &ListVal{Elements: nil})
		}
	}

	return val
}

func (interp *Interpreter) evalSuper() Value {
	selfVal, ok := interp.env.Get("self")
	if !ok {
		return &NilVal{}
	}
	obj, ok := selfVal.(*ObjectVal)
	if !ok {
		return &NilVal{}
	}
	decl, ok := interp.objectDecls[obj.TypeName]
	if !ok || len(decl.Delegates) == 0 {
		return &NilVal{}
	}
	delegateField := decl.Delegates[0].Name
	if delegateVal, exists := obj.Fields[delegateField]; exists {
		return delegateVal
	}
	return &NilVal{}
}

func (interp *Interpreter) evalEnumConstruction(typeName, variant string, callArgs []parser.CallArg) Value {
	decl, ok := interp.enumDecls[typeName]
	if !ok {
		return &EnumVal{TypeName: typeName, Variant: variant, Fields: make(map[string]Value)}
	}
	return interp.evalEnumConstructionFor(decl, variant, callArgs)
}

func (interp *Interpreter) evalEnumConstructionFor(decl *parser.EnumDecl, variant string, callArgs []parser.CallArg) Value {
	var v *parser.EnumVariant
	for i := range decl.Variants {
		if decl.Variants[i].Name == variant {
			v = &decl.Variants[i]
			break
		}
	}
	if v == nil {
		panic(fmt.Sprintf("runtime error: enum '%s' has no variant '%s'", decl.Name, variant))
	}
	qualified := decl.Name + "." + variant
	if len(callArgs) > len(v.Fields) {
		panic(fmt.Sprintf("runtime error: variant '%s' expects %d fields, got %d", qualified, len(v.Fields), len(callArgs)))
	}
	fields := make(map[string]Value, len(v.Fields))
	for i, arg := range callArgs {
		val := interp.evalExpression(arg.Value)
		name := arg.Name
		if name == "" {
			name = v.Fields[i].Name
		}
		fields[name] = val
	}
	declared := make(map[string]bool, len(v.Fields))
	for _, f := range v.Fields {
		declared[f.Name] = true
	}
	for _, arg := range callArgs {
		if arg.Name != "" && !declared[arg.Name] {
			panic(fmt.Sprintf("runtime error: variant '%s' has no field '%s'", qualified, arg.Name))
		}
	}
	for _, f := range v.Fields {
		val, ok := fields[f.Name]
		if !ok {
			if f.Default != nil {
				fields[f.Name] = interp.evalExpression(f.Default)
				continue
			}
			panic(fmt.Sprintf("runtime error: variant '%s' is missing field '%s'", qualified, f.Name))
		}
		switch f.TypeExpr {
		case "Int", "Float", "String", "Bool":
			if val.Type() != f.TypeExpr {
				panic(fmt.Sprintf("runtime error: field '%s' of '%s': expected %s, got %s", f.Name, qualified, f.TypeExpr, val.Type()))
			}
		}
	}
	return &EnumVal{TypeName: decl.Name, Variant: variant, Fields: fields}
}

func (interp *Interpreter) evalPipeline(name string) Value {
	decl, ok := interp.pipelineDecls[name]
	if !ok {
		return &NilVal{}
	}
	defer interp.enterConstructFrame("pipeline", name, decl.Effects)()

	var sourceExpr parser.Expression
	var transforms []parser.Expression
	var sinkExpr parser.Expression
	var partitionCount int64
	hasOnError := false

	for _, stage := range decl.Stages {
		switch stage.Kind {
		case "source":
			sourceExpr = stage.Expr
		case "transform":
			transforms = append(transforms, stage.Expr)
		case "sink":
			sinkExpr = stage.Expr
		case "partition":
			pVal := interp.evalExpression(stage.Expr)
			if iv, ok := pVal.(*IntVal); ok {
				partitionCount = iv.V
				if iv.V < 1 {
					panic(fmt.Sprintf("runtime error: partition of pipeline '%s' must be at least 1, got %d", name, iv.V))
				}
			}
		case "on_error":
			hasOnError = true
		case "back_pressure":
		case "checkpoint":
		}
	}

	sourceVal := interp.evalExpression(sourceExpr)
	var items []Value
	if list, ok := sourceVal.(*ListVal); ok {
		items = list.Elements
	} else {
		panic(fmt.Sprintf("runtime error: source of pipeline '%s' must be a List, got %s", name, sourceVal.Type()))
	}
	for i, txExpr := range transforms {
		switch v := interp.evalExpression(txExpr).(type) {
		case *FunctionVal, *BuiltinVal:
		default:
			panic(fmt.Sprintf("runtime error: transform %d of pipeline '%s' is not a function (got %s)", i+1, name, v.Type()))
		}
	}

	if partitionCount > 1 && len(transforms) > 0 {
		items = interp.evalPartitionedPipeline(items, transforms, partitionCount, hasOnError)
	} else {
		for _, txExpr := range transforms {
			txFn := interp.evalExpression(txExpr)
			var next []Value
			for _, item := range items {
				if v, keep := interp.applyStage(txFn, item, hasOnError); keep {
					next = append(next, v)
				}
			}
			items = next
		}
	}

	if sinkExpr != nil {
		switch sink := interp.evalExpression(sinkExpr).(type) {
		case *BuiltinVal:
			return interp.applyBuiltin(sink, items)
		case *FunctionVal:
			return interp.callTransformFn(sink, &ListVal{Elements: items})
		default:
			panic(fmt.Sprintf("runtime error: sink of pipeline '%s' is not a function (got %s)", name, sink.Type()))
		}
	}

	return &ListVal{Elements: items}
}

func (interp *Interpreter) applyStage(txFn Value, item Value, onError bool) (Value, bool) {
	val := interp.callTransformFn(txFn, item)
	if ev, ok := val.(*EnumVal); ok {
		switch {
		case onError && ev.TypeName == "Result" && ev.Variant == "Ok":
			return ev.Fields["value"], true
		case onError && ev.TypeName == "Result":
			return nil, false
		case ev.TypeName == "Option" && ev.Variant == "None":
			return nil, false
		case ev.TypeName == "Option" && ev.Variant == "Some":
			if inner, exists := ev.Fields["value"]; exists {
				return inner, true
			}
		}
	}
	if _, ok := val.(*NilVal); ok {
		return nil, false
	}
	return val, true
}

func (interp *Interpreter) callTransformFn(fn Value, arg Value) Value {
	switch f := fn.(type) {
	case *FunctionVal:
		child := interp.inheritingChild(newCallEnv(f))
		if len(f.Params) > 0 {
			child.env.Set(f.Params[0].Name, arg)
		}
		result := child.evalBlock(f.Body)
		if rs, ok := result.(*ReturnSignal); ok {
			return rs.Value
		}
		return result
	case *BuiltinVal:
		return interp.applyBuiltin(f, []Value{arg})
	}
	return &NilVal{}
}

func (interp *Interpreter) applyBuiltin(f *BuiltinVal, args []Value) Value {
	result, err := f.Fn(args)
	if err != nil {
		panic("runtime error: " + err.Error())
	}
	if f.endorses != 0 {
		return result
	}
	var in Label
	for _, a := range args {
		in |= labelsOf(a)
	}
	return deepLabel(result, in)
}

func (interp *Interpreter) evalPartitionedPipeline(items []Value, transforms []parser.Expression, n int64, onError bool) []Value {
	txFns := make([]Value, len(transforms))
	for i, txExpr := range transforms {
		txFns[i] = interp.evalExpression(txExpr)
	}

	jobs := make(chan int, len(items))
	for i := range items {
		jobs <- i
	}
	close(jobs)

	out := make([]Value, len(items))
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			for i := range jobs {
				result, keep := items[i], true
				for _, txFn := range txFns {
					if result, keep = interp.applyStage(txFn, result, onError); !keep {
						break
					}
				}
				if keep {
					out[i] = result
				}
			}
		})
	}
	wg.Wait()

	var results []Value
	for _, v := range out {
		if v != nil {
			results = append(results, v)
		}
	}
	return results
}

func (interp *Interpreter) evalToolRun(name string, callArgs []parser.CallArg) Value {
	return interp.evalToolRunLabelled(name, callArgs, 0)
}

func (interp *Interpreter) evalToolRunLabelled(name string, callArgs []parser.CallArg, in Label) Value {
	decl, ok := interp.toolDecls[name]
	if !ok || decl.RunFn == nil {
		return &NilVal{}
	}

	for _, arg := range callArgs {
		if arg.Name != "" && !slices.ContainsFunc(decl.Inputs, func(f parser.Field) bool { return f.Name == arg.Name }) {
			return makeErrResult("tool_input_invalid", fmt.Sprintf("tool '%s' has no input '%s'", name, arg.Name))
		}
	}
	if len(callArgs) > len(decl.Inputs) {
		return makeErrResult("tool_input_invalid", fmt.Sprintf("tool '%s' expects %d %s, got %d", name, len(decl.Inputs), plural(len(decl.Inputs), "input", "inputs"), len(callArgs)))
	}
	inputFields := make(map[string]Value)
	for idx, input := range decl.Inputs {
		var val Value
		for _, arg := range callArgs {
			if arg.Name == input.Name {
				val = interp.evalExpression(arg.Value)
				break
			}
		}
		if val == nil && idx < len(callArgs) && callArgs[idx].Name == "" {
			val = interp.evalExpression(callArgs[idx].Value)
		}
		if _, isNil := val.(*NilVal); (val == nil || isNil) && input.Default != nil {
			val = interp.evalExpression(input.Default)
		}
		if val == nil {
			if !strings.HasPrefix(input.TypeExpr, "Option[") {
				return makeErrResult("tool_input_invalid", fmt.Sprintf("tool '%s' is missing input '%s'", name, input.Name))
			}
			val = &NilVal{}
		}
		switch input.TypeExpr {
		case "Int", "Float", "String", "Bool":
			if val.Type() != input.TypeExpr {
				return makeErrResult("tool_input_invalid", fmt.Sprintf("input '%s' of tool '%s': expected %s, got %s", input.Name, name, input.TypeExpr, val.Type()))
			}
		}
		inputFields[input.Name] = deepLabel(val, in)
	}
	inputObj := &ObjectVal{TypeName: "Input", Fields: inputFields}

	if denial := interp.checkToolCapability(name, decl, labelsOf(inputObj)); denial != nil {
		return denial
	}
	interp.metricCounterInc("yoru_agent_tool_calls_total", "tool", name)
	defer interp.enterToolFrame(name, decl)()

	fnEnv := NewEnclosedEnvironment(interp.env)
	fnEnv.Set("self", &NilVal{})
	fnEnv.Set("i", inputObj)

	prev := interp.env
	interp.env = fnEnv
	result := interp.evalBlock(decl.RunFn.Body)
	interp.env = prev

	if rs, ok := result.(*ReturnSignal); ok {
		result = rs.Value
	}
	return interp.validateToolOutput(decl, result)
}

func (interp *Interpreter) validateToolOutput(decl *parser.ToolDecl, result Value) Value {
	if len(decl.Outputs) == 0 {
		return result
	}
	if ev, ok := result.(*EnumVal); ok && ev.TypeName == "Result" && ev.Variant == "Err" {
		return ev
	}
	if ev, ok := result.(*EnumVal); ok && ev.TypeName == "Result" && ev.Variant == "Ok" {
		if inner, ok := ev.Fields["value"]; ok {
			result = inner
		}
	}
	ov, ok := result.(*ObjectVal)
	if !ok {
		return makeErrResult("tool_output_invalid",
			"tool '"+decl.Name+"' declared an output block but returned "+result.Type())
	}
	for _, f := range decl.Outputs {
		if _, present := ov.Fields[f.Name]; !present {
			return makeErrResult("tool_output_invalid",
				"tool '"+decl.Name+"' output is missing required field '"+f.Name+"'")
		}
	}
	ov.TypeName = decl.Name + ".Output"
	return ov
}

func (interp *Interpreter) evalToolRunFromValues(name string, args []Value) Value {
	decl, ok := interp.toolDecls[name]
	if !ok || decl.RunFn == nil {
		return &NilVal{}
	}
	inputFields := make(map[string]Value)
	for idx, input := range decl.Inputs {
		var val Value = &NilVal{}
		if idx < len(args) {
			val = args[idx]
		}
		if _, isNil := val.(*NilVal); isNil && input.Default != nil {
			val = interp.evalExpression(input.Default)
		}
		inputFields[input.Name] = val
	}
	inputObj := &ObjectVal{TypeName: "Input", Fields: inputFields}

	if denial := interp.checkToolCapability(name, decl, labelsOf(inputObj)); denial != nil {
		return denial
	}
	defer interp.enterToolFrame(name, decl)()

	fnEnv := NewEnclosedEnvironment(interp.env)
	fnEnv.Set("self", &NilVal{})
	fnEnv.Set("i", inputObj)

	prev := interp.env
	interp.env = fnEnv
	result := interp.evalBlock(decl.RunFn.Body)
	interp.env = prev

	if rs, ok := result.(*ReturnSignal); ok {
		result = rs.Value
	}
	return interp.validateToolOutput(decl, result)
}

func (interp *Interpreter) evalToolOutputSchema(name string) Value {
	decl, ok := interp.toolDecls[name]
	if !ok {
		return &NilVal{}
	}
	if len(decl.Outputs) == 0 {
		return &NilVal{}
	}
	adapter := &toolDeclAdapter{decl: decl, interp: interp}
	schema, err := tool.FromASTWithResolver(adapter, &interpTypeResolver{interp: interp})
	if err != nil {
		return &StringVal{V: fmt.Sprintf("error: %s", err)}
	}
	if schema.OutputSchema == nil {
		return &NilVal{}
	}
	data, err := json.Marshal(schema.OutputSchema)
	if err != nil {
		return &StringVal{V: fmt.Sprintf("error: %s", err)}
	}
	return &StringVal{V: string(data)}
}

func (interp *Interpreter) evalToolInputSchema(name string) Value {
	decl, ok := interp.toolDecls[name]
	if !ok {
		return &NilVal{}
	}
	adapter := &toolDeclAdapter{decl: decl, interp: interp}
	schema, err := tool.FromASTWithResolver(adapter, &interpTypeResolver{interp: interp})
	if err != nil {
		return &StringVal{V: fmt.Sprintf("error: %s", err)}
	}
	data, err := json.Marshal(schema.InputSchema)
	if err != nil {
		return &StringVal{V: fmt.Sprintf("error: %s", err)}
	}
	return &StringVal{V: string(data)}
}

func (interp *Interpreter) evalToolSchema(name string) Value {
	decl, ok := interp.toolDecls[name]
	if !ok {
		return &NilVal{}
	}

	adapter := &toolDeclAdapter{decl: decl, interp: interp}
	schema, err := tool.FromASTWithResolver(adapter, &interpTypeResolver{interp: interp})
	if err != nil {
		return &StringVal{V: fmt.Sprintf("error: %s", err)}
	}

	data, err := schema.ToMCPJSON()
	if err != nil {
		return &StringVal{V: fmt.Sprintf("error: %s", err)}
	}

	return &StringVal{V: string(data)}
}

type toolDeclAdapter struct {
	decl   *parser.ToolDecl
	interp *Interpreter
}

func (a *toolDeclAdapter) ToolName() string        { return a.decl.Name }
func (a *toolDeclAdapter) ToolDescription() string { return a.decl.Description }
func (a *toolDeclAdapter) ToolOutputType() string  { return a.decl.OutputType }

func (a *toolDeclAdapter) ToolInputs() []tool.FieldLike {
	fields := make([]tool.FieldLike, len(a.decl.Inputs))
	for i, f := range a.decl.Inputs {
		fields[i] = &fieldAdapter{field: f}
	}
	return fields
}

func (a *toolDeclAdapter) ToolOutputs() []tool.FieldLike {
	fields := make([]tool.FieldLike, len(a.decl.Outputs))
	for i, f := range a.decl.Outputs {
		fields[i] = &fieldAdapter{field: f}
	}
	return fields
}

type fieldAdapter struct {
	field parser.Field
}

func (f *fieldAdapter) FieldName() string     { return f.field.Name }
func (f *fieldAdapter) FieldTypeExpr() string { return f.field.TypeExpr }
func (f *fieldAdapter) FieldHasDefault() bool { return f.field.Default != nil }

func (f *fieldAdapter) FieldDefaultJSON() (json.RawMessage, bool) {
	var v any
	switch d := f.field.Default.(type) {
	case *parser.IntegerLiteral:
		v = d.Value
	case *parser.FloatLiteral:
		v = d.Value
	case *parser.StringLiteral:
		v = d.Value
	case *parser.BooleanLiteral:
		v = d.Value
	default:
		return nil, false
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	return raw, true
}

func (f *fieldAdapter) FieldAnnotation() *tool.AnnotationLike {
	if f.field.Annotation != nil && f.field.Annotation.Name == "doc" {
		if len(f.field.Annotation.Args) > 0 {
			if sl, ok := f.field.Annotation.Args[0].(*parser.StringLiteral); ok {
				return &tool.AnnotationLike{Name: "doc", Value: sl.Value}
			}
		}
	}
	return nil
}

type interpTypeResolver struct {
	interp *Interpreter
}

func (r *interpTypeResolver) ResolveObject(name string) ([]tool.FieldLike, bool) {
	decl, ok := r.interp.objectDecls[name]
	if !ok {
		return nil, false
	}
	fields := make([]tool.FieldLike, len(decl.Fields))
	for i, f := range decl.Fields {
		fields[i] = &fieldAdapter{field: f}
	}
	return fields, true
}

func (r *interpTypeResolver) ResolveEnum(name string) (tool.EnumLike, bool) {
	decl, ok := r.interp.enumDecls[name]
	if !ok {
		return nil, false
	}
	return &enumDeclAdapter{decl: decl}, true
}

type enumDeclAdapter struct {
	decl *parser.EnumDecl
}

func (a *enumDeclAdapter) EnumName() string { return a.decl.Name }

func (a *enumDeclAdapter) EnumVariants() []tool.EnumVariantLike {
	out := make([]tool.EnumVariantLike, len(a.decl.Variants))
	for i, v := range a.decl.Variants {
		out[i] = &enumVariantAdapter{variant: v}
	}
	return out
}

type enumVariantAdapter struct {
	variant parser.EnumVariant
}

func (a *enumVariantAdapter) VariantName() string { return a.variant.Name }

func (a *enumVariantAdapter) VariantFields() []tool.FieldLike {
	out := make([]tool.FieldLike, len(a.variant.Fields))
	for i, f := range a.variant.Fields {
		out[i] = &fieldAdapter{field: f}
	}
	return out
}

func (interp *Interpreter) GetMCPDecls() map[string]*parser.MCPDecl {
	return interp.mcpDecls
}

func (interp *Interpreter) GetToolDecls() map[string]*parser.ToolDecl {
	return interp.toolDecls
}

func (interp *Interpreter) GetToolSchema(name string) *tool.ToolSchema {
	decl, ok := interp.toolDecls[name]
	if !ok {
		return nil
	}
	if decl.ImportedFrom != "" {
		return interp.importedSchema(name, decl)
	}
	adapter := &toolDeclAdapter{decl: decl, interp: interp}
	schema, err := tool.FromASTWithResolver(adapter, &interpTypeResolver{interp: interp})
	if err != nil {
		return nil
	}
	return schema
}

func (interp *Interpreter) InvokeToolJSON(name string, argsJSON json.RawMessage) (string, error) {
	out, _, err := interp.InvokeToolJSONLabelled(name, argsJSON, 0)
	return out, err
}

func (interp *Interpreter) InvokeToolJSONLabelled(name string, argsJSON json.RawMessage, in Label) (string, Label, error) {
	decl, ok := interp.toolDecls[name]
	if !ok {
		return "", 0, fmt.Errorf("unknown tool: %s", name)
	}
	if decl.ImportedFrom != "" {
		return interp.invokeImported(name, decl, argsJSON, in)
	}

	var argsMap map[string]any
	if len(argsJSON) > 0 {
		if err := json.Unmarshal(argsJSON, &argsMap); err != nil {
			return "", 0, fmt.Errorf("invalid JSON arguments: %s", err)
		}
	}

	for _, input := range decl.Inputs {
		isOptional := strings.HasPrefix(input.TypeExpr, "Option[") || input.Default != nil
		if !isOptional {
			if _, exists := argsMap[input.Name]; !exists {
				return "", 0, fmt.Errorf("missing required argument: %s", input.Name)
			}
		}
	}

	for _, input := range decl.Inputs {
		val, exists := argsMap[input.Name]
		if !exists {
			continue
		}
		if err := interp.validateArgType(val, input.TypeExpr); err != nil {
			return "", 0, fmt.Errorf("type mismatch for '%s': %s", input.Name, err)
		}
	}

	var callArgs []parser.CallArg
	for _, input := range decl.Inputs {
		val, exists := argsMap[input.Name]
		if !exists {
			continue
		}
		expr := interp.jsonValueToAST(val, input.TypeExpr)
		if expr != nil {
			callArgs = append(callArgs, parser.CallArg{Name: input.Name, Value: expr})
		}
	}

	result := interp.evalToolRunLabelled(name, callArgs, in)
	return result.Inspect(), labelsOf(result), nil
}

func stripOption(typeExpr string) string {
	if strings.HasPrefix(typeExpr, "Option[") && strings.HasSuffix(typeExpr, "]") {
		return typeExpr[7 : len(typeExpr)-1]
	}
	return typeExpr
}

func listInner(typeExpr string) (string, bool) {
	if strings.HasPrefix(typeExpr, "[") && strings.HasSuffix(typeExpr, "]") {
		return typeExpr[1 : len(typeExpr)-1], true
	}
	return "", false
}

func (interp *Interpreter) validateArgType(val any, typeExpr string) error {
	if val == nil {
		return nil
	}
	typeExpr = stripOption(typeExpr)

	if inner, isList := listInner(typeExpr); isList {
		arr, ok := val.([]any)
		if !ok {
			return fmt.Errorf("expected list, got %T", val)
		}
		for i, elem := range arr {
			if err := interp.validateArgType(elem, inner); err != nil {
				return fmt.Errorf("element %d: %s", i, err)
			}
		}
		return nil
	}

	switch typeExpr {
	case "Int":
		if f, ok := val.(float64); ok {
			if f != math.Trunc(f) {
				return fmt.Errorf("expected Int, got Float")
			}
			return nil
		}
		return fmt.Errorf("expected Int, got %T", val)
	case "Float":
		if _, ok := val.(float64); ok {
			return nil
		}
		return fmt.Errorf("expected Float, got %T", val)
	case "String":
		if _, ok := val.(string); ok {
			return nil
		}
		return fmt.Errorf("expected String, got %T", val)
	case "Bool":
		if _, ok := val.(bool); ok {
			return nil
		}
		return fmt.Errorf("expected Bool, got %T", val)
	}

	if enumDecl, ok := interp.enumDecls[typeExpr]; ok {
		return interp.validateEnumArg(val, enumDecl)
	}

	if objDecl, ok := interp.objectDecls[typeExpr]; ok {
		return interp.validateObjectArg(val, objDecl)
	}

	return nil
}

func (interp *Interpreter) validateEnumArg(val any, decl *parser.EnumDecl) error {
	obj, ok := val.(map[string]any)
	if !ok {
		if s, isString := val.(string); isString {
			for _, v := range decl.Variants {
				if v.Name == s && len(v.Fields) == 0 {
					return nil
				}
			}
			return fmt.Errorf("unknown variant '%s' in enum '%s'", s, decl.Name)
		}
		return fmt.Errorf("expected object with 'kind' for enum '%s', got %T", decl.Name, val)
	}
	kindRaw, ok := obj[tool.DiscriminatorField]
	if !ok {
		return fmt.Errorf("missing 'kind' discriminator for enum '%s'", decl.Name)
	}
	kind, ok := kindRaw.(string)
	if !ok {
		return fmt.Errorf("'kind' must be a string for enum '%s', got %T", decl.Name, kindRaw)
	}
	for _, v := range decl.Variants {
		if v.Name != kind {
			continue
		}
		for _, f := range v.Fields {
			fv, has := obj[f.Name]
			if !has {
				if strings.HasPrefix(f.TypeExpr, "Option[") || f.Default != nil {
					continue
				}
				return fmt.Errorf("variant '%s.%s' missing field '%s'", decl.Name, kind, f.Name)
			}
			if err := interp.validateArgType(fv, f.TypeExpr); err != nil {
				return fmt.Errorf("variant '%s.%s' field '%s': %s", decl.Name, kind, f.Name, err)
			}
		}
		return nil
	}
	return fmt.Errorf("unknown variant '%s' in enum '%s'", kind, decl.Name)
}

func (interp *Interpreter) validateObjectArg(val any, decl *parser.ObjectDecl) error {
	obj, ok := val.(map[string]any)
	if !ok {
		return fmt.Errorf("expected object for type '%s', got %T", decl.Name, val)
	}
	for _, f := range decl.Fields {
		fv, has := obj[f.Name]
		if !has {
			if strings.HasPrefix(f.TypeExpr, "Option[") || f.Default != nil {
				continue
			}
			return fmt.Errorf("type '%s' missing field '%s'", decl.Name, f.Name)
		}
		if err := interp.validateArgType(fv, f.TypeExpr); err != nil {
			return fmt.Errorf("field '%s': %s", f.Name, err)
		}
	}
	return nil
}

func (interp *Interpreter) jsonValueToAST(val any, typeExpr string) parser.Expression {
	typeExpr = stripOption(typeExpr)

	if val == nil {
		return &parser.NilLiteral{}
	}

	if inner, isList := listInner(typeExpr); isList {
		arr, ok := val.([]any)
		if !ok {
			return nil
		}
		elems := make([]parser.Expression, 0, len(arr))
		for _, e := range arr {
			if expr := interp.jsonValueToAST(e, inner); expr != nil {
				elems = append(elems, expr)
			}
		}
		return &parser.ListLiteral{Elements: elems}
	}

	if typeExpr != "" {
		if enumDecl, ok := interp.enumDecls[typeExpr]; ok {
			return interp.jsonValueToEnumAST(val, enumDecl)
		}
		if objDecl, ok := interp.objectDecls[typeExpr]; ok {
			return interp.jsonValueToObjectAST(val, objDecl)
		}
	}

	switch v := val.(type) {
	case float64:
		if v == math.Trunc(v) {
			return &parser.IntegerLiteral{Value: int64(v)}
		}
		return &parser.FloatLiteral{Value: v}
	case string:
		return &parser.StringLiteral{Value: v}
	case bool:
		return &parser.BooleanLiteral{Value: v}
	case []any:
		elems := make([]parser.Expression, 0, len(v))
		for _, e := range v {
			if expr := interp.jsonValueToAST(e, ""); expr != nil {
				elems = append(elems, expr)
			}
		}
		return &parser.ListLiteral{Elements: elems}
	case map[string]any:
		fields := make([]parser.ObjectLiteralField, 0, len(v))
		for k, fv := range v {
			if expr := interp.jsonValueToAST(fv, ""); expr != nil {
				fields = append(fields, parser.ObjectLiteralField{Name: k, Value: expr})
			}
		}
		return &parser.ObjectLiteral{Fields: fields}
	}
	return nil
}

func (interp *Interpreter) jsonValueToEnumAST(val any, decl *parser.EnumDecl) parser.Expression {
	if s, isString := val.(string); isString {
		return &parser.FieldAccessExpression{
			Left:  &parser.Identifier{Value: decl.Name},
			Field: s,
		}
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return nil
	}
	kindRaw, ok := obj[tool.DiscriminatorField]
	if !ok {
		return nil
	}
	kind, ok := kindRaw.(string)
	if !ok {
		return nil
	}
	var variant *parser.EnumVariant
	for i := range decl.Variants {
		if decl.Variants[i].Name == kind {
			variant = &decl.Variants[i]
			break
		}
	}
	if variant == nil {
		return nil
	}

	args := make([]parser.CallArg, 0, len(variant.Fields))
	for _, f := range variant.Fields {
		fv, has := obj[f.Name]
		if !has {
			continue
		}
		if expr := interp.jsonValueToAST(fv, f.TypeExpr); expr != nil {
			args = append(args, parser.CallArg{Name: f.Name, Value: expr})
		}
	}

	return &parser.CallExpression{
		Function: &parser.FieldAccessExpression{
			Left:  &parser.Identifier{Value: decl.Name},
			Field: kind,
		},
		Args: args,
	}
}

func (interp *Interpreter) jsonValueToObjectAST(val any, decl *parser.ObjectDecl) parser.Expression {
	obj, ok := val.(map[string]any)
	if !ok {
		return nil
	}
	fields := make([]parser.ObjectLiteralField, 0, len(decl.Fields))
	for _, f := range decl.Fields {
		fv, has := obj[f.Name]
		if !has {
			continue
		}
		if expr := interp.jsonValueToAST(fv, f.TypeExpr); expr != nil {
			fields = append(fields, parser.ObjectLiteralField{Name: f.Name, Value: expr})
		}
	}
	return &parser.ObjectLiteral{Name: decl.Name, Fields: fields}
}

func (interp *Interpreter) GetServiceDecls() map[string]*parser.ServiceDecl {
	return interp.serviceDecls
}

func (interp *Interpreter) Env() *Environment {
	return interp.env
}

func (interp *Interpreter) CallFunctionWithValues(fn *FunctionVal, args map[string]Value) (Value, error) {
	child := interp.cloneForChild(newCallEnv(fn))
	child.registerBuiltins()

	for _, param := range fn.Params {
		if val, ok := args[param.Name]; ok {
			child.env.Set(param.Name, val)
		}
	}

	result := child.evalBlock(fn.Body)
	if rs, ok := result.(*ReturnSignal); ok {
		return rs.Value, nil
	}
	return result, nil
}

func (interp *Interpreter) refuseMintedTools(prog *parser.Program) Value {
	seen := map[string]bool{}
	for _, stmt := range prog.Statements {
		d, ok := stmt.(*parser.ToolDecl)
		if !ok {
			continue
		}
		if _, taken := interp.toolDecls[d.Name]; taken || seen[d.Name] {
			return makeErrResult("define_tool_name_taken", "define_tool: tool '"+d.Name+"' is already declared")
		}
		seen[d.Name] = true
		if d.Ungoverned {
			return makeErrResult("define_tool_ungoverned_forbidden", "define_tool: tool '"+d.Name+"' cannot opt out of governance")
		}
		if !d.EffectsDeclared {
			return makeErrResult("define_tool_effects_required", "define_tool: tool '"+d.Name+"' must declare its effects (effect: [...])")
		}
	}
	return nil
}
