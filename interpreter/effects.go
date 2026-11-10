package interpreter

// EffectHandler binds an effect name to a provider (an ObjectVal with method fields).
type EffectHandler struct {
	EffectName string
	Provider   Value
}

// EffectStack is a dynamic scope stack for effect handlers.
// Handlers are pushed when entering a handle block and popped on exit.
//
// Resolve is the hot path (called on every effect operation inside pipelines,
// tools, services) so we keep a cached top-most-handler map. The cache is
// rebuilt eagerly on Push/Pop: this trades an O(N) rebuild for an O(1) Resolve,
// which wins decisively for the typical "stable stack + many resolves" pattern.
type EffectStack struct {
	handlers []EffectHandler
	cache    map[string]Value
}

// NewEffectStack creates an empty effect stack.
func NewEffectStack() *EffectStack {
	return &EffectStack{cache: make(map[string]Value)}
}

// rebuildCache walks handlers bottom-up so the top-most provider for each
// effect name wins (later writes overwrite earlier). Reuses the existing
// map allocation when possible — clear() empties without freeing the bucket
// array, eliminating per-Push/Pop allocations.
func (s *EffectStack) rebuildCache() {
	if s.cache == nil {
		s.cache = make(map[string]Value, len(s.handlers))
	} else {
		clear(s.cache)
	}
	for _, h := range s.handlers {
		s.cache[h.EffectName] = h.Provider
	}
}

// Push adds a handler to the top of the stack.
func (s *EffectStack) Push(h EffectHandler) {
	s.handlers = append(s.handlers, h)
	s.rebuildCache()
}

// Pop removes the topmost handler.
func (s *EffectStack) Pop() {
	if len(s.handlers) > 0 {
		s.handlers = s.handlers[:len(s.handlers)-1]
		s.rebuildCache()
	}
}

// Resolve returns the top-most handler matching effectName.
// O(1) via the cache rebuilt on every Push/Pop.
func (s *EffectStack) Resolve(effectName string) (Value, bool) {
	v, ok := s.cache[effectName]
	return v, ok
}

// EffectProvider is the interface for stdlib effect namespaces.
// Each provider supplies a name and a map of methods (BuiltinVal entries).
type EffectProvider interface {
	EffectName() string
	Methods() map[string]Value
}

// ResolveEffectProvider returns the currently-active provider object for
// an effect namespace — the innermost handle() override wins, exactly as
// effect calls resolve. Used by the service layer to reach Metric methods
// for the auto /metrics endpoint and the Metrics middleware without an
// interpreter round-trip.
func (interp *Interpreter) ResolveEffectProvider(name string) (Value, bool) {
	return interp.effectStack.Resolve(name)
}

// InstallProvider registers an EffectProvider at the bottom of the effect stack.
// User-level handle() blocks still override stdlib providers.
func (interp *Interpreter) InstallProvider(p EffectProvider) {
	handler := EffectHandler{
		EffectName: p.EffectName(),
		Provider:   &ObjectVal{TypeName: p.EffectName(), Fields: p.Methods()},
	}
	interp.effectStack.Push(handler)
}

func RuntimeEffects() map[string]bool { return defaultRuntimeEffects() }
