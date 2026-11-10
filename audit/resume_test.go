package audit

import "testing"

func TestResumeContinuesChainAcrossProcesses(t *testing.T) {
	first := New("run-1")
	a := first.Append(Entry{Tool: "census", Decision: Allowed})
	b := first.Append(Entry{Tool: "mark", Decision: Allowed})

	// A new process loads what was persisted and keeps going.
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
	// Adopted entries keep their original hashes byte for byte.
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
