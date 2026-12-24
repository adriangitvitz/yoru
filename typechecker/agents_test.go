package typechecker

import "testing"

const lookupAgentSrc = "tool Lookup {\n  description: \"lookup\"\n  input { id: String }\n  output: String\n  effect: []\n  fn run(self, i: Lookup.Input) -> String { i.id }\n}\nagent Support {\n  model: \"m\"\n  system: \"s\"\n  tools: [Lookup]\n}\n"

func TestChecker_Agent_UndeclaredTool(t *testing.T) {
	checkErrorsExactly(t, "agent A {\n  model: \"m\"\n  system: \"s\"\n  tools: [Nope]\n}", "agent 'A': tool 'Nope' is not declared")
}

func TestChecker_Agent_NameIsAType_ChatIsResultString(t *testing.T) {
	checkErrorsExactly(t, lookupAgentSrc+"fn ask(h: Support) -> Result[Int, Error] {\n  let n: Int = h.chat(\"hi\")?\n  Ok(n)\n}",
		"type mismatch: expected Int, got String")
}

func TestChecker_Eval_ScriptCallArgumentsChecked(t *testing.T) {
	checkErrorsExactly(t, lookupAgentSrc+"eval Bad {\n  agent: Support\n  prompt: \"p\"\n  script: [\n    call(Lookup, idd: \"1\"),\n    call(Lookup, id: 5),\n    reply(\"x\"),\n  ]\n  expect { calls: [Lookup] }\n}",
		"eval 'Bad': script step 1: tool 'Lookup' has no input 'idd'",
		"eval 'Bad': script step 1: tool 'Lookup' is missing input 'id'",
		"eval 'Bad': script step 2: input 'id' of tool 'Lookup': expected String, got Int")
}

func TestChecker_Eval_ErrorExpectationIsKnown(t *testing.T) {
	checkOK(t, lookupAgentSrc+"eval E {\n  agent: Support\n  prompt: \"p\"\n  script: [ reply(\"x\") ]\n  expect { error: \"agent_error\" }\n}")
}

func TestChecker_Eval_ScriptMayCallImportedTool(t *testing.T) {
	checkOK(t, "mcp_import Calc {\n  command: [\"calc\"]\n  tools {\n    Add { effect: [] }\n  }\n}\nagent M {\n  model: \"m\"\n  system: \"s\"\n  tools: [Calc.Add]\n}\neval E {\n  agent: M\n  prompt: \"p\"\n  script: [\n    call(Calc.Add, a: 2),\n    reply(\"x\"),\n  ]\n  expect { calls: [Calc.Add] }\n}")
}
