package main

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
		t, f, err := audit.OpenFile(path, corr) // continues an existing chain; refuses a broken one
		if err != nil {
			fmt.Fprintf(os.Stderr, "YORU_AUDIT_FILE: %s\n", err)
			os.Exit(1)
		}
		trail = t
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
