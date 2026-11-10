package main

import (
	"fmt"
	"os"

	"github.com/adriangitvitz/yoru/journal"
)

func journalCmd(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: yoru journal <verify|show> <journal-file>")
		return 1
	}
	entries, err := journal.Load(args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "journal %s: %s\n", args[0], err)
		return 1
	}
	switch args[0] {
	case "verify":
		if broken := journal.Verify(entries); broken != -1 {
			fmt.Printf("journal %s: chain BROKEN at entry %d\n", args[1], broken)
			return 1
		}
		fmt.Printf("journal %s: %d entries, chain intact\n", args[1], len(entries))
		return 0
	case "show":
		for _, e := range entries {
			line := fmt.Sprintf("seq=%d key=%s %s", e.Seq, e.Key, e.Kind)
			if e.NS != "" {
				line += " " + e.NS + "." + e.Method
			}
			fmt.Println(line)
		}
		return 0
	}
	fmt.Fprintf(os.Stderr, "unknown journal subcommand: %s\n", args[0])
	return 1
}
