package interpreter

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
)

// FileReader abstracts filesystem access for testability.
type FileReader interface {
	ReadFile(path string) (string, error)
	ListDir(path string) ([]string, error)
	IsDir(path string) bool
}

// Module represents a resolved and evaluated import.
type Module struct {
	Env                *Environment
	ObjectDecls        map[string]*parser.ObjectDecl
	EnumDecls          map[string]*parser.EnumDecl
	FnDecls            map[string]*parser.FnDecl
	ActorDecls         map[string]*parser.ActorDecl
	HasExplicitExports bool
	ExportedNames      map[string]bool
}

// SetFileReader configures the filesystem backend for imports.
func (interp *Interpreter) SetFileReader(fr FileReader) {
	interp.fileReader = fr
}

// SetBaseDir sets the base directory for resolving import paths.
func (interp *Interpreter) SetBaseDir(dir string) {
	interp.baseDir = dir
}

// ProcessImports resolves all import statements in a program.
func (interp *Interpreter) ProcessImports(prog *parser.Program) error {
	for _, stmt := range prog.Statements {
		if imp, ok := stmt.(*parser.ImportStatement); ok {
			if err := interp.resolveImport(imp, interp.baseDir); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolveImport resolves a single import statement.
func (interp *Interpreter) resolveImport(stmt *parser.ImportStatement, callerDir string) error {
	// Resolve path relative to callerDir
	resolvedPath := stmt.Path
	if !filepath.IsAbs(resolvedPath) {
		resolvedPath = filepath.Join(callerDir, resolvedPath)
	}
	resolvedPath = filepath.Clean(resolvedPath)

	// Check for directory import
	if interp.fileReader.IsDir(resolvedPath) {
		return interp.resolveDirectoryImport(stmt, resolvedPath)
	}

	// Append .yr if missing
	if !strings.HasSuffix(resolvedPath, ".yr") {
		resolvedPath += ".yr"
	}

	// Check cache
	if mod, ok := interp.moduleCache[resolvedPath]; ok {
		interp.bindModule(mod, stmt)
		return nil
	}

	// Cycle detection
	if slices.Contains(interp.importStack, resolvedPath) {
		cycle := append(interp.importStack, resolvedPath)
		return fmt.Errorf("import cycle detected: %s", strings.Join(cycle, " -> "))
	}

	// Push onto import stack
	interp.importStack = append(interp.importStack, resolvedPath)
	defer func() {
		interp.importStack = interp.importStack[:len(interp.importStack)-1]
	}()

	// Read file
	src, err := interp.fileReader.ReadFile(resolvedPath)
	if err != nil {
		return fmt.Errorf("import not found: %s", resolvedPath)
	}

	// Parse
	l := lexer.New(src)
	p := parser.New(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return fmt.Errorf("parse error in %s: %s", resolvedPath, strings.Join(p.Errors(), "; "))
	}

	// Create child interpreter (shares moduleCache + fileReader)
	child := NewInterpreter()
	child.fileReader = interp.fileReader
	child.baseDir = filepath.Dir(resolvedPath)
	child.moduleCache = interp.moduleCache
	child.importStack = interp.importStack

	// Process imports in the imported file
	if err := child.ProcessImports(prog); err != nil {
		return err
	}

	// Evaluate the imported file
	child.collectDeclarations(prog)
	for _, s := range prog.Statements {
		child.evalStatement(s)
	}

	// Build module from child's env/decls
	mod := &Module{
		Env:                child.env,
		ObjectDecls:        child.objectDecls,
		EnumDecls:          child.enumDecls,
		FnDecls:            make(map[string]*parser.FnDecl),
		ActorDecls:         child.actorDecls,
		HasExplicitExports: child.hasExplicitExports,
		ExportedNames:      child.exportedNames,
	}

	// Cache
	interp.moduleCache[resolvedPath] = mod

	// Bind into parent scope
	interp.bindModule(mod, stmt)
	return nil
}

// resolveDirectoryImport loads all .yr files from a directory.
func (interp *Interpreter) resolveDirectoryImport(stmt *parser.ImportStatement, dirPath string) error {
	files, err := interp.fileReader.ListDir(dirPath)
	if err != nil {
		return fmt.Errorf("cannot read directory: %s", dirPath)
	}

	// Create a merged module
	mergedEnv := NewEnvironment()
	mergedObjectDecls := make(map[string]*parser.ObjectDecl)
	mergedEnumDecls := make(map[string]*parser.EnumDecl)
	mergedActorDecls := make(map[string]*parser.ActorDecl)

	for _, fname := range files {
		if !strings.HasSuffix(fname, ".yr") {
			continue
		}
		filePath := filepath.Join(dirPath, fname)

		// Create a temporary ImportStatement for single-file resolution
		fileStmt := &parser.ImportStatement{
			Token: stmt.Token,
			Path:  filePath,
		}

		// Resolve the file import (this handles caching, cycle detection, etc.)
		if err := interp.resolveImport(fileStmt, filepath.Dir(filePath)); err != nil {
			return err
		}

		// The file was bound flat into our env; also merge decls
		if mod, ok := interp.moduleCache[filePath]; ok {
			for name, val := range mod.Env.Exports() {
				mergedEnv.Set(name, val)
			}
			maps.Copy(mergedObjectDecls, mod.ObjectDecls)
			maps.Copy(mergedEnumDecls, mod.EnumDecls)
			maps.Copy(mergedActorDecls, mod.ActorDecls)
		}
	}

	// If aliased, create namespace
	if stmt.Alias != "" {
		fields := make(map[string]Value)
		maps.Copy(fields, mergedEnv.Exports())
		interp.env.Set(stmt.Alias, &ObjectVal{
			TypeName: "__namespace__",
			Fields:   fields,
		})
	}

	return nil
}

// bindModule binds a resolved module's exports into the current interpreter scope.
func (interp *Interpreter) bindModule(mod *Module, stmt *parser.ImportStatement) {
	var exports map[string]Value
	if mod.HasExplicitExports {
		exports = mod.Env.ExportsFiltered(mod.ExportedNames)
	} else {
		exports = mod.Env.Exports()
	}

	switch {
	case stmt.Alias != "":
		// import "./b" as B — create namespace object
		fields := make(map[string]Value)
		maps.Copy(fields, exports)
		interp.env.Set(stmt.Alias, &ObjectVal{
			TypeName: "__namespace__",
			Fields:   fields,
		})
		// Register decls with alias prefix
		for name, decl := range mod.ObjectDecls {
			if !strings.HasPrefix(name, "_") {
				interp.objectDecls[stmt.Alias+"."+name] = decl
			}
		}
		for name, decl := range mod.EnumDecls {
			if !strings.HasPrefix(name, "_") {
				interp.enumDecls[stmt.Alias+"."+name] = decl
			}
		}

	case len(stmt.Names) > 0:
		// import { a, b } from "./path" — selective
		for _, name := range stmt.Names {
			if strings.HasPrefix(name, "_") {
				continue // skip private names even if explicitly requested
			}
			if val, ok := exports[name]; ok {
				interp.env.Set(name, val)
			}
		}
		// Also copy named object/enum decls
		for _, name := range stmt.Names {
			if decl, ok := mod.ObjectDecls[name]; ok {
				interp.objectDecls[name] = decl
			}
			if decl, ok := mod.EnumDecls[name]; ok {
				interp.enumDecls[name] = decl
			}
		}

	default:
		// import "./b" — merge all exported names
		for name, val := range exports {
			interp.env.Set(name, val)
		}
		// Merge decls
		for name, decl := range mod.ObjectDecls {
			if !strings.HasPrefix(name, "_") {
				interp.objectDecls[name] = decl
			}
		}
		for name, decl := range mod.EnumDecls {
			if !strings.HasPrefix(name, "_") {
				interp.enumDecls[name] = decl
			}
		}
		for name, decl := range mod.ActorDecls {
			if !strings.HasPrefix(name, "_") {
				interp.actorDecls[name] = decl
			}
		}
	}
}
