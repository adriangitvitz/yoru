package audit

import (
	"os"
	"strings"
	"testing"
)

func TestResumeContinuesChainAcrossProcesses(t *testing.T) {
	first := New("run-1")
	a := first.Append(Entry{Tool: "census", Decision: Allowed})
	b := first.Append(Entry{Tool: "mark", Decision: Allowed})

	second, ok := Resume("run-2", first.Entries())
	if !ok {
		t.Fatal("adopted chain should verify")
	}
	c := second.Append(Entry{Tool: "mark", Decision: Denied})

	if c.Seq != 2 {
		t.Fatalf("seq should continue: got %d, want 2", c.Seq)
	}
	if c.PrevHash != b.Hash {
		t.Fatalf("prev_hash should link to the last adopted entry")
	}
	if !second.Verify() {
		t.Fatal("resumed trail must verify end to end")
	}
	if second.Entries()[0].Hash != a.Hash {
		t.Fatal("resume must not recompute adopted hashes")
	}
}

func TestResumeReportsBrokenPriorChain(t *testing.T) {
	tr := New("run-1")
	tr.Append(Entry{Tool: "census", Decision: Allowed})
	tr.Append(Entry{Tool: "mark", Decision: Allowed})
	tampered := tr.Entries()
	tampered[0].Tool = "rewritten-after-the-fact"

	if _, ok := Resume("run-2", tampered); ok {
		t.Fatal("tampered prior chain must be reported as broken")
	}
}

func TestResumeEmptyIsFreshTrail(t *testing.T) {
	tr, ok := Resume("run-1", nil)
	if !ok || tr.Len() != 0 {
		t.Fatal("empty resume should be a valid fresh trail")
	}
	if e := tr.Append(Entry{Tool: "x", Decision: Allowed}); e.Seq != 0 || e.PrevHash != "" {
		t.Fatal("first entry of a fresh resumed trail must be seq 0 with no prev")
	}
}

func TestOpenFileContinuesAPersistedChain(t *testing.T) {
	path := t.TempDir() + "/trail.jsonl"
	first, f1, err := OpenFile(path, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	first.AppendAndFlush(Entry{Tool: "census", Decision: Allowed})
	f1.Close()
	second, f2, err := OpenFile(path, "run-2")
	if err != nil {
		t.Fatal(err)
	}
	if e := second.AppendAndFlush(Entry{Tool: "mark", Decision: Denied}); e.Seq != 1 {
		t.Fatalf("seq = %d, want 1", e.Seq)
	}
	f2.Close()
	all, err := LoadTrailFile(path)
	if err != nil || len(all) != 2 || VerifyEntries(all) != -1 {
		t.Fatalf("two runs must leave one intact chain of 2: %v %d", err, len(all))
	}
	if all[0].CorrelationID != "run-1" || all[1].CorrelationID != "run-2" {
		t.Fatal("each run keeps its own correlation id")
	}
}

func TestOpenFileRefusesABrokenChainAndWritesNothing(t *testing.T) {
	path := t.TempDir() + "/trail.jsonl"
	tr, f, _ := OpenFile(path, "run-1")
	tr.AppendAndFlush(Entry{Tool: "census", Decision: Allowed})
	tr.AppendAndFlush(Entry{Tool: "mark", Decision: Allowed})
	f.Close()
	data, _ := os.ReadFile(path)
	tampered := strings.Replace(string(data), `"census"`, `"rewritten"`, 1)
	os.WriteFile(path, []byte(tampered), 0o644)
	if _, _, err := OpenFile(path, "run-2"); err == nil || !strings.Contains(err.Error(), "broken at seq 0") {
		t.Fatalf("want refusal at seq 0, got %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != tampered {
		t.Fatal("a refused open must not write")
	}
}

func TestOpenFileRefusesALegacyArrayFile(t *testing.T) {
	path := t.TempDir() + "/trail.json"
	os.WriteFile(path, []byte(`[{"seq":0}]`), 0o644)
	if _, _, err := OpenFile(path, "x"); err == nil || !strings.Contains(err.Error(), "legacy") {
		t.Fatalf("want legacy refusal, got %v", err)
	}
}
