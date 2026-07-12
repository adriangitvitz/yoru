package main

import (
	"encoding/json"
	"fmt"
)

// --- Data types ---

type Customer struct {
	Name string `json:"name"`
	Tier string `json:"tier"`
}

type OrderSummary struct {
	ID     string `json:"id"`
	Item   string `json:"item"`
	Status string `json:"status"`
}

// --- Tool interface and JSON Schema ---

type ToolInput map[string]any

type Tool interface {
	Name() string
	Description() string
	InputSchema() map[string]any
	Run(input ToolInput) (any, error)
}

// --- LookupCustomer tool ---

type LookupCustomerTool struct{}

func (t LookupCustomerTool) Name() string { return "LookupCustomer" }
func (t LookupCustomerTool) Description() string {
	return "Look up a customer by email"
}
func (t LookupCustomerTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"email": map[string]any{
				"type":        "string",
				"description": "Customer email address",
			},
		},
		"required": []string{"email"},
	}
}
func (t LookupCustomerTool) Run(input ToolInput) (any, error) {
	return Customer{Name: "Alice", Tier: "pro"}, nil
}

// --- SearchOrders tool ---

type SearchOrdersTool struct{}

func (t SearchOrdersTool) Name() string { return "SearchOrders" }
func (t SearchOrdersTool) Description() string {
	return "Search orders for a customer"
}
func (t SearchOrdersTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"email": map[string]any{
				"type": "string",
			},
			"limit": map[string]any{
				"type":    "integer",
				"default": 10,
			},
		},
		"required": []string{"email"},
	}
}
func (t SearchOrdersTool) Run(input ToolInput) (any, error) {
	return []OrderSummary{
		{ID: "ord-1", Item: "Widget", Status: "delivered"},
		{ID: "ord-2", Item: "Gadget", Status: "shipped"},
	}, nil
}

// --- RefundOrder tool ---

type RefundOrderTool struct{}

func (t RefundOrderTool) Name() string { return "RefundOrder" }
func (t RefundOrderTool) Description() string {
	return "Issue a refund for an order"
}
func (t RefundOrderTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"order_id": map[string]any{
				"type": "string",
			},
			"reason": map[string]any{
				"type": "string",
			},
		},
		"required": []string{"order_id", "reason"},
	}
}
func (t RefundOrderTool) Run(input ToolInput) (any, error) {
	orderID, _ := input["order_id"].(string)
	reason, _ := input["reason"].(string)
	return fmt.Sprintf("Refund issued for %s: %s", orderID, reason), nil
}

// --- Tool Registry ---

type ToolRegistry struct {
	tools map[string]Tool
}

func NewToolRegistry() *ToolRegistry {
	return &ToolRegistry{tools: make(map[string]Tool)}
}

func (r *ToolRegistry) Register(t Tool) {
	r.tools[t.Name()] = t
}

func (r *ToolRegistry) Call(name string, input ToolInput) (any, error) {
	tool, ok := r.tools[name]
	if !ok {
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
	return tool.Run(input)
}

func (r *ToolRegistry) ListTools() []map[string]any {
	var tools []map[string]any
	for _, t := range r.tools {
		tools = append(tools, map[string]any{
			"name":        t.Name(),
			"description": t.Description(),
			"inputSchema": t.InputSchema(),
		})
	}
	return tools
}

// --- Agent config ---

type AgentConfig struct {
	Model        string
	SystemPrompt string
	Tools        *ToolRegistry
	MaxTurns     int
	BudgetTokens int
}

// --- MCP server skeleton ---

type MCPServer struct {
	Name      string
	Version   string
	Tools     *ToolRegistry
	Transport string
}

func (s *MCPServer) HandleListTools() ([]byte, error) {
	tools := s.Tools.ListTools()
	return json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"result":  map[string]any{"tools": tools},
	})
}

func (s *MCPServer) HandleCallTool(name string, args ToolInput) ([]byte, error) {
	result, err := s.Tools.Call(name, args)
	if err != nil {
		return json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"error":   map[string]any{"code": -1, "message": err.Error()},
		})
	}
	return json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"result":  map[string]any{"content": result},
	})
}

func main() {
	// Build tool registry
	registry := NewToolRegistry()
	registry.Register(LookupCustomerTool{})
	registry.Register(SearchOrdersTool{})
	registry.Register(RefundOrderTool{})

	// Direct tool invocation
	customer, _ := registry.Call("LookupCustomer", ToolInput{"email": "alice@example.com"})
	c := customer.(Customer)
	fmt.Printf("Customer: %s (%s)\n", c.Name, c.Tier)

	orders, _ := registry.Call("SearchOrders", ToolInput{"email": "alice@example.com"})
	o := orders.([]OrderSummary)
	fmt.Printf("Orders: %d\n", len(o))

	refund, _ := registry.Call("RefundOrder", ToolInput{"order_id": "ord-1", "reason": "defective"})
	fmt.Println(refund)
}
