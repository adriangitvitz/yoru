package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/adriangitvitz/yoru/audit"
)

// auditCmd implements `yoru audit verify|show <file>` — read-only inspection
// of a persisted governance trail (JSONL or legacy JSON-array format).
func auditCmd(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: yoru audit <verify|show> <trail-file>")
		return 1
	}
	sub, path := args[0], args[1]

	switch sub {
	case "verify":
		return auditVerifyCmd(path)
	case "show":
		return auditShowCmd(path)
	default:
		fmt.Fprintf(os.Stderr, "unknown audit subcommand: %s\n", sub)
		fmt.Fprintln(os.Stderr, "usage: yoru audit <verify|show> <trail-file>")
		return 1
	}
}

func auditVerifyCmd(path string) int {
	broken, err := audit.VerifyFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "audit verify: %s\n", err)
		if os.IsNotExist(errors.Unwrap(err)) || os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "hint: the trail is written only when the run sets YORU_AUDIT and YORU_AUDIT_FILE — see docs/book/src/agents/debugging.md\n")
		}
		return 1
	}
	entries, loadErr := audit.LoadTrailFile(path)
	if loadErr != nil {
		fmt.Fprintf(os.Stderr, "audit verify: %s\n", loadErr)
		return 1
	}
	if broken >= 0 {
		fmt.Fprintf(os.Stderr, "audit trail %s: BROKEN at seq %d (%d entries scanned)\n", path, broken, len(entries))
		return 1
	}
	fmt.Fprintf(os.Stderr, "audit trail %s: %d entries, chain intact\n", path, len(entries))
	return 0
}

func auditShowCmd(path string) int {
	entries, err := audit.LoadTrailFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "audit show: %s\n", err)
		return 1
	}
	for _, e := range entries {
		line := fmt.Sprintf("seq=%d ts=%s tool=%s decision=%s", e.Seq, e.TS, e.Tool, e.Decision)
		if e.Approval != "" {
			line += fmt.Sprintf(" approval=%s", e.Approval)
		}
		if e.DeniedCap != "" {
			line += fmt.Sprintf(" denied_capability=%s", e.DeniedCap)
		}
		if len(e.ArgLabels) > 0 {
			line += " arg_labels=" + strings.Join(e.ArgLabels, ",")
		}
		if e.DeniedFlow != "" {
			line += fmt.Sprintf(" denied_flow=%q", e.DeniedFlow)
		}
		if e.Endorsement != nil {
			line += fmt.Sprintf(" endorsed=%s reason=%q", e.Endorsement.Label, e.Endorsement.Reason)
		}
		if e.Context.Agent != "" {
			line += fmt.Sprintf(" agent=%s", e.Context.Agent)
		}
		fmt.Fprintln(os.Stdout, line)
	}
	return 0
}
