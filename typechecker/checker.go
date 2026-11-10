package typechecker

import (
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/adriangitvitz/yoru/flow"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
)

// CheckResult holds the outcome of type checking.
type CheckResult struct {
	Errors   []string
	Warnings []string
}

// CheckSource parses and type-checks a Yoru source string.
func CheckSource(src string) *CheckResult {
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		result := &CheckResult{}
		for _, e := range p.Errors() {
			result.Errors = append(result.Errors, "parse error: "+e)
		}
		return result
	}
	c := NewChecker()
	return c.Check(prog)
}

// Binding represents a variable in scope.
type Binding struct {
	Type       Type
	Capability string // iso/trn/ref/val/box/tag or ""
	Mutable    bool
	Consumed   bool
}

// Scope is a lexical scope with parent chain.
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

// Checker walks the AST and enforces type, capability, and effect rules.
type Checker struct {
	globalTypes  map[string]Type
	globalFns    map[string]*FnType
	globalActors map[string]*ActorType
	scope        *Scope
	errors       []string
	warnings     []string

	// Function context
	currentFnName      string
	currentFnReturn    Type
	currentFnEffects   []string
	usedEffects        map[string]bool
	handledEffects     map[string]bool
	insideActor        bool
	currentActorName   string
	knownFnEffects     map[string][]string               // fn name -> declared effects
	globalTools        map[string]*parser.ToolDecl       // tool name -> decl (for agent effect propagation)
	globalAgents       map[string]*parser.AgentDecl
	globalCapabilities map[string]*parser.CapabilityDecl // perm-cap grant name -> decl (effects it authorizes)
	// preludeOwned marks type names inherited from the multi-file prelude
	// (CheckMultiFile): the file re-declaring its own echoed name is not a
	// collision. Empty in single-file checks.
	preludeOwned  map[string]bool
	bodyHasReturn bool

	// Known effect namespaces — per-Checker so concurrent type checks
	// (e.g., per-HTTP-request) don't race on a global map.
	knownEffects map[string]bool
}

// defaultKnownEffects returns the set of Phase-0 built-in effects every
// Checker recognizes. Each call returns a fresh map.
func defaultKnownEffects() map[string]bool {
	return map[string]bool{
		"HTTP": true, "DB": true, "IO": true, "LLM": true, "Log": true,
		"Agent": true, "Stream": true, "Spawn": true, "Metric": true, "Clock": true,
		"Crypto": true, "Time": true, "JSON": true, "Redis": true, "Rabbit": true, "SQS": true, "Kafka": true,
		"Subprocess": true, "Checkpoint": true, "Cred": true, "Label": true,
		"FS": true, "Path": true, "Fuzzy": true, "Diff": true,
	}
}

// Builtin type names.
var builtinTypes = map[string]Type{
	"Int":    TypeInt,
	"Float":  TypeFloat,
	"String": TypeString,
	"Bool":   TypeBool,
	"Nil":    TypeNil,
	"Void":   TypeVoid,
	"Bytes":  &BuiltinType{Name: "Bytes"},
}

func NewChecker() *Checker {
	return &Checker{
		globalTypes:        make(map[string]Type),
		globalFns:          make(map[string]*FnType),
		globalActors:       make(map[string]*ActorType),
		scope:              newScope(nil),
		knownFnEffects:     make(map[string][]string),
		globalTools:        make(map[string]*parser.ToolDecl),
		globalAgents:       make(map[string]*parser.AgentDecl),
		globalCapabilities: make(map[string]*parser.CapabilityDecl),
		preludeOwned:       make(map[string]bool),
		usedEffects:        make(map[string]bool),
		handledEffects:     make(map[string]bool),
		knownEffects:       defaultKnownEffects(),
	}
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

// resolveType converts a type expression string to a Type.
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
	// List shorthand: [T]
	if strings.HasPrefix(typeExpr, "[") && strings.HasSuffix(typeExpr, "]") {
		inner := typeExpr[1 : len(typeExpr)-1]
		elem := c.resolveType(inner)
		if elem != nil {
			return &ListType{Element: elem}
		}
	}
	// Generic: Name[T, U]
	if idx := strings.Index(typeExpr, "["); idx > 0 {
		return &BuiltinType{Name: typeExpr}
	}
	return nil
}

