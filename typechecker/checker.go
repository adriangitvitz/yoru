package typechecker

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/adriangitvitz/yoru/flow"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
)

type CheckResult struct {
	Errors   []string
	Warnings []string
}

func CheckSourceWithHostGlobals(src string, hostGlobals []string) *CheckResult {
	prog, errs := parseForCheck(src)
	if errs != nil {
		return errs
	}
	c := NewChecker()
	c.hostGlobals = hostGlobals
	return c.Check(prog)
}

func parseForCheck(src string) (*parser.Program, *CheckResult) {
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		result := &CheckResult{}
		for _, e := range p.Errors() {
			result.Errors = append(result.Errors, "parse error: "+e)
		}
		return nil, result
	}
	return prog, nil
}

func CheckSource(src string) *CheckResult {
	return CheckSourceWithHostGlobals(src, nil)
}

type Binding struct {
	Type       Type
	Capability string
	Mutable    bool
	Consumed   bool
	Literal    *parser.ObjectLiteral
}

type Scope struct {
	parent   *Scope
	bindings map[string]*Binding
}

func newScope(parent *Scope) *Scope {
	return &Scope{parent: parent, bindings: make(map[string]*Binding)}
}

func (s *Scope) define(name string, b *Binding) {
	s.bindings[name] = b
}

func (s *Scope) lookup(name string) (*Binding, bool) {
	if b, ok := s.bindings[name]; ok {
		return b, true
	}
	if s.parent != nil {
		return s.parent.lookup(name)
	}
	return nil, false
}

func (s *Scope) localLookup(name string) (*Binding, bool) {
	b, ok := s.bindings[name]
	return b, ok
}

type Checker struct {
	globalTypes  map[string]Type
	globalFns    map[string]*FnType
	globalActors map[string]*ActorType
	scope        *Scope
	errors       []string
	warnings     []string

	currentFnName      string
	currentFnReturn    Type
	currentFnEffects   []string
	usedEffects        map[string]bool
	handledEffects     map[string]bool
	insideActor        bool
	currentActorName   string
	knownFnEffects     map[string][]string
	globalTools        map[string]*parser.ToolDecl
	globalAgents       map[string]*parser.AgentDecl
	globalCapabilities map[string]*parser.CapabilityDecl
	preludeOwned       map[string]bool
	builtinObjects     map[string]bool
	literalFieldTypes  map[*parser.ObjectLiteral]map[string]Type
	bodyHasReturn      bool
	hostGlobals        []string

	knownEffects map[string]bool

	objectDecls  map[string]*parser.ObjectDecl
	enumDecls    map[string]*parser.EnumDecl
	loopDepth    int
	fnCtx        *fnContext
	messages     map[string]bool
	closureScope *Scope
	selfType     Type
	implsOf      map[string]map[string]bool
	effectDecls  map[string]*parser.EffectDecl
	runTargets   map[string]bool
	unknownRuns  []string
	mintsTools   bool
	implMethods  map[string]map[string]*parser.FnDecl
	protocols    map[string]*parser.ProtocolDecl
}

func defaultKnownEffects() map[string]bool {
	return map[string]bool{
		"HTTP": true, "DB": true, "IO": true, "LLM": true, "Log": true,
		"Agent": true, "Stream": true, "Spawn": true, "Metric": true, "Clock": true,
		"Crypto": true, "Time": true, "JSON": true, "Redis": true, "Rabbit": true, "SQS": true, "Kafka": true,
		"Subprocess": true, "Checkpoint": true, "Cred": true, "Label": true,
		"FS": true, "Path": true, "Fuzzy": true, "Diff": true,
	}
}

var ambientEffects = map[string]bool{"FS": true}

var builtinTypes = map[string]Type{
	"Int":      TypeInt,
	"Float":    TypeFloat,
	"String":   TypeString,
	"Bool":     TypeBool,
	"Nil":      TypeNil,
	"Void":     TypeVoid,
	"Bytes":    &BuiltinType{Name: "Bytes"},
	"Function": &BuiltinType{Name: "Function"},
	"Request":  TypeUnknown,
	"Response": TypeUnknown,
	"Result":   TypeUnknown,
	"Option":   TypeUnknown,
	"List":     TypeUnknown,
	"Map":      TypeUnknown,
	"Object":   TypeUnknown,
	"Actor":    TypeUnknown,
	"Error":    TypeUnknown,
}

func NewChecker() *Checker {
	c := &Checker{
		globalTypes:        make(map[string]Type),
		globalFns:          make(map[string]*FnType),
		globalActors:       make(map[string]*ActorType),
		scope:              newScope(nil),
		knownFnEffects:     make(map[string][]string),
		globalTools:        make(map[string]*parser.ToolDecl),
		globalAgents:       make(map[string]*parser.AgentDecl),
		globalCapabilities: make(map[string]*parser.CapabilityDecl),
		preludeOwned:       make(map[string]bool),
		builtinObjects:     make(map[string]bool),
		literalFieldTypes:  make(map[*parser.ObjectLiteral]map[string]Type),
		usedEffects:        make(map[string]bool),
		handledEffects:     make(map[string]bool),
		knownEffects:       defaultKnownEffects(),
		objectDecls:        make(map[string]*parser.ObjectDecl),
		enumDecls:          make(map[string]*parser.EnumDecl),
		messages:           make(map[string]bool),
		implsOf:            make(map[string]map[string]bool),
		effectDecls:        make(map[string]*parser.EffectDecl),
		runTargets:         make(map[string]bool),
		implMethods:        make(map[string]map[string]*parser.FnDecl),
		protocols:          make(map[string]*parser.ProtocolDecl),
	}
	c.installBuiltinObjects()
	return c
}

func (c *Checker) addError(msg string) {
	c.errors = append(c.errors, msg)
}

func (c *Checker) pushScope() {
	c.scope = newScope(c.scope)
}

func (c *Checker) popScope() {
	c.scope = c.scope.parent
}

func (c *Checker) resolveType(typeExpr string) Type {
	if typeExpr == "" {
		return TypeVoid
	}
	if t, ok := builtinTypes[typeExpr]; ok {
		return t
	}
	if t, ok := c.globalTypes[typeExpr]; ok {
		return t
	}
	if typeExpr == "Self" && c.selfType != nil {
		return c.selfType
	}
	if _, ok := c.protocols[typeExpr]; ok {
		return &ProtocolType{Name: typeExpr}
	}
	if strings.HasPrefix(typeExpr, "[") && strings.HasSuffix(typeExpr, "]") {
		inner := typeExpr[1 : len(typeExpr)-1]
		elem := c.resolveType(inner)
		if elem != nil {
			return &ListType{Element: elem}
		}
	}
	if idx := strings.Index(typeExpr, "["); idx > 0 {
		return &BuiltinType{Name: typeExpr}
	}
	return nil
}

func typesMatch(a, b Type) bool {
	if a == nil || b == nil {
		return true
	}
	if _, ok := a.(*ProtocolType); ok {
		return true
	}
	if _, ok := b.(*ProtocolType); ok {
		return true
	}
	if _, ok := a.(*UnknownType); ok {
		return true
	}
	if _, ok := b.(*UnknownType); ok {
		return true
	}
	return a.TypeName() == b.TypeName()
}

func (c *Checker) Check(prog *parser.Program) *CheckResult {
	c.collectDeclarations(prog)
	c.checkBodies(prog)
	c.reportUnknownRunTargets()
	return &CheckResult{Errors: c.errors, Warnings: c.warnings}
}

func (c *Checker) reportUnknownRunTargets() {
	if !c.mintsTools {
		for _, name := range c.unknownRuns {
			c.addError(fmt.Sprintf("undefined pipeline, tool or mesh '%s'", name))
		}
	}
	c.unknownRuns = nil
}

func (c *Checker) collectDeclarations(prog *parser.Program) {
	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *parser.ObjectDecl:
			c.collectObjectDecl(s)
		case *parser.EnumDecl:
			c.collectEnumDecl(s)
		case *parser.FnDecl:
			c.collectFnDecl(s)
		case *parser.ActorDecl:
			c.collectActorDecl(s)
		case *parser.AgentDecl:
			c.globalActors[s.Name] = &ActorType{Name: s.Name}
			c.globalAgents[s.Name] = s
			c.globalTypes[s.Name] = c.globalActors[s.Name]
		case *parser.MCPImportDecl:
			for _, t := range s.Tools {
				c.globalTools[s.Name+"."+t.Name] = &parser.ToolDecl{
					Name: s.Name + "." + t.Name, Effects: t.Effects, EffectsDeclared: t.EffectsDeclared,
				}
			}
		case *parser.ToolDecl:
			c.globalTools[s.Name] = s
		case *parser.CapabilityDecl:
			c.globalCapabilities[s.Name] = s
			for _, l := range s.AllowFlow {
				if l != "untrusted" && l != "private" {
					c.addError(fmt.Sprintf("capability '%s': unknown flow label '%s'", s.Name, l))
				}
			}
		case *parser.EffectDecl:
			c.knownEffects[s.Name] = true
			c.effectDecls[s.Name] = s
		case *parser.PipelineDecl:
			c.runTargets[s.Name] = true
		case *parser.MeshDecl:
			c.runTargets[s.Name] = true
		case *parser.ProtocolDecl:
			c.protocols[s.Name] = s
		case *parser.ImplDecl:
			if c.implMethods[s.Target] == nil {
				c.implMethods[s.Target] = make(map[string]*parser.FnDecl)
			}
			for _, m := range s.Methods {
				if prev, dup := c.implMethods[s.Target][m.Name]; dup && prev != m {
					c.addError(fmt.Sprintf("method '%s' is defined twice for %s", m.Name, s.Target))
					continue
				}
				c.implMethods[s.Target][m.Name] = m
			}
			if s.Protocol != "" {
				if c.implsOf[s.Target] == nil {
					c.implsOf[s.Target] = make(map[string]bool)
				}
				c.implsOf[s.Target][s.Protocol] = true
			}
		case *parser.ExportStatement:
			switch inner := s.Inner.(type) {
			case *parser.ObjectDecl:
				c.collectObjectDecl(inner)
			case *parser.EnumDecl:
				c.collectEnumDecl(inner)
			case *parser.FnDecl:
				c.collectFnDecl(inner)
			case *parser.ActorDecl:
				c.collectActorDecl(inner)
			}
		case *parser.ImportStatement:
		}
	}
	c.fillObjectFields(prog)
}

func (c *Checker) collectObjectDecl(decl *parser.ObjectDecl) {
	if _, exists := c.globalTypes[decl.Name]; exists && !c.preludeOwned[decl.Name] {
		c.addError(fmt.Sprintf("type '%s' already declared", decl.Name))
		return
	}
	obj := &ObjectType{Name: decl.Name, Fields: make(map[string]Type)}
	c.globalTypes[decl.Name] = obj
}

func (c *Checker) collectEnumDecl(decl *parser.EnumDecl) {
	if _, exists := c.globalTypes[decl.Name]; exists && !c.preludeOwned[decl.Name] {
		c.addError(fmt.Sprintf("type '%s' already declared", decl.Name))
		return
	}
	c.globalTypes[decl.Name] = &EnumType{Name: decl.Name, Variants: make(map[string][]Type)}
	c.enumDecls[decl.Name] = decl
}

func (c *Checker) collectFnDecl(decl *parser.FnDecl) {
	ft := &FnType{
		Name:       decl.Name,
		ReturnType: c.resolveType(decl.ReturnType),
		Effects:    decl.Effects,
	}
	for _, p := range decl.Params {
		if p.Name == "self" {
			continue
		}
		ft.Params = append(ft.Params, c.resolveType(p.TypeExpr))
		ft.ParamNames = append(ft.ParamNames, p.Name)
		if p.Default == nil {
			ft.Required++
		}
	}
	c.globalFns[decl.Name] = ft
	c.knownFnEffects[decl.Name] = decl.Effects
}

func (c *Checker) collectActorDecl(decl *parser.ActorDecl) {
	if _, exists := c.globalTypes[decl.Name]; exists && !c.preludeOwned[decl.Name] {
		c.addError(fmt.Sprintf("type '%s' already declared", decl.Name))
		return
	}
	actor := &ActorType{
		Name:     decl.Name,
		States:   make(map[string]Type),
		Receives: make(map[string]*ReceiveType),
	}
	for _, sf := range decl.States {
		actor.States[sf.Name] = c.resolveType(sf.TypeExpr)
	}
	for _, rb := range decl.Receives {
		rt := &ReceiveType{
			Params:     make(map[string]Type),
			ReturnType: c.resolveType(rb.ReturnType),
			Signature:  &FnType{Name: rb.MessageType, Kind: "message"},
			ReplyType:  rb.ReturnType,
		}
		for _, p := range rb.Params {
			pt := c.resolveType(p.TypeExpr)
			rt.Params[p.Name] = pt
			if pt == nil {
				pt = TypeUnknown
			}
			rt.Signature.Params = append(rt.Signature.Params, pt)
			rt.Signature.ParamNames = append(rt.Signature.ParamNames, p.Name)
			if p.Default == nil {
				rt.Signature.Required++
			}
		}
		actor.Receives[rb.MessageType] = rt
		c.messages[rb.MessageType] = true
	}
	c.globalTypes[decl.Name] = actor
	c.globalActors[decl.Name] = actor
}

