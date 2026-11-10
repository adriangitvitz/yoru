package interpreter

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/journal"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type journalStubs struct{ gets, posts int }

func journalInterp(t *testing.T, j *journal.Journal, replay []journal.Entry) (*Interpreter, *journalStubs) {
	t.Helper()
	counts := &journalStubs{}
	interp := NewInterpreter()
	interp.InstallProvider(&stubEffect{name: "HTTP", methods: map[string]func([]Value) Value{
		"get":  func(args []Value) Value { counts.gets++; return &StringVal{V: "page for " + args[0].Inspect()} },
		"post": func([]Value) Value { counts.posts++; return MakeOkResult(&StringVal{V: "202"}) },
	}})
	interp.SetJournal(j, replay)
	return interp, counts
}

const postThrice = `
HTTP.post("x", "one")
HTTP.post("x", "two")
HTTP.post("x", "three")
`

func TestJournal_RecordsEffectResultsWithArgumentHashes(t *testing.T) {
	j := journal.New()
	interp, _ := journalInterp(t, j, nil)

	evalIn(t, interp, `HTTP.get("https://a.example")`)

	entries := j.Entries()
	require.Len(t, entries, 1)
	assert.Equal(t, "main#1", entries[0].Key)
	assert.Equal(t, "effect", entries[0].Kind)
	assert.Equal(t, "HTTP", entries[0].NS)
	assert.Equal(t, "get", entries[0].Method)
	assert.Len(t, entries[0].ArgsSHA, 64)
	restored, err := RestoreValue(entries[0].Result)
	require.NoError(t, err)
	assert.Equal(t, "page for https://a.example", restored.Inspect(), "the provider's raw result is recorded; labels are re-derived on replay")
}

func TestJournal_ReplayServesRecordedResultsWithoutCallingProviders(t *testing.T) {
	first := journal.New()
	interp1, c1 := journalInterp(t, first, nil)
	out1 := evalIn(t, interp1, `HTTP.get("https://a.example")`)
	require.Equal(t, 1, c1.gets)

	interp2, c2 := journalInterp(t, journal.Resume(first.Entries()), first.Entries())
	out2 := evalIn(t, interp2, `HTTP.get("https://a.example")`)

	assert.Equal(t, 0, c2.gets)
	assert.Equal(t, out1.Inspect(), out2.Inspect())
	assert.Equal(t, LabelUntrusted, labelsOf(out2))
}

func TestJournal_ResumeRunsOnlyWhatTheJournalDoesNotHold(t *testing.T) {
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	evalIn(t, interp1, postThrice)
	crashedAfterTwo := first.Entries()[:2]

	resumed := journal.Resume(crashedAfterTwo)
	interp2, c2 := journalInterp(t, resumed, crashedAfterTwo)
	evalIn(t, interp2, postThrice)

	assert.Equal(t, 1, c2.posts, "only the third post reaches the provider")
	assert.Len(t, resumed.Entries(), 3, "resume keeps appending to the same chain")
	assert.Equal(t, -1, journal.Verify(resumed.Entries()))
}

func TestJournal_DivergenceFailsLoudly(t *testing.T) {
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	evalIn(t, interp1, `HTTP.get("u")`)

	interp2, _ := journalInterp(t, journal.Resume(first.Entries()), first.Entries())
	assert.PanicsWithValue(t, "runtime error: replay_divergence at main#1: journal has HTTP.get, program asked for HTTP.post", func() {
		_, _ = interp2.EvalSourceRaw(`HTTP.post("u", "b")`)
	})
}

func TestJournal_ArgumentDivergenceFailsLoudly(t *testing.T) {
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	evalIn(t, interp1, `HTTP.get("a")`)

	interp2, _ := journalInterp(t, journal.Resume(first.Entries()), first.Entries())
	assert.PanicsWithValue(t, "runtime error: replay_divergence at main#1: arguments of HTTP.get differ from the journal", func() {
		_, _ = interp2.EvalSourceRaw(`HTTP.get("b")`)
	})
}

func TestJournal_TokenResultStopsTheRunWithoutBeingWritten(t *testing.T) {
	j := journal.New()
	interp, _ := journalInterp(t, j, nil)
	interp.InstallProvider(&stubEffect{name: "Cred", methods: map[string]func([]Value) Value{
		"identity_token": func([]Value) Value { return &TokenVal{V: "eyJ-secret"} },
	}})

	assert.PanicsWithValue(t, "runtime error: journal: cannot record a Token or Secret result", func() {
		_, _ = interp.EvalSourceRaw(`Cred.identity_token("aud")`)
	})
	assert.Empty(t, j.Entries())
}