// typesMatch returns true if two types are compatible.
// UnknownType matches anything.
func typesMatch(a, b Type) bool {
	if a == nil || b == nil {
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

// Check performs two-pass type checking on a program.
func (c *Checker) Check(prog *parser.Program) *CheckResult {
	c.collectDeclarations(prog)
	c.checkBodies(prog)
	return &CheckResult{Errors: c.errors, Warnings: c.warnings}
}

// ---------------------------------------------------------------------------
// Pass 1: Declaration collection
// ---------------------------------------------------------------------------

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
			// Agents are spawnable just like actors. Register them as
			// minimal ActorType entries so `spawn AgentName()` passes the
			// typechecker; runtime handles the real wiring.
			c.globalActors[s.Name] = &ActorType{Name: s.Name}
			c.globalAgents[s.Name] = s
		case *parser.ToolDecl:
			// Registered so an agent's effect check can propagate the
			// declared effects of every tool it may invoke.
			c.globalTools[s.Name] = s
		case *parser.CapabilityDecl:
			// Permission-capability grant: name -> effects it authorizes.
			c.globalCapabilities[s.Name] = s
			for _, l := range s.AllowFlow {
				if l != "untrusted" && l != "private" {
					c.addError(fmt.Sprintf("capability '%s': unknown flow label '%s'", s.Name, l))
				}
			}
		case *parser.EffectDecl:
			c.knownEffects[s.Name] = true
		case *parser.ExportStatement:
			// Unwrap and collect inner declaration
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
			// no-op: imports resolved by interpreter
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
}

func (c *Checker) collectFnDecl(decl *parser.FnDecl) {
	ft := &FnType{
		Name:       decl.Name,
		ReturnType: c.resolveType(decl.ReturnType),
		Effects:    decl.Effects,
	}
	for _, p := range decl.Params {
		ft.Params = append(ft.Params, c.resolveType(p.TypeExpr))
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
		}
		for _, p := range rb.Params {
			rt.Params[p.Name] = c.resolveType(p.TypeExpr)
		}
		actor.Receives[rb.MessageType] = rt
	}
	c.globalTypes[decl.Name] = actor
	c.globalActors[decl.Name] = actor
}

// ---------------------------------------------------------------------------
// Pass 2: Body checking
// ---------------------------------------------------------------------------

func (c *Checker) checkBodies(prog *parser.Program) {
	// First pre-register top-level lets/muts so function bodies that come
	// after (or are hoisted by collectFnDecl) can resolve those names.
	// Types are TypeUnknown because we run before the per-statement check
	// pass; the runtime is dynamic enough to compensate.
	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *parser.LetStatement:
			c.scope.define(s.Name, &Binding{Type: TypeUnknown, Capability: "val"})
		case *parser.MutStatement:
			c.scope.define(s.Name, &Binding{Type: TypeUnknown, Capability: "ref"})
		}
	}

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
		case *parser.PipelineDecl:
			c.checkPipelineDecl(s)
		case *parser.ServiceDecl:
			c.checkServiceDecl(s)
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
			// no-op: imports resolved by interpreter
		}
	}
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

	// Save function context
	prevFnName := c.currentFnName
	prevFnReturn := c.currentFnReturn
	prevFnEffects := c.currentFnEffects
	prevReturn := c.bodyHasReturn

	c.currentFnName = decl.Name
	c.currentFnReturn = c.resolveType(decl.ReturnType)
	c.currentFnEffects = decl.Effects
	c.bodyHasReturn = false

	// Bind parameters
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

		// Check return type
		if decl.ReturnType != "" {
			if bodyType == nil || bodyType == TypeVoid {
				c.addError(fmt.Sprintf("must return %s but body may not return a value", decl.ReturnType))
			} else if !typesMatch(c.currentFnReturn, bodyType) {
				c.addError(fmt.Sprintf("return type mismatch: expected %s, got %s",
					c.currentFnReturn.TypeName(), bodyType.TypeName()))
			}
		}

		// Check effects
		c.checkEffects(decl.Name, decl.Effects)
	})

	// Restore function context
	c.currentFnName = prevFnName
	c.currentFnReturn = prevFnReturn
	c.currentFnEffects = prevFnEffects
	c.bodyHasReturn = prevReturn
}