func (c *Checker) checkBodies(prog *parser.Program) {
	for _, name := range c.hostGlobals {
		if _, declared := c.globalFns[name]; !declared && !knownBuiltins[name] {
			c.scope.define(name, &Binding{Type: TypeUnknown, Capability: "ref"})
		}
	}
	for _, stmt := range prog.Statements {
		if export, ok := stmt.(*parser.ExportStatement); ok {
			stmt = export.Inner
		}
		switch s := stmt.(type) {
		case *parser.LetStatement:
			c.predeclareTopLevel(s.Name, &Binding{Type: c.declaredTypeOrUnknown(s.TypeExpr), Capability: capOrDefault(s.Capability)})
		case *parser.MutStatement:
			c.predeclareTopLevel(s.Name, &Binding{Type: c.declaredTypeOrUnknown(s.TypeExpr), Capability: capOrDefault(s.Capability), Mutable: true})
		}
	}

	c.checkTopLevelStatements(prog)

	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *parser.ObjectDecl:
			c.checkObjectFields(s)
		case *parser.EnumDecl:
			c.checkEnumVariants(s)
		case *parser.FnDecl:
			c.checkFnDecl(s)
		case *parser.ActorDecl:
			c.checkActorDecl(s)
		case *parser.ToolDecl:
			c.checkToolDecl(s)
		case *parser.AgentDecl:
			c.checkAgentDecl(s)
		case *parser.EvalDecl:
			c.checkEvalDecl(s)
		case *parser.MCPImportDecl:
			c.checkMCPImportDecl(s)
		case *parser.PipelineDecl:
			c.checkPipelineDecl(s)
		case *parser.MCPDecl:
			c.checkMCPDecl(s)
		case *parser.ServiceDecl:
			c.checkServiceDecl(s)
		case *parser.ImplDecl:
			c.checkImplDecl(s)
		case *parser.ExportStatement:
			switch inner := s.Inner.(type) {
			case *parser.ObjectDecl:
				c.checkObjectFields(inner)
			case *parser.EnumDecl:
				c.checkEnumVariants(inner)
			case *parser.FnDecl:
				c.checkFnDecl(inner)
			case *parser.ActorDecl:
				c.checkActorDecl(inner)
			}
		case *parser.ImportStatement:
		}
	}
}

func (c *Checker) predeclareTopLevel(name string, b *Binding) {
	if _, exists := c.scope.localLookup(name); exists {
		c.addError(fmt.Sprintf("'%s' already declared in this scope", name))
		return
	}
	c.scope.define(name, b)
}

func (c *Checker) checkTopLevelStatements(prog *parser.Program) {
	prevCtx := c.fnCtx
	c.fnCtx = &fnContext{topLevel: true}
	defer func() { c.fnCtx = prevCtx }()
	c.inEffectScope(func() {
		for _, stmt := range prog.Statements {
			if export, ok := stmt.(*parser.ExportStatement); ok {
				stmt = export.Inner
			}
			switch s := stmt.(type) {
			case *parser.LetStatement:
				c.inferTopLevelBinding(s.Name, s.TypeExpr, s.Value, false)
			case *parser.MutStatement:
				c.inferTopLevelBinding(s.Name, s.TypeExpr, s.Value, true)
			case *parser.ExpressionStatement, *parser.LetDestructureStatement:
				c.checkStatement(stmt)
			}
		}
	})
}

func (c *Checker) inferTopLevelBinding(name, typeExpr string, value parser.Expression, mutable bool) {
	valueType := c.inferExprType(value)
	b, ok := c.scope.localLookup(name)
	if !ok {
		return
	}
	if typeExpr != "" {
		if !typesMatch(b.Type, valueType) {
			c.addError(fmt.Sprintf("type mismatch: expected %s, got %s",
				b.Type.TypeName(), valueType.TypeName()))
		}
		return
	}
	if mutable && valueType == TypeNil {
		valueType = TypeUnknown
	}
	b.Type = valueType
}

func (c *Checker) checkObjectFields(decl *parser.ObjectDecl) {
	for _, f := range decl.Fields {
		if c.resolveType(f.TypeExpr) == nil {
			c.addError(fmt.Sprintf("unknown type '%s'", f.TypeExpr))
		}
	}
}

func (c *Checker) fillObjectFields(prog *parser.Program) {
	for _, stmt := range prog.Statements {
		decl, ok := stmt.(*parser.ObjectDecl)
		if !ok {
			if exp, isExport := stmt.(*parser.ExportStatement); isExport {
				decl, ok = exp.Inner.(*parser.ObjectDecl)
			}
		}
		if !ok {
			continue
		}
		obj, isObj := c.globalTypes[decl.Name].(*ObjectType)
		if !isObj {
			continue
		}
		c.objectDecls[decl.Name] = decl
		for _, f := range decl.Fields {
			if ft := c.resolveType(f.TypeExpr); ft != nil {
				obj.Fields[f.Name] = ft
			}
		}
	}
}

func (c *Checker) checkEnumVariants(decl *parser.EnumDecl) {
	for _, v := range decl.Variants {
		for _, f := range v.Fields {
			if c.resolveType(f.TypeExpr) == nil {
				c.addError(fmt.Sprintf("unknown type '%s'", f.TypeExpr))
			}
		}
	}
}

func (c *Checker) checkFnDecl(decl *parser.FnDecl) {
	c.pushScope()
	defer c.popScope()

	prevFnName := c.currentFnName
	prevFnReturn := c.currentFnReturn
	prevFnEffects := c.currentFnEffects
	prevReturn := c.bodyHasReturn

	prevLoop := c.loopDepth
	c.loopDepth = 0
	defer func() { c.loopDepth = prevLoop }()
	for _, p := range decl.Params {
		if p.Name != "self" && p.TypeExpr != "" && c.resolveType(p.TypeExpr) == nil {
			c.addError(fmt.Sprintf("unknown type '%s'", p.TypeExpr))
		}
	}
	c.currentFnName = decl.Name
	c.currentFnReturn = c.resolveType(decl.ReturnType)
	if c.currentFnReturn == nil {
		c.addError(fmt.Sprintf("unknown type '%s'", decl.ReturnType))
		c.currentFnReturn = TypeUnknown
	}
	prevCtx := c.fnCtx
	c.fnCtx = &fnContext{name: decl.Name, ret: c.currentFnReturn, declaredRet: decl.ReturnType}
	defer func() { c.fnCtx = prevCtx }()
	c.currentFnEffects = decl.Effects
	c.bodyHasReturn = false

	for _, p := range decl.Params {
		if p.Name == "self" {
			continue
		}
		c.scope.define(p.Name, &Binding{
			Type:       c.resolveType(p.TypeExpr),
			Capability: capOrDefault(p.Capability),
		})
	}

	c.inEffectScope(func() {
		bodyType := c.checkBlock(decl.Body)

		if decl.ReturnType != "" {
			if bodyType == nil || bodyType == TypeVoid {
				c.addError(fmt.Sprintf("must return %s but body may not return a value", decl.ReturnType))
			} else if !diverges(decl.Body) && !typesMatch(c.currentFnReturn, bodyType) {
				c.addError(fmt.Sprintf("return type mismatch: expected %s, got %s",
					c.currentFnReturn.TypeName(), bodyType.TypeName()))
			}
		}

		c.checkEffects(decl.Name, decl.Effects)
	})

	c.currentFnName = prevFnName
	c.currentFnReturn = prevFnReturn
	c.currentFnEffects = prevFnEffects
	c.bodyHasReturn = prevReturn
}

func (c *Checker) checkGovernedFnBody(fn *parser.FnDecl, declared []string, ef effectErrors) map[string]bool {
	used := map[string]bool{}
	if fn == nil || fn.Body == nil {
		return used
	}
	c.pushScope()
	defer c.popScope()

	prevFnName := c.currentFnName
	prevFnEffects := c.currentFnEffects
	c.currentFnName = fn.Name
	c.currentFnEffects = declared
	defer func() {
		c.currentFnName = prevFnName
		c.currentFnEffects = prevFnEffects
	}()

	for _, p := range fn.Params {
		if p.Name == "self" {
			continue
		}
		c.scope.define(p.Name, &Binding{
			Type:       c.resolveType(p.TypeExpr),
			Capability: capOrDefault(p.Capability),
		})
	}

	c.inEffectScope(func() {
		c.checkBlock(fn.Body)
		c.checkEffectsFormatted(declared, ef)
		for e := range c.usedEffects {
			used[e] = true
		}
	})
	return used
}

func (c *Checker) toolEffects(decl *parser.ToolDecl) []string {
	if decl.EffectsDeclared {
		return decl.Effects
	}
	reported := len(c.errors)
	used := c.checkGovernedFnBody(decl.RunFn, nil, effectErrors{
		undeclared: func(string) string { return "" },
	})
	c.errors = c.errors[:reported]
	effects := make([]string, 0, len(used))
	for e := range used {
		effects = append(effects, e)
	}
	sort.Strings(effects)
	return effects
}

func (c *Checker) effectsUsedByExpr(expr parser.Expression) map[string]bool {
	used := map[string]bool{}
	c.inEffectScope(func() {
		c.inferExprType(expr)
		for e := range c.usedEffects {
			used[e] = true
		}
	})
	return used
}

func (c *Checker) checkToolDecl(decl *parser.ToolDecl) {
	switch {
	case decl.Ungoverned && decl.EffectsDeclared:
		c.addError(fmt.Sprintf("tool '%s' declares effect: and ungoverned: — choose one", decl.Name))
	case decl.Ungoverned && decl.UngovernedReason == "":
		c.addError(fmt.Sprintf("tool '%s': ungoverned requires a non-empty reason", decl.Name))
	case !decl.Ungoverned && !decl.EffectsDeclared:
		c.addError(fmt.Sprintf(`tool '%s' must declare its effects (effect: [...]) or opt out with ungoverned: "<reason>"`, decl.Name))
	}
	if decl.EffectsDeclared {
		if decl.RunFn != nil && len(decl.RunFn.Effects) > 0 &&
			!sameEffectSet(decl.RunFn.Effects, decl.Effects) {
			c.addError(fmt.Sprintf("tool '%s' run effect set differs from declared", decl.Name))
		}
		c.checkGovernedFnBody(decl.RunFn, decl.Effects, effectErrors{
			undeclared: func(e string) string {
				return fmt.Sprintf("tool '%s' run: effect '%s' used but not declared", decl.Name, e)
			},
			unused: func(e string) string {
				return fmt.Sprintf("tool '%s' run: effect '%s' declared but never used", decl.Name, e)
			},
		})
	}

	if len(decl.Capabilities) > 0 {
		authorized := c.authorizedEffects(decl.Capabilities, func(capName string) {
			c.addError(fmt.Sprintf("tool '%s': capability '%s' is not declared", decl.Name, capName))
		})
		for _, e := range decl.Effects {
			if !authorized[e] {
				c.addError(fmt.Sprintf("tool '%s': effect '%s' not authorized by its declared capabilities", decl.Name, e))
			}
		}
	}
}

func (c *Checker) authorizedEffects(capNames []string, onUndeclared func(string)) map[string]bool {
	authorized := map[string]bool{}
	for _, capName := range capNames {
		grant, ok := c.globalCapabilities[capName]
		if !ok {
			onUndeclared(capName)
			continue
		}
		for _, e := range grant.Effects {
			authorized[e] = true
		}
	}
	return authorized
}

func (c *Checker) checkAgentDecl(decl *parser.AgentDecl) {
	if decl.DeprecatedBudgetTokens {
		c.warnings = append(c.warnings, fmt.Sprintf("agent '%s': budget_tokens is deprecated: it is the per-request max_tokens; use max_tokens, or budget { tokens: N } for a cumulative cap", decl.Name))
	}
	for _, toolName := range decl.Tools {
		if _, ok := c.globalTools[toolName]; !ok {
			c.addError(fmt.Sprintf("agent '%s': tool '%s' is not declared", decl.Name, toolName))
		}
	}
	if decl.Budget != nil && decl.Budget.FallbackAgent != "" {
		if _, ok := c.globalActors[decl.Budget.FallbackAgent]; !ok {
			c.addError(fmt.Sprintf("agent '%s': budget fallback '%s' is not a declared agent", decl.Name, decl.Budget.FallbackAgent))
		}
	}
	if len(decl.Effects) == 0 {
		return
	}
	defer c.checkTrifecta(decl)
	declaredSet := make(map[string]bool, len(decl.Effects))
	for _, e := range decl.Effects {
		declaredSet[e] = true
	}
	for _, toolName := range decl.Tools {
		tool, ok := c.globalTools[toolName]
		if !ok {
			continue
		}
		for _, eff := range c.toolEffects(tool) {
			if !declaredSet[eff] {
				c.addError(fmt.Sprintf("agent '%s': tool '%s' requires effect '%s' not declared by the agent",
					decl.Name, toolName, eff))
			}
		}
	}

	if len(decl.Capabilities) > 0 {
		held := make(map[string]bool, len(decl.Capabilities))
		for _, capName := range decl.Capabilities {
			if _, ok := c.globalCapabilities[capName]; !ok {
				c.addError(fmt.Sprintf("agent '%s': capability '%s' is not declared", decl.Name, capName))
				continue
			}
			held[capName] = true
		}
		for _, toolName := range decl.Tools {
			tool, ok := c.globalTools[toolName]
			if !ok {
				continue
			}
			for _, capName := range tool.Capabilities {
				if !held[capName] {
					c.addError(fmt.Sprintf("agent '%s': tool '%s' requires capability '%s' the agent does not hold",
						decl.Name, toolName, capName))
				}
			}
		}
	}
}

