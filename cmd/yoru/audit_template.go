package main

const auditTemplateSnippet = `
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
		t, f, err := audit.OpenFile(path, corr)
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