// ---------------------------------------------------------------------------
// Governed-surface effect checking (Session 35, Item 1c)
//
// Effect discipline is enforced ONLY where a construct declares an effect
// set. A construct with no `effect:` clause is legacy/ungoverned and left
// unchecked — so turning governance on is opt-in and pre-existing code keeps
// compiling. The construct-level declared set is authoritative; a run fn's
// own effect suffix is advisory and must not diverge (D3).
// ---------------------------------------------------------------------------

// checkGovernedFnBody walks a governed fn body in a fresh scope + effect
// scope and checks its recorded effects against `declared` using ef. It does
// NOT enforce the fn's own effect suffix or its return type — the governing
// construct owns the declared set.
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

// effectsUsedByExpr records the effects an expression performs (walking a
// lambda's body via checkLambda) in a fresh effect scope.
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
		// D3: a present run-fn effect suffix must equal the tool-level set.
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

	// Permission-capability authorization (Item 2b): every declared effect
	// must be authorized by a declared perm-cap grant, and every referenced
	// grant must exist. Opt-in AND independent of effect checking — a tool
	// with `capability:` but no `effect:` still validates its grants exist.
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

// authorizedEffects returns the union of effects authorized by the named
// perm-cap grants. onUndeclared is invoked for any name with no grant
// (fail-closed: an undeclared reference authorizes nothing).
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
	if decl.Budget != nil && decl.Budget.FallbackAgent != "" {
		if _, ok := c.globalActors[decl.Budget.FallbackAgent]; !ok {
			c.addError(fmt.Sprintf("agent '%s': budget fallback '%s' is not a declared agent", decl.Name, decl.Budget.FallbackAgent))
		}
	}
	if len(decl.Effects) == 0 {
		return // ungoverned agent
	}
	defer c.checkTrifecta(decl)
	declaredSet := make(map[string]bool, len(decl.Effects))
	for _, e := range decl.Effects {
		declaredSet[e] = true
	}
	for _, toolName := range decl.Tools {
		tool, ok := c.globalTools[toolName]
		if !ok {
			continue // unknown tool reference — not this check's concern
		}
		for _, eff := range c.toolEffects(tool) {
			if !declaredSet[eff] {
				c.addError(fmt.Sprintf("agent '%s': tool '%s' requires effect '%s' not declared by the agent",
					decl.Name, toolName, eff))
			}
		}
	}

	// Permission containment (Item 2b): the agent must hold every perm-cap
	// its tools require. Opt-in — an agent with no `capability:` clause is
	// permission-ungoverned and skipped.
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

func (c *Checker) checkPipelineDecl(decl *parser.PipelineDecl) {
	if len(decl.Effects) == 0 {
		return // ungoverned pipeline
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

func (c *Checker) checkServiceDecl(decl *parser.ServiceDecl) {
	if len(decl.Effects) == 0 {
		return // ungoverned service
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
				// Per-route declared-but-unused is not meaningful (routes
				// share the service effect set); undeclared direction only.
				unused: nil,
			})
			continue
		}
		// Named handler: its declared effects are known from collection.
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

	// Check state defaults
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

	// Check receive bodies
	for _, rb := range decl.Receives {
		c.checkReceiveBlock(&rb, actor)
	}
}

func (c *Checker) checkReceiveBlock(rb *parser.ReceiveBlock, actor *ActorType) {
	c.pushScope()
	defer c.popScope()

	// Bind self as ref to current actor
	c.scope.define("self", &Binding{
		Type:       actor,
		Capability: "ref",
	})

	// Bind receive params
	for _, p := range rb.Params {
		c.scope.define(p.Name, &Binding{
			Type:       c.resolveType(p.TypeExpr),
			Capability: capOrDefault(p.Capability),
		})
	}

	bodyType := c.checkBlock(rb.Body)

	// Check return type
	if rb.ReturnType != "" {
		declaredReturn := c.resolveType(rb.ReturnType)
		if bodyType != nil && declaredReturn != nil && !typesMatch(declaredReturn, bodyType) {
			c.addError(fmt.Sprintf("receive '%s' return type mismatch: expected %s, got %s",
				rb.MessageType, declaredReturn.TypeName(), bodyType.TypeName()))
		}
	}
}

// checkBlock processes a block expression and returns the type of its final expression.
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
	case *parser.ExpressionStatement:
		return c.inferExprType(s.Expression)
	case *parser.ImportStatement:
		return TypeVoid
	case *parser.LetDestructureStatement:
		// Phase 0: just infer value type, define all names as unknown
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

	// Check iso aliasing: if value is an identifier referencing an iso binding
	c.checkLetValueIso(stmt.Value)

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
		c.scope.define(stmt.Name, &Binding{
			Type:       valueType,
			Capability: cap,
		})
	}
	return TypeVoid
}