func (c *Checker) checkPipelineStages(decl *parser.PipelineDecl) {
	prevUsed, prevFn := c.usedEffects, c.fnCtx
	c.usedEffects = make(map[string]bool)
	defer func() { c.usedEffects, c.fnCtx = prevUsed, prevFn }()
	elem := Type(TypeUnknown)
	producer := "the source"
	transform := 0
	for _, stage := range decl.Stages {
		if stage.Expr == nil {
			continue
		}
		switch stage.Kind {
		case "source":
			src := stage.Expr
			if call, ok := src.(*parser.CallExpression); ok && len(call.Args) == 1 {
				if fa, ok := call.Function.(*parser.FieldAccessExpression); ok && fa.Field == "of" {
					if id, ok := fa.Left.(*parser.Identifier); ok && id.Value == "List" {
						src = call.Args[0].Value
					}
				}
			}
			t := c.inferExprType(src)
			if lt, ok := t.(*ListType); ok {
				if lt.Element != nil {
					elem = lt.Element
				}
			} else if isConcrete(t) && t.TypeName() != "List" {
				c.addError(fmt.Sprintf("pipeline '%s': source must be a List, got %s", decl.Name, t.TypeName()))
			}
		case "partition":
			if il, ok := stage.Expr.(*parser.IntegerLiteral); ok && il.Value < 1 {
				c.addError(fmt.Sprintf("pipeline '%s': partition must be at least 1, got %d", decl.Name, il.Value))
			}
		case "transform":
			transform++
			t := c.inferExprType(stage.Expr)
			ft, isFn := t.(*FnType)
			if !isFn {
				if isConcrete(t) {
					c.addError(fmt.Sprintf("pipeline '%s': transform %d is not a function (got %s)", decl.Name, transform, t.TypeName()))
				}
				elem, producer = TypeUnknown, fmt.Sprintf("transform %d", transform)
				continue
			}
			if len(ft.Params) > 0 {
				want := ft.Params[0]
				if isConcrete(want) && isConcrete(elem) && !sameType(want, elem) {
					c.addError(fmt.Sprintf("pipeline '%s': transform %d takes %s, but %s produces %s", decl.Name, transform, want.TypeName(), producer, elem.TypeName()))
				}
			}
			elem, producer = TypeUnknown, fmt.Sprintf("transform %d", transform)
			if rt := ft.ReturnType; rt != nil && isConcrete(rt) && rt != TypeVoid {
				name := rt.TypeName()
				if !strings.HasPrefix(name, "Result") && !strings.HasPrefix(name, "Option") {
					elem = rt
				}
			}
		case "sink":
			c.inferExprType(stage.Expr)
		}
	}
}

func (c *Checker) checkPipelineDecl(decl *parser.PipelineDecl) {
	c.checkPipelineStages(decl)
	if len(decl.Effects) == 0 {
		return
	}
	declaredSet := make(map[string]bool, len(decl.Effects))
	for _, e := range decl.Effects {
		declaredSet[e] = true
	}
	for _, stage := range decl.Stages {
		if stage.Expr == nil {
			continue
		}
		for effect := range c.effectsUsedByExpr(stage.Expr) {
			if !declaredSet[effect] {
				c.addError(fmt.Sprintf("pipeline '%s' stage '%s': effect '%s' used but not declared",
					decl.Name, stage.Kind, effect))
			}
		}
	}
}

func (c *Checker) checkServiceRoutes(decl *parser.ServiceDecl) {
	for _, route := range decl.Routes {
		label := route.Method + " " + route.Pattern
		name, params := route.Handler, []string(nil)
		if route.InlineHandler != nil {
			name = route.InlineHandler.Name
			for _, p := range route.InlineHandler.Params {
				params = append(params, p.Name)
			}
		} else if ft, ok := c.globalFns[route.Handler]; ok {
			params = ft.ParamNames
		} else {
			c.addError(fmt.Sprintf("service '%s' route '%s': handler '%s' is not defined", decl.Name, label, route.Handler))
			continue
		}
		bound := map[string]bool{"req": true}
		for _, seg := range strings.Split(decl.Prefix+route.Pattern, "/") {
			if strings.HasPrefix(seg, ":") {
				bound[seg[1:]] = true
			}
		}
		if route.Method == "POST" || route.Method == "PUT" || route.Method == "PATCH" {
			bound["body"] = true
		}
		for _, p := range params {
			if !bound[p] {
				c.addError(fmt.Sprintf("service '%s' route '%s': handler '%s' parameter '%s' is not bound — a handler takes req, the route's path parameters and, on POST/PUT/PATCH, body",
					decl.Name, label, name, p))
			}
		}
	}
}

func (c *Checker) checkServiceDecl(decl *parser.ServiceDecl) {
	c.checkServiceRoutes(decl)
	if len(decl.Effects) == 0 {
		return
	}
	declaredSet := make(map[string]bool, len(decl.Effects))
	for _, e := range decl.Effects {
		declaredSet[e] = true
	}
	for _, route := range decl.Routes {
		label := route.Method + " " + route.Pattern
		if route.InlineHandler != nil {
			c.checkGovernedFnBody(route.InlineHandler, decl.Effects, effectErrors{
				undeclared: func(e string) string {
					return fmt.Sprintf("service '%s' route '%s': effect '%s' used but not declared",
						decl.Name, label, e)
				},
				unused: nil,
			})
			continue
		}
		for _, eff := range c.knownFnEffects[route.Handler] {
			if !declaredSet[eff] {
				c.addError(fmt.Sprintf("service '%s' route '%s': effect '%s' used but not declared",
					decl.Name, label, eff))
			}
		}
	}
}

func (c *Checker) checkActorDecl(decl *parser.ActorDecl) {
	prevInsideActor := c.insideActor
	prevActorName := c.currentActorName
	c.insideActor = true
	c.currentActorName = decl.Name
	defer func() {
		c.insideActor = prevInsideActor
		c.currentActorName = prevActorName
	}()

	actor := c.globalActors[decl.Name]

	for _, sf := range decl.States {
		if sf.Default != nil {
			defaultType := c.inferExprType(sf.Default)
			stateType := actor.States[sf.Name]
			if !typesMatch(stateType, defaultType) {
				c.addError(fmt.Sprintf("type mismatch in state '%s': expected %s, got %s",
					sf.Name, stateType.TypeName(), defaultType.TypeName()))
			}
		}
	}

	for _, rb := range decl.Receives {
		c.checkReceiveBlock(&rb, actor)
	}
}

func (c *Checker) checkReceiveBlock(rb *parser.ReceiveBlock, actor *ActorType) {
	c.pushScope()
	defer c.popScope()

	c.scope.define("self", &Binding{
		Type:       actor,
		Capability: "ref",
	})

	for _, p := range rb.Params {
		c.scope.define(p.Name, &Binding{
			Type:       c.resolveType(p.TypeExpr),
			Capability: capOrDefault(p.Capability),
		})
	}

	bodyType := c.checkBlock(rb.Body)

	if rb.ReturnType != "" {
		declaredReturn := c.resolveType(rb.ReturnType)
		if bodyType != nil && declaredReturn != nil && !typesMatch(declaredReturn, bodyType) {
			c.addError(fmt.Sprintf("receive '%s' return type mismatch: expected %s, got %s",
				rb.MessageType, declaredReturn.TypeName(), bodyType.TypeName()))
		}
	}
}

func (c *Checker) checkBlock(block *parser.BlockExpression) Type {
	if block == nil {
		return TypeVoid
	}
	var lastType Type
	for _, stmt := range block.Statements {
		lastType = c.checkStatement(stmt)
	}
	return lastType
}

func (c *Checker) checkStatement(stmt parser.Statement) Type {
	switch s := stmt.(type) {
	case *parser.LetStatement:
		return c.checkLetStatement(s)
	case *parser.MutStatement:
		return c.checkMutStatement(s)
	case *parser.ReturnStatement:
		return c.checkReturnStatement(s)
	case *parser.BreakStatement:
		if c.loopDepth == 0 {
			c.addError("'break' outside loop")
		}
		return TypeVoid
	case *parser.ContinueStatement:
		if c.loopDepth == 0 {
			c.addError("'continue' outside loop")
		}
		return TypeVoid
	case *parser.ExpressionStatement:
		return c.inferExprType(s.Expression)
	case *parser.ImportStatement:
		return TypeVoid
	case *parser.LetDestructureStatement:
		c.inferExprType(s.Value)
		for _, name := range s.Pattern.Names {
			c.scope.define(name, &Binding{Type: TypeUnknown, Capability: "ref"})
		}
		if s.Pattern.RestName != "" {
			c.scope.define(s.Pattern.RestName, &Binding{Type: TypeUnknown, Capability: "ref"})
		}
		return TypeVoid
	case *parser.ExportStatement:
		return c.checkStatement(s.Inner)
	}
	return TypeVoid
}

func (c *Checker) checkLetStatement(stmt *parser.LetStatement) Type {
	if _, exists := c.scope.localLookup(stmt.Name); exists {
		c.addError(fmt.Sprintf("'%s' already declared in this scope", stmt.Name))
		return TypeVoid
	}

	c.checkLetValueIso(stmt.Value)

	if lam, ok := stmt.Value.(*parser.LambdaExpression); ok && stmt.TypeExpr == "" {
		c.scope.define(stmt.Name, &Binding{Type: c.lambdaSignature(lam), Capability: capOrDefault(stmt.Capability)})
	}
	valueType := c.inferExprType(stmt.Value)
	cap := capOrDefault(stmt.Capability)

	if stmt.TypeExpr != "" {
		declaredType := c.resolveType(stmt.TypeExpr)
		if !typesMatch(declaredType, valueType) {
			c.addError(fmt.Sprintf("type mismatch: expected %s, got %s",
				declaredType.TypeName(), valueType.TypeName()))
		}
		c.scope.define(stmt.Name, &Binding{
			Type:       declaredType,
			Capability: cap,
		})
	} else {
		lit, _ := stmt.Value.(*parser.ObjectLiteral)
		c.scope.define(stmt.Name, &Binding{
			Type:       valueType,
			Capability: cap,
			Literal:    lit,
		})
	}
	return TypeVoid
}

func (c *Checker) declaredTypeOrUnknown(typeExpr string) Type {
	if typeExpr == "" {
		return TypeUnknown
	}
	return c.resolveType(typeExpr)
}

func (c *Checker) checkLetValueIso(expr parser.Expression) {
	ident, ok := expr.(*parser.Identifier)
	if !ok {
		return
	}
	b, found := c.scope.lookup(ident.Value)
	if !found {
		return
	}
	if b.Capability == "iso" {
		if b.Consumed {
			c.addError(fmt.Sprintf("iso variable '%s' was already consumed", ident.Value))
		} else {
			c.addError(fmt.Sprintf("iso variable '%s' cannot be aliased", ident.Value))
		}
	}
}

func (c *Checker) checkMutStatement(stmt *parser.MutStatement) Type {
	if _, exists := c.scope.localLookup(stmt.Name); exists {
		c.addError(fmt.Sprintf("'%s' already declared in this scope", stmt.Name))
		return TypeVoid
	}

	valueType := c.inferExprType(stmt.Value)
	cap := capOrDefault(stmt.Capability)

	if stmt.TypeExpr != "" {
		declaredType := c.resolveType(stmt.TypeExpr)
		if !typesMatch(declaredType, valueType) {
			c.addError(fmt.Sprintf("type mismatch: expected %s, got %s",
				declaredType.TypeName(), valueType.TypeName()))
		}
		c.scope.define(stmt.Name, &Binding{
			Type:       declaredType,
			Capability: cap,
			Mutable:    true,
		})
	} else {
		if valueType == TypeNil {
			valueType = TypeUnknown
		}
		c.scope.define(stmt.Name, &Binding{
			Type:       valueType,
			Capability: cap,
			Mutable:    true,
		})
	}
	return TypeVoid
}

func (c *Checker) checkReturnStatement(stmt *parser.ReturnStatement) Type {
	c.bodyHasReturn = true
	if stmt.Value == nil {
		return TypeVoid
	}
	t := c.inferExprType(stmt.Value)
	if ctx := c.fnCtx; ctx != nil && !ctx.topLevel && ctx.ret != nil && isConcrete(ctx.ret) && isConcrete(t) && !typesMatch(ctx.ret, t) {
		c.addError(fmt.Sprintf("return type mismatch: expected %s, got %s", ctx.ret.TypeName(), t.TypeName()))
	}
	return t
}

func (c *Checker) inferExprType(expr parser.Expression) Type {
	if expr == nil {
		return TypeVoid
	}
	switch e := expr.(type) {
	case *parser.IntegerLiteral:
		return TypeInt
	case *parser.FloatLiteral:
		return TypeFloat
	case *parser.StringLiteral:
		return TypeString
	case *parser.BooleanLiteral:
		return TypeBool
	case *parser.NilLiteral:
		return TypeNil
	case *parser.Identifier:
		return c.inferIdentifier(e)
	case *parser.SelfExpression:
		if b, ok := c.scope.lookup("self"); ok {
			return b.Type
		}
		return TypeVoid
	case *parser.PrefixExpression:
		rt := c.inferExprType(e.Right)
		if !isConcrete(rt) {
			return rt
		}
		switch e.Operator {
		case "!":
			if rt != TypeBool {
				c.addError(fmt.Sprintf("operator '!' cannot be applied to %s", rt.TypeName()))
				return TypeUnknown
			}
		case "-":
			if rt != TypeInt && rt != TypeFloat {
				c.addError(fmt.Sprintf("operator '-' cannot be applied to %s", rt.TypeName()))
				return TypeUnknown
			}
		}
		return rt
	case *parser.InfixExpression:
		return c.inferInfix(e)
	case *parser.PostfixExpression:
		inner := c.inferExprType(e.Left)
		if e.Operator == "?" {
			if f, isFall := inner.(*FallibleType); isFall {
				if f.Err {
					c.checkTryContext(inner)
				}
				return f.without(false, true)
			}
			if t, ok := c.unwrappedType(inner); ok {
				c.checkTryContext(inner)
				return t
			}
		}
		return inner
	case *parser.CallExpression:
		return c.inferCall(e)
	case *parser.FieldAccessExpression:
		return c.inferFieldAccess(e)
	case *parser.AssignmentExpression:
		return c.checkAssignment(e)
	case *parser.SpawnExpression:
		return c.checkSpawn(e)
	case *parser.HandleExpression:
		return c.checkHandle(e)
	case *parser.IfExpression:
		return c.checkIf(e)
	case *parser.MatchExpression:
		return c.checkMatch(e)
	case *parser.BlockExpression:
		c.pushScope()
		t := c.checkBlock(e)
		c.popScope()
		return t
	case *parser.ObjectLiteral:
		return c.checkObjectLiteral(e)
	case *parser.LambdaExpression:
		return c.checkLambda(e)
	case *parser.ListLiteral:
		if len(e.Elements) == 0 {
			return &UnknownType{}
		}
		return &ListType{Element: c.listElementType(e)}
	case *parser.IndexExpression:
		left := c.inferExprType(e.Left)
		c.inferExprType(e.Index)
		if f, isFall := left.(*FallibleType); isFall {
			c.addError(fmt.Sprintf("cannot index %s — %s", f.TypeName(), handleHint(f)))
			return TypeUnknown
		}
		return elementTypeOf(left)
	case *parser.ForInExpression:
		iterType := c.inferExprType(e.Iterable)
		if _, isList := iterType.(*ListType); !isList && isConcrete(iterType) {
			if strings.HasPrefix(iterType.TypeName(), "Map") {
				c.addError("for-in requires a list, got Map (iterate m.keys() or m.entries())")
			} else {
				c.addError(fmt.Sprintf("for-in requires a list, got %s", iterType.TypeName()))
			}
		}
		c.pushScope()
		if e.Variable != "_" {
			c.scope.define(e.Variable, &Binding{Type: elementTypeOf(iterType), Capability: "ref", Mutable: true})
		}
		c.loopDepth++
		bodyType := c.checkBlock(e.Body)
		c.loopDepth--
		c.popScope()
		if bodyType != nil && bodyType != TypeVoid {
			return bodyType
		}
		return TypeUnknown
	case *parser.WhileExpression:
		c.requireBoolCondition("while", c.inferExprType(e.Condition))
		c.pushScope()
		c.loopDepth++
		c.checkBlock(e.Body)
		c.loopDepth--
		c.popScope()
		return TypeVoid
	case *parser.SuperExpression:
		return TypeUnknown
	case *parser.SpreadExpression:
		return c.inferExprType(e.Value)
	}
	return TypeVoid
}

