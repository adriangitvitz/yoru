package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/stdlib"
	"github.com/pmezard/go-difflib/difflib"
)

func mcpCmd(args []string) int {
	update := len(args) == 3 && args[1] == "--update"
	if len(args) < 2 || args[0] != "lock" || (len(args) == 3 && !update) || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: yoru mcp lock [--update] <source.yr>")
		return 1
	}
	source := args[len(args)-1]
	data, err := os.ReadFile(source)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error reading %s: %s\n", source, err)
		return 1
	}
	p := parser.New(lexer.New(string(data)))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		fmt.Fprintf(os.Stderr, "%s: parse error: %s\n", source, p.Errors()[0])
		return 2
	}
	interp := interpreter.NewInterpreter()
	stdlib.InstallAll(interp, os.Stderr)
	current, err := interp.FetchMCPImports(prog)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n", err)
		return 2
	}

	lockPath := filepath.Join(filepath.Dir(absPath(source)), "yoru.mcp.lock")
	lock := interpreter.ReadLock(lockPath)
	for _, server := range sortedKeys(current) {
		for _, name := range sortedKeys(current[server]) {
			old, locked := lock[server][name]
			now := current[server][name]
			if !locked || old.SHA256 == now.SHA256 {
				continue
			}
			if !update {
				fmt.Fprintf(os.Stderr, "error: %s.%s changed since lock (review with yoru mcp lock --update %s)\n", server, name, source)
				return 2
			}
			printPinDiff(server+"."+name, old, now)
		}
		lock[server] = current[server]
	}

	raw, _ := json.MarshalIndent(lock, "", "  ")
	if err := os.WriteFile(lockPath, append(raw, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error writing %s: %s\n", lockPath, err)
		return 2
	}
	for _, server := range sortedKeys(current) {
		fmt.Printf("Locked %d tools from %s into %s\n", len(current[server]), server, lockPath)
	}
	return 0
}

func printPinDiff(name string, old, now interpreter.LockedTool) {
	if old.Description == now.Description {
		fmt.Printf("%s: input schema changed\n", name)
		return
	}
	diff, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(old.Description + "\n"),
		B:        difflib.SplitLines(now.Description + "\n"),
		FromFile: name + " (locked)",
		ToFile:   name + " (server)",
		Context:  2,
	})
	fmt.Print(diff)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
