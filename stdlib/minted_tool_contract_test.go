package stdlib

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/typechecker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mintedReadFile = `tool ReadFile {
  description: "Read a text file"
  input { path: String, }
  output: String
  effect: [FS]
  fn run(self, i: ReadFile.Input) -> String {
    match FS.read(i.path) {
      Err(e) => "error: " + e.kind,
      text => text
    }
  }
}`

const mintingHost = `
tool DefineTool {
  description: "Register a new Yoru tool"
  input { source: String }
  output: [String]
  fn run(self, i: DefineTool.Input) -> [String] { define_tool(i.source) }
}

agent Minter {
  model: "test"
  system: "mint what you need"
  tools: [DefineTool]
  config { max_turns: 3 }
}

let a = spawn Minter()
a.chat("read the files")
`

func toolResults(req agent.CompletionRequest) map[string]string {
	out := map[string]string{}
	for _, msg := range req.Messages {
		for _, block := range msg.Content {
			if block.Type == "tool_result" {
				out[block.ToolResultID] = block.Content
			}
		}
	}
	return out
}

func TestMintedTool_WithContractAbidingBody_PassesTheChecker(t *testing.T) {
	res := typechecker.CheckSource(mintedReadFile)
	assert.Empty(t, res.Errors)
}

func TestMintedTool_WithFSEffect_RunsInTheSameTurnAndHandlesErr(t *testing.T) {
	dir := t.TempDir()
	present := filepath.Join(dir, "note.txt")
	require.NoError(t, os.WriteFile(present, []byte("pumpkin"), 0o600))
	missing := filepath.Join(dir, "absent.txt")

	source, err := json.Marshal(map[string]string{"source": mintedReadFile})
	require.NoError(t, err)
	readArgs := func(p string) string {
		b, err := json.Marshal(map[string]string{"path": p})
		require.NoError(t, err)
		return string(b)
	}
	client := agent.NewMockClient(
		agent.CompletionResponse{
			Content: []agent.ContentBlock{
				{Type: "tool_use", ToolUseID: "mint", ToolName: "DefineTool", Input: string(source)},
				{Type: "tool_use", ToolUseID: "hit", ToolName: "ReadFile", Input: readArgs(present)},
				{Type: "tool_use", ToolUseID: "miss", ToolName: "ReadFile", Input: readArgs(missing)},
			},
			StopReason: "tool_use",
		},
		agent.CompletionResponse{
			Content:    []agent.ContentBlock{{Type: "text", Text: "the word is pumpkin"}},
			StopReason: "end_turn",
		},
	)

	interp := interpreter.NewInterpreter()
	interp.SetLLMClient(client)
	InstallAll(interp, io.Discard)
	interp.BindManifest(&manifest.Manifest{})
	res, err := interp.EvalSourceRaw(mintingHost)
	require.NoError(t, err)

	reply, ok := res.LastValue.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result, got %T", res.LastValue)
	require.Equal(t, "Ok", reply.Variant)

	require.Len(t, client.Requests, 2)
	results := toolResults(client.Requests[1])
	assert.Contains(t, results["mint"], "ReadFile")
	assert.Equal(t, "pumpkin", results["hit"])
	assert.Equal(t, "error: fs_not_found", results["miss"])
}

func mintingTemplate(t *testing.T, example string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "examples", "showcase", example))
	require.NoError(t, err)
	re := regexp.MustCompile(`copy this shape EXACTLY:\\n\\n(.*?)\\n\\nRules:`)
	m := re.FindStringSubmatch(string(src))
	require.NotNil(t, m, "%s has no tool template in its system prompt", example)
	return strings.NewReplacer(`\n`, "\n", `\"`, `"`).Replace(m[1])
}

func TestMintingPromptTemplates_PassTheChecker(t *testing.T) {
	for _, example := range []string{"self_minting_agent.yr", "research_pipeline.yr"} {
		t.Run(example, func(t *testing.T) {
			template := mintingTemplate(t, example)
			assert.Empty(t, typechecker.CheckSource(template).Errors)
			run := regexp.MustCompile(`(?s)fn run\(self, i: \w+\.Input\) -> (\w+) \{\n(.*)\n    \}\n  \}\s*$`).FindStringSubmatch(template)
			require.NotNil(t, run, "template has no run body: %s", template)
			asFn := "object In { field: String }\nfn run(i: In) -> " + run[1] + " effect [FS] {\n" + run[2] + "\n}"
			assert.Empty(t, typechecker.CheckSource(asFn).Errors, "the template's run body must keep the built-in contracts")
		})
	}
}

func TestMintingPromptTemplates_NameOnlyRealOperations(t *testing.T) {
	op := regexp.MustCompile(`\b(FS|Path|Crypto|HTTP|Fuzzy|Diff)\.([a-z_0-9]+)\b`)
	for _, example := range []string{"self_minting_agent.yr", "research_pipeline.yr"} {
		src, err := os.ReadFile(filepath.Join("..", "examples", "showcase", example))
		require.NoError(t, err)
		for _, m := range op.FindAllStringSubmatch(string(src), -1) {
			_, known := typechecker.BuiltinReturnContract(m[1], m[2])
			assert.True(t, known, "%s names %s.%s, which does not exist", example, m[1], m[2])
		}
	}
}