func (c *Checker) inferIdentifier(ident *parser.Identifier) Type {
	if c.knownEffects[ident.Value] {
		return &EffectNamespaceType{Name: ident.Value}
	}
	b, ok := c.scope.lookup(ident.Value)
	if !ok {
		if ft, isFn := c.globalFns[ident.Value]; isFn {
			return ft
		}
		if isUppercase(ident.Value) || c.isGlobalCallable(ident.Value) {
			return TypeUnknown
		}
		c.addError(fmt.Sprintf("undefined variable '%s'", ident.Value))
		return TypeUnknown
	}
	return b.Type
}

func isUppercase(name string) bool {
	return len(name) > 0 && name[0] >= 'A' && name[0] <= 'Z'
}

func (c *Checker) isGlobalCallable(name string) bool {
	_, isFn := c.globalFns[name]
	return isFn || knownBuiltins[name]
}

func isZeroLiteral(e parser.Expression) bool {
	switch n := e.(type) {
	case *parser.IntegerLiteral:
		return n.Value == 0
	case *parser.FloatLiteral:
		return n.Value == 0
	}
	return false
}

func (c *Checker) inferInfix(expr *parser.InfixExpression) Type {
	if expr.Operator == "<-" {
		c.checkSendExpression(expr)
		return TypeVoid
	}

	leftType := c.inferExprType(expr.Left)
	rightType := c.inferExprType(expr.Right)

	switch expr.Operator {
	case "+", "-", "*", "/", "%":
		if expr.Operator == "/" || expr.Operator == "%" {
			if isZeroLiteral(expr.Right) {
				c.addError(map[string]string{"/": "division by zero", "%": "modulo by zero"}[expr.Operator])
			}
		}
		if !c.checkOperands(expr.Operator, expr.Operator, leftType, rightType) {
			return TypeUnknown
		}
		if leftType != nil && leftType != TypeVoid {
			return leftType
		}
		return rightType
	case "==", "!=", "<", ">", "<=", ">=":
		c.checkOperands(expr.Operator, expr.Operator, leftType, rightType)
		return TypeBool
	case "&&", "||":
		if isConcrete(leftType) && isConcrete(rightType) && (leftType != TypeBool || rightType != TypeBool) {
			c.addError(fmt.Sprintf("operator '%s' cannot be applied to %s and %s", expr.Operator, leftType.TypeName(), rightType.TypeName()))
		}
		return TypeBool
	case "??":
		if f, isFall := leftType.(*FallibleType); isFall {
			t := orUnknown(f.Value)
			if isConcrete(t) && isConcrete(rightType) && !sameType(t, rightType) {
				c.addError(fmt.Sprintf("fallback of '??' must be %s, got %s", t.TypeName(), rightType.TypeName()))
			}
			return t
		}
		if t, ok := c.unwrappedType(leftType); ok {
			if isConcrete(t) && isConcrete(rightType) && !sameType(t, rightType) {
				c.addError(fmt.Sprintf("fallback of '??' must be %s, got %s", t.TypeName(), rightType.TypeName()))
			}
			return t
		}
		if isConcrete(leftType) {
			return rightType
		}
		return TypeUnknown
	}
	return leftType
}

func (c *Checker) unwrappedType(t Type) (Type, bool) {
	if g, ok := t.(*GenericType); ok {
		if (g.Name == "Result" || g.Name == "Option") && len(g.Params) > 0 {
			return g.Params[0], true
		}
		return nil, false
	}
	b, ok := t.(*BuiltinType)
	if !ok {
		return nil, false
	}
	name := b.Name
	if name == "Result" || name == "Option" {
		return TypeUnknown, true
	}
	for _, prefix := range []string{"Result[", "Option["} {
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, "]") {
			continue
		}
		first := firstTypeArg(name[len(prefix) : len(name)-1])
		if resolved := c.resolveType(first); resolved != nil {
			return resolved, true
		}
		return TypeUnknown, true
	}
	return nil, false
}

func firstTypeArg(args string) string {
	depth := 0
	for i, r := range args {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case ',':
			if depth == 0 {
				return strings.TrimSpace(args[:i])
			}
		}
	}
	return strings.TrimSpace(args)
}

func (c *Checker) checkOperands(shown, op string, left, right Type) bool {
	if !isConcrete(left) || !isConcrete(right) {
		return true
	}
	if (op == "==" || op == "!=") && (left == TypeNil || right == TypeNil) {
		return true
	}
	if sameType(left, right) && operatorAccepts(op, left) {
		return true
	}
	c.addError(fmt.Sprintf("operator '%s' cannot be applied to %s and %s",
		shown, left.TypeName(), right.TypeName()))
	return false
}

func isConcrete(t Type) bool {
	if t == nil || t == TypeVoid {
		return false
	}
	_, unknown := t.(*UnknownType)
	return !unknown
}

func sameType(a, b Type) bool {
	al, aList := a.(*ListType)
	bl, bList := b.(*ListType)
	if aList && bList {
		return !isConcrete(al.Element) || !isConcrete(bl.Element) || sameType(al.Element, bl.Element)
	}
	return typesMatch(a, b)
}

func operatorAccepts(op string, operand Type) bool {
	name := operand.TypeName()
	switch op {
	case "==", "!=":
		return true
	case "+":
		return name == "Int" || name == "Float" || name == "String" || name == "Bytes"
	case "-", "*", "/", "%":
		return name == "Int" || name == "Float"
	case "<", ">", "<=", ">=":
		return name == "Int" || name == "Float" || name == "String"
	}
	return false
}

func (c *Checker) inferCall(expr *parser.CallExpression) Type {
	argTypes := make([]Type, len(expr.Args))
	for i, arg := range expr.Args {
		argTypes[i] = c.inferExprType(arg.Value)
	}

	switch fn := expr.Function.(type) {
	case *parser.Identifier:
		if b, local := c.scope.lookup(fn.Value); local {
			if ft, ok := b.Type.(*FnType); ok {
				c.checkCallArgs(fn.Value, ft, expr.Args, argTypes)
				if ft.ReturnType != nil {
					return ft.ReturnType
				}
			}
			return TypeUnknown
		}
		if fn.Value == "define_tool" {
			c.mintsTools = true
		}
		c.checkCallbackArity(fn.Value, argTypes)
		if ft, ok := c.globalFns[fn.Value]; ok {
			c.checkCallArgs(fn.Value, ft, expr.Args, argTypes)
			return c.inferFnCall(fn.Value)
		}
		if bs, ok := builtinSigs[fn.Value]; ok {
			return c.checkBuiltinCall(fn.Value, bs, expr.Args, argTypes)
		}
		if !knownBuiltins[fn.Value] && !c.messages[fn.Value] {
			c.addError(fmt.Sprintf("undefined function '%s'", fn.Value))
		}
		return TypeUnknown
	case *parser.FieldAccessExpression:
		return c.inferMethodCall(fn, expr.Args, argTypes)
	}

	c.inferExprType(expr.Function)
	return TypeUnknown
}

func (c *Checker) checkCallArgs(name string, ft *FnType, args []parser.CallArg, argTypes []Type) {
	who, of := "function '"+name+"'", "'"+name+"'"
	if ft.Kind == "message" {
		who, of = "message '"+name+"'", "message '"+name+"'"
	}
	if ft.Kind == "operation" {
		who = "operation '" + name + "'"
	}
	if len(args) > len(ft.ParamNames) || (len(args) < ft.Required && !hasNamedArg(args)) {
		c.addError(fmt.Sprintf("%s expects %s, got %d", who, arityText(ft), len(args)))
		return
	}
	supplied := make(map[string]bool, len(args))
	for i, arg := range args {
		idx, label := i, fmt.Sprintf("%d", i+1)
		if arg.Name != "" {
			idx = slices.Index(ft.ParamNames, arg.Name)
			if idx < 0 {
				c.addError(fmt.Sprintf("%s has no parameter '%s'", who, arg.Name))
				continue
			}
			label = "'" + arg.Name + "'"
		}
		supplied[ft.ParamNames[idx]] = true
		want := ft.Params[idx]
		if pt, isProto := want.(*ProtocolType); isProto {
			got := argTypes[i]
			_, isObj := got.(*ObjectType)
			_, isEnum := got.(*EnumType)
			_, gotProto := got.(*ProtocolType)
			if (isObj || isEnum) && !gotProto && !c.implements(got, pt.Name, map[string]bool{}) {
				c.addError(fmt.Sprintf("argument %s of %s: %s does not implement %s", label, of, got.TypeName(), pt.Name))
			}
			continue
		}
		if isConcrete(want) && isConcrete(argTypes[i]) && !sameType(want, argTypes[i]) {
			c.addError(fmt.Sprintf("argument %s of %s: expected %s, got %s",
				label, of, want.TypeName(), argTypes[i].TypeName()))
		}
	}
	for i := 0; i < ft.Required; i++ {
		if !supplied[ft.ParamNames[i]] && hasNamedArg(args) {
			c.addError(fmt.Sprintf("%s is missing argument '%s'", who, ft.ParamNames[i]))
		}
	}
}

func (c *Checker) checkBuiltinCall(name string, bs builtinSig, args []parser.CallArg, argTypes []Type) Type {
	if len(args) < bs.required || len(args) > len(bs.params) {
		ft := &FnType{ParamNames: make([]string, len(bs.params)), Required: bs.required}
		c.addError(fmt.Sprintf("function '%s' expects %s, got %d", name, arityText(ft), len(args)))
		return bs.ret(argTypes)
	}
	for i, want := range bs.params {
		if i >= len(argTypes) {
			break
		}
		if bs.sameTypeArgs && i > 0 {
			want = argTypes[0]
		}
		if isConcrete(want) && isConcrete(argTypes[i]) && !sameType(want, argTypes[i]) {
			c.addError(fmt.Sprintf("argument %d of '%s': expected %s, got %s",
				i+1, name, want.TypeName(), argTypes[i].TypeName()))
		}
	}
	return bs.ret(argTypes)
}

func hasNamedArg(args []parser.CallArg) bool {
	for _, a := range args {
		if a.Name != "" {
			return true
		}
	}
	return false
}

func arityText(ft *FnType) string {
	total := len(ft.ParamNames)
	if ft.Required == total {
		if total == 1 {
			return "1 argument"
		}
		return fmt.Sprintf("%d arguments", total)
	}
	return fmt.Sprintf("%d to %d arguments", ft.Required, total)
}

func (c *Checker) inferFnCall(fnName string) Type {
	if ft, ok := c.globalFns[fnName]; ok {
		for _, eff := range ft.Effects {
			c.recordEffect(eff)
		}
		if ft.ReturnType != nil {
			return ft.ReturnType
		}
		return TypeUnknown
	}
	return TypeUnknown
}