func TestJournal_CallbackMethodsAreReExecutedAndTheirInnerEffectsReplayed(t *testing.T) {
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	execs1 := 0
	interp1.InstallProvider(&callbackDB{interp: interp1, execs: &execs1})
	evalIn(t, interp1, `DB.transaction(fn(tx) { tx.exec("insert") })`)
	require.Equal(t, 1, execs1)

	interp2, _ := journalInterp(t, journal.Resume(first.Entries()), first.Entries())
	execs2 := 0
	interp2.InstallProvider(&callbackDB{interp: interp2, execs: &execs2})
	evalIn(t, interp2, `DB.transaction(fn(tx) { tx.exec("insert") })`)

	assert.Equal(t, 0, execs2, "the inner exec is served from the journal")
	require.Len(t, first.Entries(), 1)
	assert.Equal(t, "exec", first.Entries()[0].Method)
}

func TestJournal_GovernanceIsReEvaluatedDuringReplay(t *testing.T) {
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	interp1.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{governedTool("Send", "HTTP")}})
	evalIn(t, interp1, sendTool+`Send.run(body: "page for u")`)

	interp2, c2 := journalInterp(t, journal.Resume(first.Entries()), first.Entries())
	interp2.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{governedTool("Send", "HTTP")}})
	interp2.Env().Set("fetched", untrustedStr("page for u"))
	got := evalIn(t, interp2, sendTool+`Send.run(body: fetched)`)

	requireFlowDenied(t, got, "flow denied: untrusted value reached HTTP.post (egress) in tool 'Send'")
	assert.Equal(t, 0, c2.posts)
}

func TestJournal_AgentLLMCompletionsAreRecordedAndReplayed(t *testing.T) {
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	interp1.SetLLMClient(agent.NewMockClient(toolUse("c1", "Ping", `{"n":1}`), finalText("pong seen")))
	src := budgetTools + `
agent Helper {
  model: "m"
  system: "s"
  tools: [Ping]
}
let h = spawn Helper()
h.chat("go")
`
	out1 := evalIn(t, interp1, src)

	kinds := map[string]int{}
	for _, e := range first.Entries() {
		kinds[e.Kind]++
		assert.Contains(t, e.Key, "main/agent:Helper#1#")
	}
	assert.Equal(t, 2, kinds["llm"])

	interp2, _ := journalInterp(t, journal.Resume(first.Entries()), first.Entries())
	interp2.SetLLMClient(agent.NewMockClient())
	out2 := evalIn(t, interp2, src)

	assert.Equal(t, out1.Inspect(), out2.Inspect(), "no live LLM call was needed")
}

func TestJournal_ApprovalsAreReplayedNotReAsked(t *testing.T) {
	src := budgetTools + `
agent Helper {
  model: "m"
  system: "s"
  tools: [Ping]
  config {
    approval {
      on_tools: [Ping]
      channel: .program
    }
  }
}
let h = spawn Helper()
h.chat("go")
`
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	interp1.SetLLMClient(agent.NewMockClient(toolUse("c1", "Ping", `{"n":1}`), finalText("done")))
	evalIn(t, interp1, `set_approval_handler(fn(req) => "approve")`)
	evalIn(t, interp1, src)

	interp2, _ := journalInterp(t, journal.Resume(first.Entries()), first.Entries())
	interp2.SetLLMClient(agent.NewMockClient())
	trail := audit.New("replay")
	interp2.SetAuditTrail(trail)
	evalIn(t, interp2, `set_approval_handler(fn(req) => "deny")`)
	evalIn(t, interp2, src)

	var approved bool
	for _, e := range trail.Entries() {
		if e.Tool == "Ping" && e.Approval == "approved" {
			approved = true
			assert.True(t, e.Replayed)
		}
	}
	assert.True(t, approved, "the recorded approval was served, the deny-all handler was not consulted; got %+v", trail.Entries())
}