// checkLetValueIso checks if a let statement's value tries to alias an iso variable.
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
	if stmt.Value != nil {
		return c.inferExprType(stmt.Value)
	}
	return TypeVoid
}

// ---------------------------------------------------------------------------
// Expression type inference
// ---------------------------------------------------------------------------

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
		return c.inferExprType(e.Right)
	case *parser.InfixExpression:
		return c.inferInfix(e)
	case *parser.PostfixExpression:
		return c.inferExprType(e.Left)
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
			return &UnknownType{} // empty list matches any list type
		}
		var elemType Type
		for _, el := range e.Elements {
			elemType = c.inferExprType(el)
		}
		return &ListType{Element: elemType}
	case *parser.IndexExpression:
		c.inferExprType(e.Left)
		c.inferExprType(e.Index)
		return TypeUnknown
	case *parser.ForInExpression:
		c.inferExprType(e.Iterable)
		c.pushScope()
		if e.Variable != "_" {
			c.scope.define(e.Variable, &Binding{Type: TypeUnknown, Capability: "ref", Mutable: true})
		}
		bodyType := c.checkBlock(e.Body)
		c.popScope()
		// A for-loop as a fn's tail expression yields the loop body's type
		// when the body can return (e.g. `for ... { if c { return Some } }`
		// followed by a fall-through None). Returning Void here made such
		// fns fail "may not return a value" — a pre-existing bug surfaced
		// by multi-file typechecking of examples/app.
		if bodyType != nil && bodyType != TypeVoid {
			return bodyType
		}
		return TypeUnknown
	case *parser.WhileExpression:
		c.inferExprType(e.Condition)
		c.pushScope()
		c.checkBlock(e.Body)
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
	// Known effect namespace (HTTP, DB, etc.)
	if c.knownEffects[ident.Value] {
		return &EffectNamespaceType{Name: ident.Value}
	}
	b, ok := c.scope.lookup(ident.Value)
	if !ok {
		// Uppercase identifiers not in scope are treated as external type references
		// (constructors, message types, etc.) — Phase 0 doesn't have imports
		if len(ident.Value) > 0 && ident.Value[0] >= 'A' && ident.Value[0] <= 'Z' {
			return TypeUnknown
		}
		c.addError(fmt.Sprintf("undefined variable '%s'", ident.Value))
		return TypeVoid
	}
	return b.Type
}

func (c *Checker) inferInfix(expr *parser.InfixExpression) Type {
	// Send expression: target <- message
	if expr.Operator == "<-" {
		c.checkSendExpression(expr)
		return TypeVoid
	}

	leftType := c.inferExprType(expr.Left)
	rightType := c.inferExprType(expr.Right)

	switch expr.Operator {
	case "+", "-", "*", "/", "%":
		if leftType != nil && leftType != TypeVoid {
			return leftType
		}
		return rightType
	case "==", "!=", "<", ">", "<=", ">=", "&&", "||":
		return TypeBool
	}
	return leftType
}

func (c *Checker) inferCall(expr *parser.CallExpression) Type {
	// Check args
	for _, arg := range expr.Args {
		c.inferExprType(arg.Value)
	}

	switch fn := expr.Function.(type) {
	case *parser.Identifier:
		return c.inferFnCall(fn.Value)
	case *parser.FieldAccessExpression:
		return c.inferMethodCall(fn)
	}

	return TypeUnknown
}

func (c *Checker) inferFnCall(fnName string) Type {
	if ft, ok := c.globalFns[fnName]; ok {
		// Propagate callee effects
		for _, eff := range ft.Effects {
			c.recordEffect(eff)
		}
		if ft.ReturnType != nil {
			return ft.ReturnType
		}
		// Unresolvable return type (e.g. an enum the checker doesn't model,
		// like Option/Result): unknown, NOT void — treating it as void made
		// tail calls to such fns fail "must return X but body may not return
		// a value" in multi-file checks.
		return TypeUnknown
	}
	// Could be a type constructor or external function — return unknown
	return TypeUnknown
}