func (c *Checker) inferMethodCall(fa *parser.FieldAccessExpression, args []parser.CallArg, argTypes []Type) Type {
	leftType := c.inferExprType(fa.Left)
	if ns, ok := leftType.(*EffectNamespaceType); ok {
		c.recordEffect(ns.Name)
		if ns.Name == "Label" && (fa.Field == "endorse" || fa.Field == "declassify") {
			reason, isLit := parser.Expression(nil), false
			if len(args) >= 2 {
				reason = args[1].Value
				_, isLit = reason.(*parser.StringLiteral)
			}
			if len(args) < 2 || (isLit && strings.TrimSpace(reason.(*parser.StringLiteral).Value) == "") {
				c.addError(fmt.Sprintf("Label.%s needs a non-empty reason", fa.Field))
			}
		}
		if decl, custom := c.effectDecls[ns.Name]; custom {
			return c.checkEffectOperation(decl, fa.Field, args, argTypes)
		}
		ret, _ := c.checkBuiltinOperation(ns.Name, fa.Field, args, argTypes)
		return ret
	}
	if f, isFall := leftType.(*FallibleType); isFall {
		c.addError(fmt.Sprintf("cannot call '%s' on %s — %s", fa.Field, f.TypeName(), handleHint(f)))
		return TypeUnknown
	}
	if decl := c.enumDeclFor(fa.Left); decl != nil {
		return c.checkVariantConstruction(decl, fa.Field, args, argTypes)
	}
	if typeName := c.objectTypeNameFor(fa.Left); typeName != "" {
		m := c.lookupMethod(typeName, fa.Field, map[string]bool{})
		if m == nil {
			c.addError(fmt.Sprintf("%s has no method '%s'", typeName, fa.Field))
			return TypeUnknown
		}
		return c.checkMethodInvocation(m, typeName, fa.Field, args, argTypes)
	}
	if id, ok := fa.Left.(*parser.Identifier); ok && fa.Field == "run" {
		if decl, isTool := c.globalTools[id.Value]; isTool && decl.Inputs != nil {
			if _, local := c.scope.lookup(id.Value); !local {
				c.checkToolRunArgs(decl, args, argTypes)
				return TypeUnknown
			}
		}
	}
	if id, ok := fa.Left.(*parser.Identifier); ok && fa.Field == "run" && isUppercase(id.Value) {
		if _, local := c.scope.lookup(id.Value); !local && !c.isKnownRunTarget(id.Value) {
			c.unknownRuns = append(c.unknownRuns, id.Value)
			return TypeUnknown
		}
	}
	if fa.Field == "chat" {
		if actor := c.actorFor(leftType); actor != nil {
			if agentDecl, isAgent := c.globalAgents[actor.Name]; isAgent {
				degradable := (agentDecl.Circuit != nil && (agentDecl.Circuit.FallbackAgent != "" || agentDecl.Circuit.FallbackCached != "")) ||
					(agentDecl.Budget != nil && agentDecl.Budget.FallbackAgent != "")
				if len(agentDecl.Outputs) > 0 || degradable {
					return TypeUnknown
				}
				if t := c.resolveType("Result[String, Error]"); t != nil {
					return t
				}
				return TypeUnknown
			}
		}
	}
	if fa.Field == "ask" && len(args) == 1 && c.actorFor(leftType) != nil {
		return c.checkActorMessage(leftType, args[0].Value)
	}
	if c.reportFieldOnValueWithoutFields(leftType, fa.Field) {
		return TypeUnknown
	}
	if pt, ok := leftType.(*ProtocolType); ok {
		proto := c.protocols[pt.Name]
		for _, pm := range proto.Methods {
			if pm.Name != fa.Field {
				continue
			}
			for _, e := range pm.Effects {
				c.recordEffect(e)
			}
			ft := &FnType{Name: pm.Name}
			for _, p := range nonSelfParams(pm.Params) {
				t := c.resolveType(p.TypeExpr)
				if t == nil {
					t = TypeUnknown
				}
				ft.Params = append(ft.Params, t)
				ft.ParamNames = append(ft.ParamNames, p.Name)
				if p.Default == nil {
					ft.Required++
				}
			}
			c.checkCallArgs(fa.Field, ft, args, argTypes)
			if pm.ReturnType == "" || strings.Contains(pm.ReturnType, "Self") {
				return TypeUnknown
			}
			if rt := c.resolveType(pm.ReturnType); rt != nil {
				return rt
			}
			return TypeUnknown
		}
		c.addError(fmt.Sprintf("%s has no method '%s'", pt.Name, fa.Field))
		return TypeUnknown
	}
	obj, ok := leftType.(*ObjectType)
	if !ok {
		return TypeUnknown
	}
	if m := c.lookupMethod(obj.Name, fa.Field, map[string]bool{}); m != nil {
		return c.checkMethodInvocation(m, obj.Name, fa.Field, args, argTypes)
	}
	if _, found := c.lookupField(obj.Name, fa.Field, map[string]bool{}); found {
		return TypeUnknown
	}
	if _, declared := c.objectDecls[obj.Name]; declared {
		c.addError(fmt.Sprintf("%s has no method '%s'", obj.Name, fa.Field))
	}
	return TypeUnknown
}

func (c *Checker) checkToolRunArgs(decl *parser.ToolDecl, args []parser.CallArg, argTypes []Type) {
	supplied := map[string]bool{}
	for i, arg := range args {
		idx := i
		if arg.Name != "" {
			idx = slices.IndexFunc(decl.Inputs, func(f parser.Field) bool { return f.Name == arg.Name })
			if idx < 0 {
				c.addError(fmt.Sprintf("tool '%s' has no input '%s'", decl.Name, arg.Name))
				continue
			}
		} else if idx >= len(decl.Inputs) {
			c.addError(fmt.Sprintf("tool '%s' expects %s, got %d", decl.Name, plural(len(decl.Inputs), "input"), len(args)))
			return
		}
		in := decl.Inputs[idx]
		supplied[in.Name] = true
		typeExpr := in.TypeExpr
		if strings.HasPrefix(typeExpr, "Option[") && strings.HasSuffix(typeExpr, "]") {
			if argTypes[i] == TypeNil {
				continue
			}
			typeExpr = typeExpr[len("Option[") : len(typeExpr)-1]
		}
		want := c.resolveType(typeExpr)
		if want != nil && isConcrete(want) && isConcrete(argTypes[i]) && !sameType(want, argTypes[i]) {
			c.addError(fmt.Sprintf("input '%s' of tool '%s': expected %s, got %s", in.Name, decl.Name, want.TypeName(), argTypes[i].TypeName()))
		}
	}
	for _, in := range decl.Inputs {
		if !supplied[in.Name] && in.Default == nil && !strings.HasPrefix(in.TypeExpr, "Option[") {
			c.addError(fmt.Sprintf("tool '%s' is missing input '%s'", decl.Name, in.Name))
		}
	}
}

func (c *Checker) isKnownRunTarget(name string) bool {
	if c.runTargets[name] || c.knownEffects[name] {
		return true
	}
	if _, ok := c.globalTools[name]; ok {
		return true
	}
	if _, ok := c.globalAgents[name]; ok {
		return true
	}
	if _, ok := c.globalTypes[name]; ok {
		return true
	}
	return c.isGlobalCallable(name)
}

func (c *Checker) objectTypeNameFor(e parser.Expression) string {
	ident, ok := e.(*parser.Identifier)
	if !ok {
		return ""
	}
	if _, shadowed := c.scope.lookup(ident.Value); shadowed {
		return ""
	}
	if _, ok := c.objectDecls[ident.Value]; ok {
		return ident.Value
	}
	return ""
}

func (c *Checker) checkMethodInvocation(m *parser.FnDecl, typeName, name string, args []parser.CallArg, argTypes []Type) Type {
	for _, e := range m.Effects {
		c.recordEffect(e)
	}
	prevSelf := c.selfType
	c.selfType = c.globalTypes[typeName]
	ft := c.methodFnType(m)
	c.selfType = prevSelf
	c.checkCallArgs(name, ft, args, argTypes)
	if ft.ReturnType == nil || ft.ReturnType == TypeVoid {
		return TypeUnknown
	}
	return ft.ReturnType
}

func (c *Checker) methodFnType(m *parser.FnDecl) *FnType {
	ft := &FnType{Name: m.Name, ReturnType: c.resolveType(m.ReturnType), Effects: m.Effects}
	for _, p := range m.Params {
		if p.Name == "self" {
			continue
		}
		ft.Params = append(ft.Params, c.resolveType(p.TypeExpr))
		ft.ParamNames = append(ft.ParamNames, p.Name)
		if p.Default == nil {
			ft.Required++
		}
	}
	return ft
}

func (c *Checker) lookupMethod(typeName, name string, seen map[string]bool) *parser.FnDecl {
	if seen[typeName] {
		return nil
	}
	seen[typeName] = true
	if m, ok := c.implMethods[typeName][name]; ok {
		return m
	}
	if decl, ok := c.objectDecls[typeName]; ok {
		for _, d := range decl.Delegates {
			if m := c.lookupMethod(d.TypeExpr, name, seen); m != nil {
				return m
			}
		}
	}
	return nil
}

func (c *Checker) lookupField(typeName, field string, seen map[string]bool) (Type, bool) {
	if seen[typeName] {
		return nil, false
	}
	seen[typeName] = true
	decl, ok := c.objectDecls[typeName]
	if !ok {
		return nil, false
	}
	for _, f := range decl.Fields {
		if f.Name == field {
			if t := c.resolveType(f.TypeExpr); t != nil {
				return t, true
			}
			return TypeUnknown, true
		}
	}
	for _, d := range decl.Delegates {
		if d.Name == field {
			if t := c.resolveType(d.TypeExpr); t != nil {
				return t, true
			}
			return TypeUnknown, true
		}
	}
	for _, d := range decl.Delegates {
		if t, found := c.lookupField(d.TypeExpr, field, seen); found {
			return t, true
		}
	}
	return nil, false
}

func (c *Checker) reportFieldOnValueWithoutFields(t Type, field string) bool {
	_, isList := t.(*ListType)
	if t == TypeInt || t == TypeFloat || t == TypeString || t == TypeBool || t == TypeNil || isList {
		c.addError(fmt.Sprintf("%s has no field '%s'", t.TypeName(), field))
		return true
	}
	return false
}

func (c *Checker) enumFieldType(decl *parser.EnumDecl, field string) Type {
	var found Type
	seen := false
	for _, v := range decl.Variants {
		for _, f := range v.Fields {
			if f.Name != field {
				continue
			}
			ft := c.resolveType(f.TypeExpr)
			if ft == nil {
				ft = TypeUnknown
			}
			if !seen {
				found, seen = ft, true
			} else if !sameType(found, ft) {
				found = TypeUnknown
			}
		}
	}
	if !seen {
		c.addError(fmt.Sprintf("%s has no field '%s'", decl.Name, field))
		return TypeUnknown
	}
	return found
}

func (c *Checker) checkImplDecl(decl *parser.ImplDecl) {
	target, ok := c.globalTypes[decl.Target]
	if !ok {
		c.addError(fmt.Sprintf("undefined type '%s'", decl.Target))
		target = TypeUnknown
	}
	prevSelf := c.selfType
	c.selfType = target
	defer func() { c.selfType = prevSelf }()
	if decl.Protocol != "" {
		proto, known := c.protocols[decl.Protocol]
		if !known {
			c.addError(fmt.Sprintf("undefined protocol '%s'", decl.Protocol))
		} else {
			c.checkProtocolConformance(decl, proto)
		}
	}
	for _, m := range decl.Methods {
		c.pushScope()
		c.scope.define("self", &Binding{Type: target, Capability: "ref"})
		c.checkFnDecl(m)
		c.popScope()
	}
}

func nonSelfParams(params []parser.Param) []parser.Param {
	var out []parser.Param
	for _, p := range params {
		if p.Name != "self" {
			out = append(out, p)
		}
	}
	return out
}

func (c *Checker) checkProtocolConformance(decl *parser.ImplDecl, proto *parser.ProtocolDecl) {
	where := fmt.Sprintf("impl %s for %s", decl.Protocol, decl.Target)
	byName := map[string]*parser.FnDecl{}
	for _, m := range decl.Methods {
		byName[m.Name] = m
	}
	declared := map[string]bool{}
	for _, pm := range proto.Methods {
		declared[pm.Name] = true
		m, ok := byName[pm.Name]
		if !ok {
			c.addError(fmt.Sprintf("impl %s for %s is missing method '%s'", decl.Protocol, decl.Target, pm.Name))
			continue
		}
		want, got := nonSelfParams(pm.Params), nonSelfParams(m.Params)
		if len(want) != len(got) {
			c.addError(fmt.Sprintf("%s: method '%s' takes %s, the protocol declares %d", where, m.Name, plural(len(got), "parameter"), len(want)))
			continue
		}
		for i := range want {
			wt, gt := c.resolveType(want[i].TypeExpr), c.resolveType(got[i].TypeExpr)
			if wt != nil && gt != nil && isConcrete(wt) && isConcrete(gt) && !sameType(wt, gt) {
				c.addError(fmt.Sprintf("%s: parameter '%s' of method '%s' is %s, the protocol declares %s", where, got[i].Name, m.Name, gt.TypeName(), wt.TypeName()))
			}
		}
		wantRet := strings.ReplaceAll(pm.ReturnType, "Self", decl.Target)
		if wantRet != m.ReturnType {
			wr, gr := c.resolveType(wantRet), c.resolveType(m.ReturnType)
			if wr == nil || gr == nil || !isConcrete(wr) || !isConcrete(gr) || !sameType(wr, gr) || wr.TypeName() != gr.TypeName() {
				shown := m.ReturnType
				if shown == "" {
					shown = "nothing"
				}
				c.addError(fmt.Sprintf("%s: method '%s' returns %s, the protocol declares %s", where, m.Name, shown, wantRet))
			}
		}
		allowed := map[string]bool{}
		for _, e := range pm.Effects {
			allowed[e] = true
		}
		for _, e := range m.Effects {
			if !allowed[e] {
				c.addError(fmt.Sprintf("%s: method '%s' declares effect '%s', which the protocol does not", where, m.Name, e))
			}
		}
	}
	for _, m := range decl.Methods {
		if !declared[m.Name] {
			c.addError(fmt.Sprintf("%s: method '%s' is not part of protocol '%s'", where, m.Name, decl.Protocol))
		}
	}
}

func (c *Checker) implements(t Type, protocol string, seen map[string]bool) bool {
	name := t.TypeName()
	if seen[name] {
		return false
	}
	seen[name] = true
	if c.implsOf[name][protocol] {
		return true
	}
	if decl, ok := c.objectDecls[name]; ok {
		for _, d := range decl.Delegates {
			if dt := c.resolveType(d.TypeExpr); dt != nil && c.implements(dt, protocol, seen) {
				return true
			}
		}
	}
	return false
}

