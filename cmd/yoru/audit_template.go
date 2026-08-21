package main

// auditTemplateSnippet is rendered into all three build templates
// (mcp/http/cli) so built binaries honor YORU_AUDIT / YORU_AUDIT_FILE
// with the same semantics as `yoru run` (close-governance-bypasses,
// design D5). Shared as one constant to prevent triple-copy drift.
// `{{.Target}}` is the default correlation id when YORU_AUDIT is a bare
// flag ("1"/"true").
//
// The snippet declares a helper, `setupAuditTrail(interp, defaultCorr)
// *audit.Trail`, that the template main() calls after interpreter
// construction. It returns nil when YORU_AUDIT is unset (trail off).
// When YORU_AUDIT_FILE is set the trail streams JSONL with fsync; the
// caller must defer the returned closer. Otherwise a stderr summary
// prints via finishAuditTrail at exit.
const auditTemplateSnippet = `
// setupAuditTrail wires the governance audit trail from the environment,
// mirroring cmd/yoru/run.go. Returns the trail (nil when disabled) and a
// cleanup func the caller must defer.
func setupAuditTrail(interp *interpreter.Interpreter, defaultCorr string) (*audit.Trail, func()) {
	v := os.Getenv("YORU_AUDIT")
	if v == "" {
		return nil, func() {}
	}
	corr := v
	if corr == "1" || corr == "true" {
		corr = defaultCorr
	}
	trail := audit.New(corr)
	if path := os.Getenv("YORU_AUDIT_FILE"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "YORU_AUDIT_FILE: %s\n", err)
			os.Exit(1)
		}
		trail.WithSink(f)
		return trail, func() {
			_ = f.Sync()
			_ = f.Close()
		}
	}
	return trail, func() { finishAuditTrail(trail) }
}

// finishAuditTrail prints the exit-time stderr summary (chain status).
func finishAuditTrail(trail *audit.Trail) {
	if trail == nil || trail.Len() == 0 {
		return
	}
	status := "intact"
	if !trail.Verify() {
		status = "BROKEN"
	}
	fmt.Fprintf(os.Stderr, "=== governance audit trail (%d entries, chain %s) ===\n", trail.Len(), status)
}
`