func (c *Checker) inferMethodCall(fa *parser.FieldAccessExpression) Type {
	leftType := c.inferExprType(fa.Left)
	// Effect namespace method call (HTTP.get, DB.query, etc.)
	if ns, ok := leftType.(*EffectNamespaceType); ok {
		c.recordEffect(ns.Name)
		return TypeUnknown
	}
	return TypeUnknown
}

func (c *Checker) inferFieldAccess(expr *parser.FieldAccessExpression) Type {
	leftType := c.inferExprType(expr.Left)
	if leftType == nil || leftType == TypeVoid {
		// `Enum.Variant` on an enum the checker doesn't model (Option,
		// Result, user enums declared in another file): the variant value's
		// type is unknown, not void. Returning void here made tail
		// expressions like a bare `Option.None` fail "may not return a
		// value" — a pre-existing bug surfaced by multi-file typechecking.
		if ident, ok := expr.Left.(*parser.Identifier); ok && len(ident.Value) > 0 && ident.Value[0] >= 'A' && ident.Value[0] <= 'Z' {
			return TypeUnknown
		}
		return TypeVoid
	}

	// Tag access — cannot read actor state
	if tag, ok := leftType.(*TagType); ok {
		if actor, ok := c.globalActors[tag.ActorName]; ok {
			if _, hasState := actor.States[expr.Field]; hasState {
				c.addError(fmt.Sprintf("cannot access actor state from outside: '%s'", expr.Field))
				return TypeVoid
			}
		}
	}

	// Object field access
	if obj, ok := leftType.(*ObjectType); ok {
		if ft, exists := obj.Fields[expr.Field]; exists {
			return ft
		}
	}

	// Actor self field access (inside receive blocks)
	if actor, ok := leftType.(*ActorType); ok {
		if st, exists := actor.States[expr.Field]; exists {
			return st
		}
	}

	// `Enum.Variant` where the enum isn't modeled by the checker (Option,
	// Result, or an enum declared in another multi-file module): the left
	// side inferred as Unknown. The variant value's type is unknown, not
	// void — returning void made bare tails like `Option.None` fail
	// "may not return a value" (pre-existing, surfaced by multi-file
	// typechecking).
	if _, unknown := leftType.(*UnknownType); unknown {
		return TypeUnknown
	}

	return TypeVoid
}

func (c *Checker) checkAssignment(expr *parser.AssignmentExpression) Type {
	c.inferExprType(expr.Value)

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
	case *parser.FieldAccessExpression:
		c.inferExprType(target)
	}
	return TypeVoid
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