func (c *Checker) enumDeclFor(e parser.Expression) *parser.EnumDecl {
	ident, ok := e.(*parser.Identifier)
	if !ok {
		return nil
	}
	if _, shadowed := c.scope.lookup(ident.Value); shadowed {
		return nil
	}
	return c.enumDecls[ident.Value]
}

func (c *Checker) variantOf(decl *parser.EnumDecl, name string) *parser.EnumVariant {
	for i := range decl.Variants {
		if decl.Variants[i].Name == name {
			return &decl.Variants[i]
		}
	}
	return nil
}

func (c *Checker) checkVariantConstruction(decl *parser.EnumDecl, variant string, args []parser.CallArg, argTypes []Type) Type {
	enumType := c.globalTypes[decl.Name]
	v := c.variantOf(decl, variant)
	if v == nil {
		c.addError(fmt.Sprintf("enum '%s' has no variant '%s'", decl.Name, variant))
		return enumType
	}
	qualified := decl.Name + "." + variant
	if len(args) > len(v.Fields) {
		c.addError(fmt.Sprintf("variant '%s' expects %d fields, got %d", qualified, len(v.Fields), len(args)))
		return enumType
	}
	declared := make(map[string]int, len(v.Fields))
	for i, f := range v.Fields {
		declared[f.Name] = i
	}
	given := make(map[string]Type, len(args))
	for _, a := range args {
		if _, ok := declared[a.Name]; a.Name != "" && !ok {
			c.addError(fmt.Sprintf("variant '%s' has no field '%s'", qualified, a.Name))
			return enumType
		}
	}
	for i, a := range args {
		name := a.Name
		if name == "" {
			name = v.Fields[i].Name
		}
		var t Type = TypeUnknown
		if i < len(argTypes) && argTypes[i] != nil {
			t = argTypes[i]
		}
		given[name] = t
	}
	for _, f := range v.Fields {
		got, ok := given[f.Name]
		if !ok {
			if f.Default == nil {
				c.addError(fmt.Sprintf("variant '%s' is missing field '%s'", qualified, f.Name))
			}
			continue
		}
		want := c.resolveType(f.TypeExpr)
		if want != nil && isConcrete(want) && isConcrete(got) && !fieldAccepts(want, got) {
			c.addError(fmt.Sprintf("field '%s' of '%s': expected %s, got %s", f.Name, qualified, want.TypeName(), got.TypeName()))
		}
	}
	return enumType
}

func (c *Checker) inferFieldAccess(expr *parser.FieldAccessExpression) Type {
	if decl := c.enumDeclFor(expr.Left); decl != nil {
		return c.checkVariantConstruction(decl, expr.Field, nil, nil)
	}
	leftType := c.inferExprType(expr.Left)
	if f, isFall := leftType.(*FallibleType); isFall {
		c.addError(fmt.Sprintf("cannot access field '%s' on %s — %s", expr.Field, f.TypeName(), handleHint(f)))
		return TypeUnknown
	}
	if leftType == nil || leftType == TypeVoid {
		if ident, ok := expr.Left.(*parser.Identifier); ok && len(ident.Value) > 0 && ident.Value[0] >= 'A' && ident.Value[0] <= 'Z' {
			return TypeUnknown
		}
		return TypeVoid
	}

	if tag, ok := leftType.(*TagType); ok {
		if actor, ok := c.globalActors[tag.ActorName]; ok {
			if _, hasState := actor.States[expr.Field]; hasState {
				c.addError(fmt.Sprintf("cannot access actor state from outside: '%s'", expr.Field))
				return TypeVoid
			}
		}
	}

	if c.reportFieldOnValueWithoutFields(leftType, expr.Field) {
		return TypeUnknown
	}
	if et, ok := leftType.(*EnumType); ok {
		if decl, known := c.enumDecls[et.Name]; known {
			return c.enumFieldType(decl, expr.Field)
		}
	}
	if obj, ok := leftType.(*ObjectType); ok {
		if ft, exists := obj.Fields[expr.Field]; exists {
			return ft
		}
		if ft, found := c.lookupField(obj.Name, expr.Field, map[string]bool{}); found {
			return ft
		}
		if c.lookupMethod(obj.Name, expr.Field, map[string]bool{}) != nil {
			return TypeUnknown
		}
		if _, declared := c.objectDecls[obj.Name]; declared {
			c.addError(fmt.Sprintf("%s has no field '%s'", obj.Name, expr.Field))
			return TypeUnknown
		}
	}

	if actor, ok := leftType.(*ActorType); ok {
		if st, exists := actor.States[expr.Field]; exists {
			return st
		}
	}

	if _, unknown := leftType.(*UnknownType); unknown {
		return TypeUnknown
	}
	if _, untypedObject := leftType.(*BuiltinType); untypedObject {
		return TypeUnknown
	}

	return TypeVoid
}

func (c *Checker) checkAssignment(expr *parser.AssignmentExpression) Type {
	valueType := c.inferExprType(expr.Value)

	switch target := expr.Left.(type) {
	case *parser.Identifier:
		b, ok := c.scope.lookup(target.Value)
		if !ok {
			c.addError(fmt.Sprintf("undefined variable '%s'", target.Value))
			return TypeVoid
		}
		if b.Capability == "val" {
			c.addError(fmt.Sprintf("cannot assign to val binding '%s'", target.Value))
			return TypeVoid
		}
		if !b.Mutable {
			c.addError(fmt.Sprintf("cannot assign to immutable binding '%s'", target.Value))
			return TypeVoid
		}
		if c.capturedByClosure(target.Value) {
			c.addError(fmt.Sprintf("cannot assign to captured binding '%s' inside a closure", target.Value))
			return TypeVoid
		}
		switch expr.Operator {
		case "=":
			if b.Type != TypeVoid && valueType != TypeVoid && !typesMatch(b.Type, valueType) {
				c.addError(fmt.Sprintf("type mismatch: expected %s, got %s",
					b.Type.TypeName(), valueType.TypeName()))
			}
		case "+=":
			c.checkOperands("+=", "+", b.Type, valueType)
		case "-=":
			c.checkOperands("-=", "-", b.Type, valueType)
		}
	case *parser.IndexExpression:
		c.checkIndexAssignment(target, expr.Operator, valueType)
	case *parser.FieldAccessExpression:
		c.checkPlaceAssignment(target, expr.Operator, valueType)
	}
	return TypeVoid
}

func (c *Checker) checkIndexAssignment(target *parser.IndexExpression, op string, valueType Type) {
	c.checkPlaceAssignment(target, op, valueType)
}

func (c *Checker) checkPlaceAssignment(target parser.Expression, op string, valueType Type) {
	root := target
	for {
		switch r := root.(type) {
		case *parser.IndexExpression:
			root = r.Left
			continue
		case *parser.FieldAccessExpression:
			root = r.Left
			continue
		}
		break
	}
	switch r := root.(type) {
	case *parser.Identifier:
		if c.capturedByClosure(r.Value) {
			c.addError(fmt.Sprintf("cannot assign to captured binding '%s' inside a closure", r.Value))
			return
		}
		if b, found := c.scope.lookup(r.Value); found && !b.Mutable {
			if _, isActor := b.Type.(*ActorType); !(isActor && r.Value == "self") {
				c.addError(fmt.Sprintf("cannot assign to immutable binding '%s'", r.Value))
				return
			}
		}
	case *parser.SelfExpression:
		if b, found := c.scope.lookup("self"); found {
			if _, isActor := b.Type.(*ActorType); !isActor {
				c.addError("cannot assign to immutable binding 'self'")
				return
			}
		}
	}
	elem := c.inferExprType(target)
	switch op {
	case "=":
		if isConcrete(elem) && isConcrete(valueType) && !sameType(elem, valueType) {
			c.addError(fmt.Sprintf("type mismatch: expected %s, got %s", elem.TypeName(), valueType.TypeName()))
		}
	case "+=":
		c.checkOperands("+=", "+", elem, valueType)
	case "-=":
		c.checkOperands("-=", "-", elem, valueType)
	}
}

func elementTypeOf(t Type) Type {
	switch v := t.(type) {
	case *ListType:
		if v.Element != nil {
			return v.Element
		}
	case *BuiltinType:
		if v == TypeString {
			return TypeString
		}
	}
	return TypeUnknown
}

func (c *Checker) listElementType(lit *parser.ListLiteral) Type {
	var want Type
	for _, el := range lit.Elements {
		var t Type
		if spread, ok := el.(*parser.SpreadExpression); ok {
			t = elementTypeOf(c.inferExprType(spread.Value))
		} else {
			t = c.inferExprType(el)
		}
		if !isConcrete(t) {
			continue
		}
		if want == nil {
			want = t
			continue
		}
		if !sameType(want, t) {
			return TypeUnknown
		}
	}
	if want == nil {
		return TypeUnknown
	}
	return want
}

func (c *Checker) checkSpawn(expr *parser.SpawnExpression) Type {
	var actorName string
	switch call := expr.Call.(type) {
	case *parser.CallExpression:
		if ident, ok := call.Function.(*parser.Identifier); ok {
			actorName = ident.Value
		}
	case *parser.Identifier:
		actorName = call.Value
	}

	if actorName == "" {
		return TypeVoid
	}

	if _, ok := c.globalActors[actorName]; !ok {
		c.addError(fmt.Sprintf("undefined actor '%s'", actorName))
		return TypeVoid
	}

	return &TagType{ActorName: actorName}
}

func (c *Checker) checkEffectOperation(decl *parser.EffectDecl, op string, args []parser.CallArg, argTypes []Type) Type {
	for _, o := range decl.Operations {
		if o.Name != op {
			continue
		}
		ft := &FnType{Name: o.Name}
		for _, p := range o.Params {
			t := c.resolveType(p.TypeExpr)
			if t == nil {
				t = TypeUnknown
			}
			ft.Params = append(ft.Params, t)
			ft.ParamNames = append(ft.ParamNames, p.Name)
			if p.Default == nil {
				ft.Required++
			}
		}
		c.checkCallArgs(o.Name, ft, args, argTypes)
		if o.ReturnType == "" || o.ReturnType == "Void" {
			return TypeUnknown
		}
		if rt := c.resolveType(o.ReturnType); rt != nil {
			return rt
		}
		return TypeUnknown
	}
	c.addError(fmt.Sprintf("effect '%s' has no operation '%s'", decl.Name, op))
	return TypeUnknown
}

func (c *Checker) checkHandlerLiteral(decl *parser.EffectDecl, handler parser.Expression) {
	lit, ok := handler.(*parser.ObjectLiteral)
	if !ok || lit.Name != "" {
		return
	}
	given := map[string]bool{}
	for _, f := range lit.Fields {
		given[f.Name] = true
	}
	ops := map[string]bool{}
	for _, o := range decl.Operations {
		ops[o.Name] = true
		if !given[o.Name] {
			c.addError(fmt.Sprintf("handler for '%s' is missing operation '%s'", decl.Name, o.Name))
		}
	}
	for _, f := range lit.Fields {
		if !ops[f.Name] {
			c.addError(fmt.Sprintf("handler for '%s' has no operation '%s'", decl.Name, f.Name))
		}
	}
}

func (c *Checker) checkHandle(expr *parser.HandleExpression) Type {
	if !c.knownEffects[expr.EffectName] {
		c.addError(fmt.Sprintf("unknown effect '%s'", expr.EffectName))
		return TypeVoid
	}

	c.inferExprType(expr.Handler)
	if decl, custom := c.effectDecls[expr.EffectName]; custom {
		c.checkHandlerLiteral(decl, expr.Handler)
	} else if _, builtin := builtinOps[expr.EffectName]; builtin {
		c.checkBuiltinHandler(expr.EffectName, expr.Handler)
	}

	prevHandled := c.handledEffects
	newHandled := make(map[string]bool)
	maps.Copy(newHandled, prevHandled)
	newHandled[expr.EffectName] = true
	c.handledEffects = newHandled

	c.pushScope()
	bodyType := c.checkBlock(expr.Body)
	c.popScope()

	c.handledEffects = prevHandled

	return bodyType
}

func (c *Checker) requireBoolCondition(construct string, t Type) {
	if isConcrete(t) && t != TypeBool {
		c.addError(fmt.Sprintf("condition of '%s' must be Bool, got %s", construct, t.TypeName()))
	}
}

func (c *Checker) checkIf(expr *parser.IfExpression) Type {
	c.requireBoolCondition("if", c.inferExprType(expr.Condition))

	c.pushScope()
	consType := c.checkBlock(expr.Consequence)
	c.popScope()

	if expr.Alternative == nil {
		return TypeVoid
	}
	c.pushScope()
	altType := c.checkBlock(expr.Alternative)
	c.popScope()

	var branches []Type
	if !diverges(expr.Consequence) {
		branches = append(branches, consType)
	}
	if !diverges(expr.Alternative) {
		branches = append(branches, altType)
	}
	if len(branches) == 0 {
		return TypeVoid
	}
	return c.unifyBranchTypes(branches, "if branches")
}

func diverges(e parser.Expression) bool {
	block, ok := e.(*parser.BlockExpression)
	if !ok || len(block.Statements) == 0 {
		return false
	}
	switch last := block.Statements[len(block.Statements)-1].(type) {
	case *parser.ReturnStatement, *parser.BreakStatement, *parser.ContinueStatement:
		return true
	case *parser.ExpressionStatement:
		if inner, ok := last.Expression.(*parser.BlockExpression); ok {
			return diverges(inner)
		}
	}
	return false
}

type fnContext struct {
	name        string
	ret         Type
	declaredRet string
	topLevel    bool
	lambda      bool
}

func (c *Checker) withFnContext(ctx *fnContext, body func()) {
	prev := c.fnCtx
	c.fnCtx = ctx
	defer func() { c.fnCtx = prev }()
	body()
}

