package interpreter

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
)

func (interp *Interpreter) CollectImportASTs(entry *parser.Program) ([]*parser.Program, error) {
	c := &astCollector{
		fileReader: interp.fileReader,
		baseDir:    interp.baseDir,
		seen:       map[string]bool{},
	}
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

	if c.seen[resolvedPath] {
		return nil
	}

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

	return c.collect(prog, filepath.Dir(resolvedPath))
}

func (c *astCollector) collectDirectory(dirPath string) error {
	files, err := c.fileReader.ListDir(dirPath)
	if err != nil {
		return fmt.Errorf("cannot read directory: %s", dirPath)
	}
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
