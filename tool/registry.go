package tool

import (
	"encoding/json"
	"fmt"
	"sync"
)

type InvokeFunc func(argsJSON json.RawMessage) (string, error)

type RegisteredTool struct {
	Schema    *ToolSchema
	InvokeFn InvokeFunc
}

type Registry struct {
	mu    sync.RWMutex
	tools map[string]*RegisteredTool
}

func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]*RegisteredTool)}
}

func (r *Registry) Register(schema *ToolSchema, fn InvokeFunc) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.tools[schema.Name]; exists {
		return fmt.Errorf("tool '%s' already registered", schema.Name)
	}

	r.tools[schema.Name] = &RegisteredTool{Schema: schema, InvokeFn: fn}
	return nil
}

func (r *Registry) Lookup(name string) *RegisteredTool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.tools[name]
}

func (r *Registry) Invoke(name string, argsJSON json.RawMessage) (string, error) {
	r.mu.RLock()
	tool, exists := r.tools[name]
	r.mu.RUnlock()

	if !exists {
		return "", fmt.Errorf("unknown tool '%s'", name)
	}

	if !json.Valid(argsJSON) {
		return "", fmt.Errorf("invalid JSON")
	}

	return tool.InvokeFn(argsJSON)
}

func (r *Registry) Schemas() []*ToolSchema {
	r.mu.RLock()
	defer r.mu.RUnlock()

	schemas := make([]*ToolSchema, 0, len(r.tools))
	for _, t := range r.tools {
		schemas = append(schemas, t.Schema)
	}
	return schemas
}