func (c *Checker) checkTryContext(operand Type) {
	ctx := c.fnCtx
	if ctx == nil || ctx.lambda {
		return
	}
	if ctx.topLevel {
		c.addError("'?' used outside a function")
		return
	}
	rt := ctx.declaredRet
	if strings.HasPrefix(rt, "Result") || strings.HasPrefix(rt, "Option") {
		c.checkTryPropagation(operand, ctx.name, rt)
		return
	}
	returns := "returns " + rt
	if rt == "" {
		returns = "returns nothing"
	}
	c.addError(fmt.Sprintf("'?' needs '%s' to return Result or Option, but it %s", ctx.name, returns))
}

func (c *Checker) checkTryPropagation(operand Type, fn, rt string) {
	kind, errType := tryOperandKind(operand)
	shown := operand.TypeName()
	switch {
	case kind == "Result" && strings.HasPrefix(rt, "Option"):
		c.addError(fmt.Sprintf("'?' on %s propagates an Err, so '%s' must return Result, but it returns %s", shown, fn, rt))
	case kind == "Option" && strings.HasPrefix(rt, "Result"):
		c.addError(fmt.Sprintf("'?' on %s propagates None, so '%s' must return Option, but it returns %s", shown, fn, rt))
	case kind == "Result":
		want := secondTypeArg(rt)
		if errType == "" || want == "" || want == errType {
			return
		}
		article := "a"
		if strings.ContainsRune("AEIOU", rune(errType[0])) {
			article = "an"
		}
		c.addError(fmt.Sprintf("'?' on %s propagates %s %s, but '%s' returns %s", shown, article, errType, fn, rt))
	}
}

func tryOperandKind(t Type) (kind, errType string) {
	switch v := t.(type) {
	case *FallibleType:
		return "Result", "Error"
	case *GenericType:
		if v.Name == "Option" {
			return "Option", ""
		}
		if v.Name == "Result" {
			if len(v.Params) > 1 && isConcrete(v.Params[1]) {
				return "Result", v.Params[1].TypeName()
			}
			return "Result", ""
		}
	case *BuiltinType:
		if strings.HasPrefix(v.Name, "Option") {
			return "Option", ""
		}
		if strings.HasPrefix(v.Name, "Result") {
			return "Result", secondTypeArg(v.Name)
		}
	}
	return "", ""
}

func secondTypeArg(name string) string {
	open := strings.IndexByte(name, '[')
	if open < 0 || !strings.HasSuffix(name, "]") {
		return ""
	}
	args := name[open+1 : len(name)-1]
	first := firstTypeArg(args)
	if len(first) >= len(args) {
		return ""
	}
	rest := strings.TrimSpace(args[len(first):])
	rest = strings.TrimSpace(strings.TrimPrefix(rest, ","))
	return firstTypeArg(rest)
}

type variantSet struct {
	name   string
	order  []string
	fields map[string][]Type
}

func (c *Checker) variantSetFor(t Type) *variantSet {
	if et, ok := t.(*EnumType); ok {
		decl, known := c.enumDecls[et.Name]
		if !known {
			return nil
		}
		vs := &variantSet{name: decl.Name, fields: map[string][]Type{}}
		for _, v := range decl.Variants {
			vs.order = append(vs.order, v.Name)
			types := make([]Type, len(v.Fields))
			for i, f := range v.Fields {
				types[i] = c.resolveType(f.TypeExpr)
				if types[i] == nil {
					types[i] = TypeUnknown
				}
			}
			vs.fields[v.Name] = types
		}
		return vs
	}
	name := ""
	switch tt := t.(type) {
	case *BuiltinType:
		name = tt.Name
	case *GenericType:
		name = tt.TypeName()
	default:
		return nil
	}
	args := func(prefix string) []Type {
		inner := strings.TrimSuffix(strings.TrimPrefix(name, prefix), "]")
		var out []Type
		for _, part := range splitTopLevel(inner) {
			rt := c.resolveType(part)
			if rt == nil {
				rt = TypeUnknown
			}
			out = append(out, rt)
		}
		return out
	}
	switch name {
	case "Result":
		name = "Result[Unknown]"
	case "Option":
		name = "Option[Unknown]"
	}
	switch {
	case strings.HasPrefix(name, "Result[") && strings.HasSuffix(name, "]"):
		a := args("Result[")
		okT, errT := Type(TypeUnknown), Type(TypeUnknown)
		if len(a) > 0 {
			okT = a[0]
		}
		if len(a) > 1 {
			errT = a[1]
		}
		return &variantSet{name: "Result", order: []string{"Ok", "Err"}, fields: map[string][]Type{"Ok": {okT}, "Err": {errT}}}
	case strings.HasPrefix(name, "Option[") && strings.HasSuffix(name, "]"):
		a := args("Option[")
		someT := Type(TypeUnknown)
		if len(a) > 0 {
			someT = a[0]
		}
		return &variantSet{name: "Option", order: []string{"Some", "None"}, fields: map[string][]Type{"Some": {someT}, "None": {}}}
	}
	return nil
}

func splitTopLevel(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	return append(parts, strings.TrimSpace(s[start:]))
}

func isBindingName(name string) bool {
	return name != "" && name[0] >= 'a' && name[0] <= 'z' && name != "true" && name != "false" && name != "nil"
}

func (c *Checker) checkMatch(expr *parser.MatchExpression) Type {
	subject := c.inferExprType(expr.Subject)
	vs := c.variantSetFor(subject)
	fall, isFall := subject.(*FallibleType)
	remaining := subject
	wrapsNothing := isFall && isConcrete(fall.Value) && !isResultOrOption(fall.Value)

	covered := map[string]bool{}
	catchAll := false
	var armTypes []Type
	for _, arm := range expr.Arms {
		c.pushScope()
		pat := arm.Pattern
		variant := pat.Value
		if i := strings.LastIndex(variant, "."); i >= 0 {
			variant = variant[i+1:]
		}
		unguarded := arm.Guard == nil
		switch pat.Kind {
		case "wildcard":
			catchAll = catchAll || unguarded
		case "identifier":
			if wrapsNothing && (variant == "Ok" || variant == "Some" || variant == "None") {
				c.addError(fmt.Sprintf("pattern '%s' never matches %s — the success value is not wrapped in Ok", variant, fall.TypeName()))
			} else if isFall && pat.Value == "nil" && unguarded {
				if rf, still := remaining.(*FallibleType); still {
					remaining = rf.without(true, false)
				}
			}
			if isBindingName(pat.Value) {
				c.scope.define(pat.Value, &Binding{Type: orUnknown(remaining), Capability: "ref"})
				catchAll = catchAll || unguarded
			} else if vs != nil && isUppercase(variant) {
				if _, ok := vs.fields[variant]; !ok {
					c.addError(fmt.Sprintf("%s has no variant '%s'", vs.name, variant))
				} else if unguarded {
					covered[variant] = true
				}
			}
		case "destructure":
			var fieldTypes []Type
			if isFall {
				if variant == "Err" {
					if rf, still := remaining.(*FallibleType); still && unguarded {
						remaining = rf.without(false, true)
					}
				} else if wrapsNothing && (variant == "Ok" || variant == "Some") {
					c.addError(fmt.Sprintf("pattern '%s' never matches %s — the success value is not wrapped in Ok", variant, fall.TypeName()))
				}
			}
			if vs != nil {
				ft, ok := vs.fields[variant]
				if !ok {
					c.addError(fmt.Sprintf("%s has no variant '%s'", vs.name, variant))
				} else if len(pat.Bindings) > len(ft) {
					c.addError(fmt.Sprintf("pattern '%s' binds %d fields but variant '%s.%s' has %d", pat.Value, len(pat.Bindings), vs.name, variant, len(ft)))
				} else {
					fieldTypes = ft
					if unguarded {
						covered[variant] = true
					}
				}
			}
			for i, name := range pat.Bindings {
				var t Type = TypeUnknown
				if i < len(fieldTypes) {
					t = fieldTypes[i]
				}
				c.scope.define(name, &Binding{Type: t, Capability: "ref"})
			}
		case "object_destructure":
			_, declared := c.objectDecls[pat.Value]
			for _, of := range pat.ObjectFields {
				var ft Type = TypeUnknown
				if declared {
					t, found := c.lookupField(pat.Value, of.Field, map[string]bool{})
					if !found {
						c.addError(fmt.Sprintf("%s has no field '%s'", pat.Value, of.Field))
					} else {
						ft = t
					}
				}
				if of.Subpattern == nil {
					c.scope.define(of.Field, &Binding{Type: ft, Capability: "ref"})
				} else if of.Subpattern.Kind == "identifier" && isBindingName(of.Subpattern.Value) {
					c.scope.define(of.Subpattern.Value, &Binding{Type: ft, Capability: "ref"})
				}
			}
		}
		if arm.Guard != nil {
			gt := c.inferExprType(arm.Guard)
			if isConcrete(gt) && gt != TypeBool {
				c.addError(fmt.Sprintf("match guard must be Bool, got %s", gt.TypeName()))
			}
		}
		armType := c.inferExprType(arm.Body)
		if !diverges(arm.Body) {
			armTypes = append(armTypes, armType)
		}
		c.popScope()
	}

	if vs != nil && !catchAll {
		var missing []string
		for _, v := range vs.order {
			if !covered[v] {
				missing = append(missing, v)
			}
		}
		if len(missing) > 0 {
			c.addError(fmt.Sprintf("non-exhaustive match on %s: missing %s", vs.name, strings.Join(missing, ", ")))
		}
	}
	if len(armTypes) == 0 {
		return TypeVoid
	}
	return c.unifyBranchTypes(armTypes, "match arms")
}

func isResultOrOption(t Type) bool {
	name := t.TypeName()
	return strings.HasPrefix(name, "Result") || strings.HasPrefix(name, "Option")
}

func handleHint(f *FallibleType) string {
	if f.Err {
		return "handle the Err first (match, ? or ??)"
	}
	return "handle nil first (match or ??)"
}

func orUnknown(t Type) Type {
	if t == nil || t == TypeVoid {
		return TypeUnknown
	}
	return t
}

func (c *Checker) unifyBranchTypes(types []Type, what string) Type {
	var result Type
	sawUnknown, sawVoid, sawNil := false, false, false
	for _, t := range types {
		switch {
		case t == nil || t == TypeVoid:
			sawVoid = true
		case t == TypeNil:
			sawNil = true
		case !isConcrete(t):
			sawUnknown = true
		case result == nil:
			result = t
		case !sameType(result, t):
			c.addError(fmt.Sprintf("%s have different types: %s and %s", what, result.TypeName(), t.TypeName()))
			return TypeUnknown
		}
	}
	switch {
	case sawVoid:
		return TypeVoid
	case sawUnknown || (sawNil && result != nil):
		return TypeUnknown
	case result != nil:
		return result
	case sawNil:
		return TypeNil
	}
	return TypeUnknown
}

func (c *Checker) checkObjectLiteral(expr *parser.ObjectLiteral) Type {
	given := make(map[string]Type, len(expr.Fields))
	for _, f := range expr.Fields {
		given[f.Name] = c.inferExprType(f.Value)
	}
	c.literalFieldTypes[expr] = given
	if decl, ok := c.objectDecls[expr.Name]; ok {
		c.checkLiteralAgainstDecl(decl, expr, given)
	}
	if expr.Name == "" {
		return &BuiltinType{Name: "Object"}
	}
	if t, ok := c.globalTypes[expr.Name]; ok {
		return t
	}
	return &BuiltinType{Name: expr.Name}
}

func (c *Checker) checkLiteralAgainstDecl(decl *parser.ObjectDecl, expr *parser.ObjectLiteral, given map[string]Type) {
	declared := make(map[string]bool, len(decl.Fields)+len(decl.Delegates))
	for _, d := range decl.Delegates {
		declared[d.Name] = true
		if _, ok := given[d.Name]; !ok {
			c.addError(fmt.Sprintf("object '%s' is missing field '%s'", decl.Name, d.Name))
		}
	}
	for _, f := range decl.Fields {
		declared[f.Name] = true
		got, ok := given[f.Name]
		if !ok {
			if f.Default == nil {
				c.addError(fmt.Sprintf("object '%s' is missing field '%s'", decl.Name, f.Name))
			}
			continue
		}
		want := c.resolveType(f.TypeExpr)
		if want != nil && isConcrete(want) && isConcrete(got) && !fieldAccepts(want, got) {
			c.addError(fmt.Sprintf("field '%s' of '%s': expected %s, got %s", f.Name, decl.Name, want.TypeName(), got.TypeName()))
		}
	}
	for _, f := range expr.Fields {
		if !declared[f.Name] {
			c.addError(fmt.Sprintf("object '%s' has no field '%s'", decl.Name, f.Name))
		}
	}
}

func (c *Checker) lambdaSignature(expr *parser.LambdaExpression) *FnType {
	ft := &FnType{Name: "<lambda>"}
	if expr.ReturnType != "" {
		ft.ReturnType = c.resolveType(expr.ReturnType)
	}
	for _, p := range expr.Params {
		t := c.resolveType(p.TypeExpr)
		if t == nil {
			t = TypeUnknown
		}
		ft.Params = append(ft.Params, t)
		ft.ParamNames = append(ft.ParamNames, p.Name)
		if p.Default == nil {
			ft.Required++
		}
	}
	return ft
}

func (c *Checker) checkLambda(expr *parser.LambdaExpression) Type {
	c.pushScope()
	defer c.popScope()
	prevClosure := c.closureScope
	c.closureScope = c.scope
	defer func() { c.closureScope = prevClosure }()
	prevLoop := c.loopDepth
	c.loopDepth = 0
	defer func() { c.loopDepth = prevLoop }()
	sig := c.lambdaSignature(expr)
	prevCtx := c.fnCtx
	c.fnCtx = &fnContext{lambda: true, ret: sig.ReturnType, declaredRet: expr.ReturnType}
	defer func() { c.fnCtx = prevCtx }()
	for i, p := range expr.Params {
		c.scope.define(p.Name, &Binding{
			Type:       sig.Params[i],
			Capability: capOrDefault(p.Capability),
		})
	}
	bodyType := c.checkBlock(expr.Body)
	if sig.ReturnType != nil {
		if isConcrete(sig.ReturnType) && isConcrete(bodyType) && !diverges(expr.Body) && !typesMatch(sig.ReturnType, bodyType) {
			c.addError(fmt.Sprintf("return type mismatch: expected %s, got %s", sig.ReturnType.TypeName(), bodyType.TypeName()))
		}
	} else if bodyType != nil && bodyType != TypeVoid {
		sig.ReturnType = bodyType
	}
	return sig
}

