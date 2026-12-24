package typechecker

import "testing"

const addToolSrc = "tool Add {\n  description: \"add\"\n  input { a: Int }\n  output: Int\n  effect: []\n  fn run(self, i: Add.Input) -> Int { i.a }\n}\n"

func TestChecker_MCP_UndeclaredTool(t *testing.T) {
	checkErrorsExactly(t, addToolSrc+"mcp S {\n  name: \"s\"\n  version: \"1\"\n  tools: [Nope]\n  transport: .stdio\n}", "mcp 'S': tool 'Nope' is not declared")
}

func TestChecker_MCP_UnknownTransport(t *testing.T) {
	checkErrorsExactly(t, addToolSrc+"mcp S {\n  name: \"s\"\n  version: \"1\"\n  tools: [Add]\n  transport: .carrier\n}", "mcp 'S': unknown transport '.carrier' — use .stdio or .http(port: N)")
}

func TestChecker_MCP_HTTPNeedsPort(t *testing.T) {
	checkErrorsExactly(t, addToolSrc+"mcp S {\n  name: \"s\"\n  version: \"1\"\n  tools: [Add]\n  transport: .http\n}", "mcp 'S': transport .http needs port: N")
}

func TestChecker_MCP_UnsupportedAuth(t *testing.T) {
	checkErrorsExactly(t, addToolSrc+"mcp S {\n  name: \"s\"\n  version: \"1\"\n  tools: [Add]\n  transport: .http(port: 8080)\n  auth: .jwt(secret: \"x\")\n}", "mcp 'S': auth '.jwt' is not supported — use .api_key")
}

func TestChecker_MCP_APIKeyNeedsHTTP(t *testing.T) {
	checkErrorsExactly(t, addToolSrc+"mcp S {\n  name: \"s\"\n  version: \"1\"\n  tools: [Add]\n  transport: .stdio\n  auth: .api_key\n}", "mcp 'S': auth .api_key requires transport .http")
}

func TestChecker_MCP_ValidHTTPWithAPIKey(t *testing.T) {
	checkOK(t, addToolSrc+"mcp S {\n  name: \"s\"\n  version: \"1\"\n  tools: [Add]\n  transport: .http(port: 8080)\n  auth: .api_key\n}")
}
