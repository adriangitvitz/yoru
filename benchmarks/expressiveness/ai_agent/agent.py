import json
from dataclasses import dataclass, field, asdict
from typing import Any


# --- Data types ---

@dataclass
class Customer:
    name: str
    tier: str


@dataclass
class OrderSummary:
    id: str
    item: str
    status: str


# --- Tool base ---

class Tool:
    name: str = ""
    description: str = ""

    def input_schema(self) -> dict:
        raise NotImplementedError

    def run(self, **kwargs) -> Any:
        raise NotImplementedError


# --- LookupCustomer ---

class LookupCustomerTool(Tool):
    name = "LookupCustomer"
    description = "Look up a customer by email"

    def input_schema(self) -> dict:
        return {
            "type": "object",
            "properties": {
                "email": {"type": "string", "description": "Customer email"},
            },
            "required": ["email"],
        }

    def run(self, email: str = "", **kwargs) -> Customer:
        return Customer(name="Alice", tier="pro")


# --- SearchOrders ---

class SearchOrdersTool(Tool):
    name = "SearchOrders"
    description = "Search orders for a customer"

    def input_schema(self) -> dict:
        return {
            "type": "object",
            "properties": {
                "email": {"type": "string"},
                "limit": {"type": "integer", "default": 10},
            },
            "required": ["email"],
        }

    def run(self, email: str = "", limit: int = 10, **kwargs) -> list:
        return [
            OrderSummary(id="ord-1", item="Widget", status="delivered"),
            OrderSummary(id="ord-2", item="Gadget", status="shipped"),
        ]


# --- RefundOrder ---

class RefundOrderTool(Tool):
    name = "RefundOrder"
    description = "Issue a refund for an order"

    def input_schema(self) -> dict:
        return {
            "type": "object",
            "properties": {
                "order_id": {"type": "string"},
                "reason": {"type": "string"},
            },
            "required": ["order_id", "reason"],
        }

    def run(self, order_id: str = "", reason: str = "", **kwargs) -> str:
        return f"Refund issued for {order_id}: {reason}"


# --- Tool Registry ---

class ToolRegistry:
    def __init__(self):
        self.tools: dict[str, Tool] = {}

    def register(self, tool: Tool):
        self.tools[tool.name] = tool

    def call(self, name: str, **kwargs) -> Any:
        if name not in self.tools:
            raise ValueError(f"Unknown tool: {name}")
        return self.tools[name].run(**kwargs)

    def list_tools(self) -> list[dict]:
        return [
            {
                "name": t.name,
                "description": t.description,
                "inputSchema": t.input_schema(),
            }
            for t in self.tools.values()
        ]


# --- Agent config ---

@dataclass
class AgentConfig:
    model: str = ""
    system_prompt: str = ""
    tools: ToolRegistry = field(default_factory=ToolRegistry)
    max_turns: int = 10
    budget_tokens: int = 8192


# --- MCP server skeleton ---

class MCPServer:
    def __init__(self, name: str, version: str, registry: ToolRegistry):
        self.name = name
        self.version = version
        self.registry = registry

    def handle_list_tools(self) -> str:
        return json.dumps({
            "jsonrpc": "2.0",
            "result": {"tools": self.registry.list_tools()},
        })

    def handle_call_tool(self, name: str, args: dict) -> str:
        try:
            result = self.registry.call(name, **args)
            content = asdict(result) if hasattr(result, "__dataclass_fields__") else result
            return json.dumps({
                "jsonrpc": "2.0",
                "result": {"content": content},
            })
        except Exception as e:
            return json.dumps({
                "jsonrpc": "2.0",
                "error": {"code": -1, "message": str(e)},
            })


def main():
    # Build registry
    registry = ToolRegistry()
    registry.register(LookupCustomerTool())
    registry.register(SearchOrdersTool())
    registry.register(RefundOrderTool())

    # Direct tool invocation
    customer = registry.call("LookupCustomer", email="alice@example.com")
    print(f"Customer: {customer.name} ({customer.tier})")

    orders = registry.call("SearchOrders", email="alice@example.com")
    print(f"Orders: {len(orders)}")

    refund = registry.call("RefundOrder", order_id="ord-1", reason="defective")
    print(refund)


if __name__ == "__main__":
    main()