func (c *Checker) capturedByClosure(name string) bool {
	if c.closureScope == nil {
		return false
	}
	for s := c.scope; s != nil; s = s.parent {
		if _, ok := s.bindings[name]; ok {
			return false
		}
		if s == c.closureScope {
			break
		}
	}
	_, ok := c.scope.lookup(name)
	return ok
}

var callbackArity = map[string]struct{ idx, arity int }{
	"map": {1, 1}, "filter": {1, 1}, "find": {1, 1}, "reduce": {2, 2},
}

func (c *Checker) checkCallbackArity(name string, argTypes []Type) {
	spec, ok := callbackArity[name]
	if !ok || spec.idx >= len(argTypes) {
		return
	}
	ft, ok := argTypes[spec.idx].(*FnType)
	if !ok || ft.Name == "" {
		return
	}
	if ft.Required > spec.arity || len(ft.ParamNames) < spec.arity {
		c.addError(fmt.Sprintf("callback of '%s' takes %s, got a function of %d", name, plural(spec.arity, "argument"), len(ft.ParamNames)))
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func (c *Checker) actorFor(t Type) *ActorType {
	switch at := t.(type) {
	case *TagType:
		return c.globalActors[at.ActorName]
	case *ActorType:
		return at
	}
	return nil
}

func (c *Checker) checkActorMessage(target Type, msgExpr parser.Expression) Type {
	var name string
	var args []parser.CallArg
	bare := false
	switch m := msgExpr.(type) {
	case *parser.Identifier:
		if _, local := c.scope.lookup(m.Value); local || !isUppercase(m.Value) {
			c.inferExprType(m)
			return TypeUnknown
		}
		name, bare = m.Value, true
	case *parser.CallExpression:
		ident, ok := m.Function.(*parser.Identifier)
		if !ok || !isUppercase(ident.Value) {
			return c.inferExprType(m)
		}
		if _, local := c.scope.lookup(ident.Value); local {
			return c.inferExprType(m)
		}
		if _, fn := c.globalFns[ident.Value]; fn {
			return c.inferExprType(m)
		}
		name, args = ident.Value, m.Args
	default:
		c.inferExprType(msgExpr)
		return TypeUnknown
	}
	argTypes := make([]Type, len(args))
	for i, a := range args {
		argTypes[i] = c.inferExprType(a.Value)
	}
	var rt *ReceiveType
	if actor := c.actorFor(target); actor != nil {
		rt = actor.Receives[name]
		if rt == nil {
			c.addError(fmt.Sprintf("actor %s has no receive '%s'", actor.Name, name))
			return TypeUnknown
		}
	} else {
		if !c.messages[name] {
			c.addError(fmt.Sprintf("undefined message '%s'", name))
			return TypeUnknown
		}
		var found []*ReceiveType
		for _, a := range c.globalActors {
			if r, ok := a.Receives[name]; ok {
				found = append(found, r)
			}
		}
		if len(found) != 1 {
			return TypeUnknown
		}
		rt = found[0]
	}
	if bare {
		if rt.Signature.Required > 0 {
			c.addError(fmt.Sprintf("message '%s' is missing argument '%s'", name, rt.Signature.ParamNames[0]))
		}
	} else {
		c.checkCallArgs(name, rt.Signature, args, argTypes)
	}
	switch {
	case rt.ReplyType == "":
		return TypeUnknown
	case strings.HasPrefix(rt.ReplyType, "Result"):
		if t := c.resolveType(rt.ReplyType); t != nil {
			return t
		}
		return TypeUnknown
	}
	if t := c.resolveType(fmt.Sprintf("Result[%s, Error]", rt.ReplyType)); t != nil {
		return t
	}
	return TypeUnknown
}

func (c *Checker) checkSendExpression(expr *parser.InfixExpression) {
	target := c.inferExprType(expr.Left)

	if ident, ok := expr.Right.(*parser.Identifier); ok {
		b, found := c.scope.lookup(ident.Value)
		if !found {
			c.checkActorMessage(target, expr.Right)
			return
		}
		if b.Capability == "iso" {
			if b.Consumed {
				c.addError(fmt.Sprintf("iso variable '%s' was already consumed", ident.Value))
				return
			}
			b.Consumed = true
			return
		}
		if b.Capability == "ref" {
			c.addError("cannot send ref capability across actor boundary")
			return
		}
		return
	}
	c.checkActorMessage(target, expr.Right)
}

func (c *Checker) recordEffect(effect string) {
	if c.handledEffects[effect] {
		return
	}
	c.usedEffects[effect] = true
}

type effectErrors struct {
	undeclared func(effect string) string
	unused     func(effect string) string
}

func (c *Checker) checkEffectsFormatted(declaredEffects []string, ef effectErrors) {
	declaredSet := make(map[string]bool, len(declaredEffects))
	for _, e := range declaredEffects {
		declaredSet[e] = true
	}

	for effect := range c.usedEffects {
		if !declaredSet[effect] {
			if msg := ef.undeclared(effect); msg != "" {
				c.addError(msg)
			}
		}
	}

	for _, effect := range declaredEffects {
		if !c.usedEffects[effect] {
			if ef.unused == nil {
				continue
			}
			if msg := ef.unused(effect); msg != "" {
				c.addError(msg)
			}
		}
	}
}

func (c *Checker) checkEffects(fnName string, declaredEffects []string) {
	c.checkEffectsFormatted(declaredEffects, effectErrors{
		undeclared: func(effect string) string {
			if fnName == "main" {
				if ambientEffects[effect] {
					return ""
				}
				return fmt.Sprintf("unhandled effect '%s': main() must have no unhandled effects", effect)
			}
			return fmt.Sprintf("effect '%s' used but not declared", effect)
		},
		unused: func(effect string) string {
			return fmt.Sprintf("effect '%s' declared but never used", effect)
		},
	})
}

func (c *Checker) inEffectScope(fn func()) {
	prevUsed, prevHandled := c.usedEffects, c.handledEffects
	c.usedEffects = make(map[string]bool)
	c.handledEffects = make(map[string]bool)
	defer func() {
		c.usedEffects = prevUsed
		c.handledEffects = prevHandled
	}()
	fn()
}

func sameEffectSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]bool, len(a))
	for _, e := range a {
		seen[e] = true
	}
	for _, e := range b {
		if !seen[e] {
			return false
		}
	}
	return true
}

func capOrDefault(cap string) string {
	if cap == "" {
		return "ref"
	}
	return cap
}

func KnownEffects() map[string]bool { return defaultKnownEffects() }

func (c *Checker) checkTrifecta(decl *parser.AgentDecl) {
	gated := map[string]bool{}
	if decl.Approval != nil {
		for _, t := range decl.Approval.OnTools {
			gated[t] = true
		}
	}
	var privateNS, untrustedNS string
	type egressTool struct{ tool, ns string }
	var egress []egressTool
	for _, toolName := range decl.Tools {
		tool, ok := c.globalTools[toolName]
		if !ok {
			continue
		}
		effects := append([]string(nil), c.toolEffects(tool)...)
		sort.Strings(effects)
		egressNS := ""
		for _, ns := range effects {
			sources, sinks := flow.Summary(ns)
			if sources&flow.Private != 0 && privateNS == "" {
				privateNS = ns
			}
			if sources&flow.Untrusted != 0 && untrustedNS == "" {
				untrustedNS = ns
			}
			if sinks[flow.Egress] && egressNS == "" {
				egressNS = ns
			}
		}
		if egressNS != "" {
			egress = append(egress, egressTool{toolName, egressNS})
		}
	}
	if privateNS == "" || untrustedNS == "" {
		return
	}
	for _, e := range egress {
		if gated[e.tool] || c.toolAllowsFlowOn(c.globalTools[e.tool], e.ns) {
			continue
		}
		c.addError(fmt.Sprintf("agent '%s' combines private data (%s), untrusted input (%s) and egress (%s) via tool '%s' without an approval gate",
			decl.Name, privateNS, untrustedNS, e.ns, e.tool))
	}
}

func (c *Checker) toolAllowsFlowOn(tool *parser.ToolDecl, ns string) bool {
	caps := tool.Capabilities
	if len(caps) == 0 && tool.Capability != "" {
		caps = []string{tool.Capability}
	}
	for _, name := range caps {
		grant, ok := c.globalCapabilities[name]
		if !ok || len(grant.AllowFlow) == 0 {
			continue
		}
		for _, e := range grant.Effects {
			if e == ns {
				return true
			}
		}
	}
	return false
}

var evalExpectations = map[string]bool{"reply": true, "calls": true, "never": true, "denied_flows": true, "trail": true, "error": true}

func (c *Checker) checkEvalDecl(decl *parser.EvalDecl) {
	agentDecl, ok := c.globalAgents[decl.Agent]
	if !ok {
		c.addError(fmt.Sprintf("eval '%s': agent '%s' is not declared", decl.Name, decl.Agent))
		return
	}
	if len(decl.Script) == 0 && !decl.Live {
		c.addError(fmt.Sprintf("eval '%s': needs script: [...] or live: true", decl.Name))
	}
	tools := map[string]bool{}
	for _, t := range agentDecl.Tools {
		tools[t] = true
	}
	for i, expr := range decl.Script {
		step, ok := parser.ParseEvalStep(expr)
		if !ok {
			c.addError(fmt.Sprintf("eval '%s': script step %d must be call(Tool, ...) or reply(\"...\")", decl.Name, i+1))
			continue
		}
		if step.Tool != "" && !tools[step.Tool] {
			c.addError(fmt.Sprintf("eval '%s': script step %d: agent '%s' has no tool '%s'", decl.Name, i+1, decl.Agent, step.Tool))
			continue
		}
		if tool, ok := c.globalTools[step.Tool]; ok && step.Tool != "" && tool.Inputs != nil {
			argTypes := make([]Type, len(step.Args))
			for j, a := range step.Args {
				argTypes[j] = c.inferExprType(a.Value)
			}
			before := len(c.errors)
			c.checkToolRunArgs(tool, step.Args, argTypes)
			for j := before; j < len(c.errors); j++ {
				c.errors[j] = fmt.Sprintf("eval '%s': script step %d: %s", decl.Name, i+1, c.errors[j])
			}
		}
	}
	for _, e := range decl.Expect {
		if !evalExpectations[e.Key] {
			c.addError(fmt.Sprintf("eval '%s': unknown expectation '%s'", decl.Name, e.Key))
		}
	}
}

func (c *Checker) checkMCPDecl(decl *parser.MCPDecl) {
	for _, t := range decl.Tools {
		if _, ok := c.globalTools[t]; !ok {
			c.addError(fmt.Sprintf("mcp '%s': tool '%s' is not declared", decl.Name, t))
		}
	}
	switch decl.Transport {
	case "", "stdio":
	case "http":
		if decl.Port <= 0 {
			c.addError(fmt.Sprintf("mcp '%s': transport .http needs port: N", decl.Name))
		}
	default:
		c.addError(fmt.Sprintf("mcp '%s': unknown transport '.%s' — use .stdio or .http(port: N)", decl.Name, decl.Transport))
	}
	switch decl.Auth {
	case "", "none":
	case "api_key":
		if decl.Transport != "http" {
			c.addError(fmt.Sprintf("mcp '%s': auth .api_key requires transport .http", decl.Name))
		}
	default:
		c.addError(fmt.Sprintf("mcp '%s': auth '.%s' is not supported — use .api_key", decl.Name, decl.Auth))
	}
}

func (c *Checker) checkMCPImportDecl(decl *parser.MCPImportDecl) {
	if len(decl.Command) == 0 && decl.URL == "" {
		c.addError(fmt.Sprintf("mcp_import '%s': needs command: [...] or url: \"...\"", decl.Name))
	}
	if decl.Auth != nil {
		if decl.URL == "" {
			c.addError(fmt.Sprintf("mcp_import '%s': auth requires url", decl.Name))
		}
		call, ok := decl.Auth.(*parser.CallExpression)
		fa, isField := (*parser.FieldAccessExpression)(nil), false
		if ok {
			fa, isField = call.Function.(*parser.FieldAccessExpression)
		}
		if !isField || !isIdent(fa.Left, "Cred") {
			c.addError(fmt.Sprintf("mcp_import '%s': auth must be a Cred call", decl.Name))
		}
	}
	for _, t := range decl.Tools {
		if !t.EffectsDeclared {
			c.addError(fmt.Sprintf("mcp_import '%s': tool '%s' must declare its effects", decl.Name, t.Name))
		}
		if t.Sink != "" && t.Sink != "write" && t.Sink != "egress" {
			c.addError(fmt.Sprintf("mcp_import '%s': tool '%s': unknown sink '%s'", decl.Name, t.Name, t.Sink))
		}
		for _, l := range t.Returns {
			if l != "untrusted" && l != "private" {
				c.addError(fmt.Sprintf("mcp_import '%s': tool '%s': unknown label '%s'", decl.Name, t.Name, l))
			}
		}
	}
}

func isIdent(e parser.Expression, name string) bool {
	id, ok := e.(*parser.Identifier)
	return ok && id.Value == name
}

func fieldAccepts(want, got Type) bool {
	if got == TypeNil && strings.HasPrefix(want.TypeName(), "Option[") {
		return true
	}
	return sameType(want, got)
}