func TestJournal_KeysAreStableAcrossRuns(t *testing.T) {
	src := `
agent A {
  model: "m"
  system: "s"
}
agent B {
  model: "m"
  system: "s"
}
let a = spawn A()
let b = spawn B()
a.chat("x")
b.chat("y")
`
	keys := func() []string {
		j := journal.New()
		interp, _ := journalInterp(t, j, nil)
		interp.SetLLMClient(agent.NewMockClient(finalText("1"), finalText("2")))
		evalIn(t, interp, src)
		var out []string
		for _, e := range j.Entries() {
			out = append(out, e.Key)
		}
		return out
	}

	first, second := keys(), keys()
	assert.Equal(t, []string{"main/agent:A#1#1", "main/agent:B#1#1"}, first)
	assert.Equal(t, first, second)
}

func TestJournal_TrailEntriesWrittenDuringReplayAreMarked(t *testing.T) {
	first := journal.New()
	interp1, _ := journalInterp(t, first, nil)
	interp1.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{governedTool("Send", "HTTP")}})
	evalIn(t, interp1, sendTool+"Send.run(body: \"a\")\nSend.run(body: \"b\")")

	interp2, _ := journalInterp(t, journal.Resume(first.Entries()[:1]), first.Entries()[:1])
	interp2.BindManifest(&manifest.Manifest{Constructs: []manifest.Construct{governedTool("Send", "HTTP")}})
	trail := audit.New("replay")
	interp2.SetAuditTrail(trail)
	evalIn(t, interp2, sendTool+"Send.run(body: \"a\")\nSend.run(body: \"b\")")

	entries := trail.Entries()
	require.Len(t, entries, 2)
	assert.True(t, entries[0].Replayed, "the first call is inside the journaled region")
	assert.False(t, entries[1].Replayed, "the second call runs live after the journal is exhausted")
}

func TestJournalFromEnv_RecordThenReplayServesTheSameValue(t *testing.T) {
	path := t.TempDir() + "/run.journal"
	t.Setenv("YORU_JOURNAL", path)
	interp1, c1 := journalInterp(t, journal.New(), nil)
	interp1.journal = nil
	closeJ, err := interp1.JournalFromEnv()
	require.NoError(t, err)
	evalIn(t, interp1, `HTTP.get("u")`)
	closeJ()
	require.Equal(t, 1, c1.gets)

	t.Setenv("YORU_JOURNAL", "")
	t.Setenv("YORU_REPLAY", path)
	interp2, c2 := journalInterp(t, journal.New(), nil)
	interp2.journal = nil
	closeJ, err = interp2.JournalFromEnv()
	require.NoError(t, err)
	evalIn(t, interp2, "HTTP.get(\"u\")\nHTTP.get(\"v\")")
	closeJ()

	assert.Equal(t, 1, c2.gets, "the first call is replayed, the second runs live")
	loaded, err := journal.Load(path)
	require.NoError(t, err)
	assert.Len(t, loaded, 2, "resume appends to the same file")
	assert.Equal(t, -1, journal.Verify(loaded))
}

func TestJournalFromEnv_Errors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		journal, replay, want string
	}{
		{dir + "/a", dir + "/b", "set YORU_JOURNAL or YORU_REPLAY, not both"},
		{"", dir + "/missing", "YORU_REPLAY: open " + dir + "/missing: no such file or directory"},
	}
	for _, c := range cases {
		t.Setenv("YORU_JOURNAL", c.journal)
		t.Setenv("YORU_REPLAY", c.replay)
		_, err := NewInterpreter().JournalFromEnv()
		require.Error(t, err)
		assert.Equal(t, c.want, err.Error())
	}
}

func TestJournalFromEnv_BrokenReplayJournalIsRefused(t *testing.T) {
	path := t.TempDir() + "/run.journal"
	j := journal.New()
	j.Append(journal.Entry{Key: "main#1", Kind: "effect", NS: "HTTP", Method: "get", Result: []byte(`{"t":"String","val":"x"}`)})
	e := j.Entries()[0]
	e.Result = []byte(`{"t":"String","val":"tampered"}`)
	raw, _ := json.Marshal(e)
	require.NoError(t, os.WriteFile(path, append(raw, '\n'), 0o644))
	t.Setenv("YORU_JOURNAL", "")
	t.Setenv("YORU_REPLAY", path)

	_, err := NewInterpreter().JournalFromEnv()

	require.Error(t, err)
	assert.Equal(t, "YORU_REPLAY: journal is broken at entry 0", err.Error())
}