func (c *Checker) checkHandle(expr *parser.HandleExpression) Type {
	if !c.knownEffects[expr.EffectName] {
		c.addError(fmt.Sprintf("unknown effect '%s'", expr.EffectName))
		return TypeVoid
	}

	// Evaluate handler expression (lenient — may reference external types)
	c.inferExprType(expr.Handler)

	// Add this effect to handled set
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

func (c *Checker) checkIf(expr *parser.IfExpression) Type {
	c.inferExprType(expr.Condition)

	c.pushScope()
	consType := c.checkBlock(expr.Consequence)
	c.popScope()

	if expr.Alternative != nil {
		c.pushScope()
		altType := c.checkBlock(expr.Alternative)
		c.popScope()
		_ = altType
	}

	return consType
}

func (c *Checker) checkMatch(expr *parser.MatchExpression) Type {
	c.inferExprType(expr.Subject)

	var resultType Type
	for _, arm := range expr.Arms {
		c.pushScope()
		// Destructure-pattern bindings: `Ok(value)` → value
		for _, name := range arm.Pattern.Bindings {
			c.scope.define(name, &Binding{Type: TypeUnknown, Capability: "ref"})
		}
		// Object-style destructure bindings: `Point { x, y }` binds x and y;
		// `Point { x: bound }` binds `bound`; `Point { x: 0 }` binds nothing.
		if arm.Pattern.Kind == "object_destructure" {
			for _, of := range arm.Pattern.ObjectFields {
				if of.Subpattern == nil {
					c.scope.define(of.Field, &Binding{Type: TypeUnknown, Capability: "ref"})
				} else if of.Subpattern.Kind == "identifier" && of.Subpattern.Value != "" {
					first := of.Subpattern.Value[0]
					if first >= 'a' && first <= 'z' && of.Subpattern.Value != "_" {
						c.scope.define(of.Subpattern.Value, &Binding{Type: TypeUnknown, Capability: "ref"})
					}
				}
			}
		}
		// Bare-lowercase identifier patterns bind the whole subject — mirrors
		// the interpreter's matchPattern (Tier E). Lets `match r { v if v.x > 0 => ... }`
		// pass type checking; the body sees `v` as TypeUnknown.
		if arm.Pattern.Kind == "identifier" && arm.Pattern.Value != "" {
			first := arm.Pattern.Value[0]
			if first >= 'a' && first <= 'z' && arm.Pattern.Value != "true" && arm.Pattern.Value != "false" {
				c.scope.define(arm.Pattern.Value, &Binding{Type: TypeUnknown, Capability: "ref"})
			}
		}
		// Guards run with the same scope; just infer to surface errors.
		if arm.Guard != nil {
			c.inferExprType(arm.Guard)
		}
		armType := c.inferExprType(arm.Body)
		c.popScope()
		if resultType == nil && armType != nil {
			resultType = armType
		}
	}
	return resultType
}

func (c *Checker) checkObjectLiteral(expr *parser.ObjectLiteral) Type {
	for _, f := range expr.Fields {
		c.inferExprType(f.Value)
	}
	if expr.Name == "" {
		// Bare `{ k: v }` literal — typed as the generic "Object" runtime type.
		return &BuiltinType{Name: "Object"}
	}
	if t, ok := c.globalTypes[expr.Name]; ok {
		return t
	}
	return &BuiltinType{Name: expr.Name}
}

func (c *Checker) checkLambda(expr *parser.LambdaExpression) Type {
	c.pushScope()
	defer c.popScope()
	for _, p := range expr.Params {
		c.scope.define(p.Name, &Binding{
			Type:       c.resolveType(p.TypeExpr),
			Capability: capOrDefault(p.Capability),
		})
	}
	bodyType := c.checkBlock(expr.Body)
	if expr.ReturnType != "" {
		return c.resolveType(expr.ReturnType)
	}
	return bodyType
}

// ---------------------------------------------------------------------------
// Capability enforcement
// ---------------------------------------------------------------------------

func (c *Checker) checkSendExpression(expr *parser.InfixExpression) {
	// Evaluate target (left side)
	c.inferExprType(expr.Left)

	// Check the message (right side)
	if ident, ok := expr.Right.(*parser.Identifier); ok {
		b, found := c.scope.lookup(ident.Value)
		if !found {
			// Not a variable — likely a message type name (e.g., Ping, Increment)
			// This is valid — no error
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
		// val is fine to send
		return
	}
	// Non-identifier message — just evaluate
	c.inferExprType(expr.Right)
}

// ---------------------------------------------------------------------------
// Effect enforcement
// ---------------------------------------------------------------------------

func (c *Checker) recordEffect(effect string) {
	if c.handledEffects[effect] {
		return
	}
	c.usedEffects[effect] = true
}

// effectErrors builds the two effect-discipline messages for a construct.
// The formatter carries the construct's identity so governance errors name
// the tool/agent/pipeline/service. A formatter returning "" suppresses that
// direction (e.g. services do not check declared-but-unused per route).
type effectErrors struct {
	undeclared func(effect string) string // "used but not declared"
	unused     func(effect string) string // "declared but never used"
}

// checkEffectsFormatted runs used⊆declared and declared-but-unused over the
// current usedEffects, emitting messages via ef. Shared by fn/main and every
// governed construct.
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
				return fmt.Sprintf("unhandled effect '%s': main() must have no unhandled effects", effect)
			}
			return fmt.Sprintf("effect '%s' used but not declared", effect)
		},
		unused: func(effect string) string {
			return fmt.Sprintf("effect '%s' declared but never used", effect)
		},
	})
}

// inEffectScope runs fn with fresh usedEffects/handledEffects maps and
// restores the previous ones afterward. Every construct body that records
// effects MUST go through this so accounting never bleeds across constructs
// (the maps are checker-wide).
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

// sameEffectSet reports whether two effect lists denote the same set.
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

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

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

var evalExpectations = map[string]bool{"reply": true, "calls": true, "never": true, "denied_flows": true, "trail": true}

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
		}
	}
	for _, e := range decl.Expect {
		if !evalExpectations[e.Key] {
			c.addError(fmt.Sprintf("eval '%s': unknown expectation '%s'", decl.Name, e.Key))
		}
	}
}
