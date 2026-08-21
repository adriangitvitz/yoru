package interpreter

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
)

// CollectImportASTs performs a PARSE-ONLY walk of a program's transitive
// import graph (close-governance-bypasses, design D1). It resolves paths
// exactly as eval-time ProcessImports does — same relative resolution,
// .yr appending, directory expansion, cycle detection — but never
// evaluates anything. The returned slice contains the entry program
// followed by every transitively imported program, deduplicated by
// resolved path.
//
// This is the gate for multi-file typechecking and pre-eval manifest
// binding: both need the full declaration surface before anything runs.
func (interp *Interpreter) CollectImportASTs(entry *parser.Program) ([]*parser.Program, error) {
	c := &astCollector{
		fileReader: interp.fileReader,
		baseDir:    interp.baseDir,
		seen:       map[string]bool{},
	}
	// The entry program is always part of the collected surface.
	c.programs = append(c.programs, entry)
	if err := c.collect(entry, interp.baseDir); err != nil {
		return nil, err
	}
	return c.programs, nil
}

type astCollector struct {
	fileReader FileReader
	baseDir    string
	seen       map[string]bool
	programs   []*parser.Program
}

func (c *astCollector) collect(prog *parser.Program, dir string) error {
	for _, stmt := range prog.Statements {
		imp, ok := stmt.(*parser.ImportStatement)
		if !ok {
			continue
		}
		if err := c.collectImport(imp, dir); err != nil {
			return err
		}
	}
	return nil
}

func (c *astCollector) collectImport(imp *parser.ImportStatement, callerDir string) error {
	resolvedPath := imp.Path
	if !filepath.IsAbs(resolvedPath) {
		resolvedPath = filepath.Join(callerDir, resolvedPath)
	}
	resolvedPath = filepath.Clean(resolvedPath)

	if c.fileReader.IsDir(resolvedPath) {
		return c.collectDirectory(resolvedPath)
	}

	if !strings.HasSuffix(resolvedPath, ".yr") {
		resolvedPath += ".yr"
	}

	// Dedup: an already-collected module contributes nothing new.
	if c.seen[resolvedPath] {
		return nil
	}

	// Cycle detection mirrors resolveImport's importStack semantics: a
	// file currently being collected that re-imports itself is a cycle.
	// (Dedup above handles diamond imports; this catches true cycles.)
	// Since we mark seen BEFORE recursing, a back-edge lands on seen and
	// returns here — which is exactly cycle-tolerant behavior for a
	// parse-only pass (no infinite recursion, no false error).

	src, err := c.fileReader.ReadFile(resolvedPath)
	if err != nil {
		return fmt.Errorf("import not found: %s", resolvedPath)
	}

	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return fmt.Errorf("parse error in %s: %s", resolvedPath, strings.Join(p.Errors(), "; "))
	}

	c.seen[resolvedPath] = true
	c.programs = append(c.programs, prog)

	// Recurse into the imported file's own imports, resolving relative
	// to ITS directory.
	return c.collect(prog, filepath.Dir(resolvedPath))
}

func (c *astCollector) collectDirectory(dirPath string) error {
	files, err := c.fileReader.ListDir(dirPath)
	if err != nil {
		return fmt.Errorf("cannot read directory: %s", dirPath)
	}
	// Deterministic order (ListDir order is filesystem-dependent).
	slices.Sort(files)
	for _, f := range files {
		if !strings.HasSuffix(f, ".yr") {
			continue
		}
		full := filepath.Join(dirPath, f)
		if c.seen[full] {
			continue
		}
		src, err := c.fileReader.ReadFile(full)
		if err != nil {
			return fmt.Errorf("import not found: %s", full)
		}
		l := lexer.New(src)
		p := parser.New(l)
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			return fmt.Errorf("parse error in %s: %s", full, strings.Join(p.Errors(), "; "))
		}
		c.seen[full] = true
		c.programs = append(c.programs, prog)
		if err := c.collect(prog, dirPath); err != nil {
			return err
		}
	}
	return nil
}
