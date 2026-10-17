package interpreter

type EffectHandler struct {
	EffectName string
	Provider   Value
}

type EffectStack struct {
	handlers []EffectHandler
	cache    map[string]Value
}

func NewEffectStack() *EffectStack {
	return &EffectStack{cache: make(map[string]Value)}
}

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

func (s *EffectStack) Push(h EffectHandler) {
	s.handlers = append(s.handlers, h)
	s.rebuildCache()
}

func (s *EffectStack) Pop() {
	if len(s.handlers) > 0 {
		s.handlers = s.handlers[:len(s.handlers)-1]
		s.rebuildCache()
	}
}

func (s *EffectStack) Resolve(effectName string) (Value, bool) {
	v, ok := s.cache[effectName]
	return v, ok
}

type EffectProvider interface {
	EffectName() string
	Methods() map[string]Value
}

func (interp *Interpreter) ResolveEffectProvider(name string) (Value, bool) {
	return interp.effectStack.Resolve(name)
}

func (interp *Interpreter) InstallProvider(p EffectProvider) {
	handler := EffectHandler{
		EffectName: p.EffectName(),
		Provider:   &ObjectVal{TypeName: p.EffectName(), Fields: p.Methods()},
	}
	interp.effectStack.Push(handler)
}

func RuntimeEffects() map[string]bool { return defaultRuntimeEffects() }
