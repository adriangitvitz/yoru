package typechecker

import (
	"github.com/adriangitvitz/yoru/parser"
)

// CheckMultiFile typechecks a multi-file program (close-governance-
// bypasses, design D2): each file is checked against a PRELUDE of the
// exported declarations from all other files, so cross-file references
// resolve while same-named private helpers in different files don't
// falsely collide.
//
// Limitation (documented in docs/book/src/governance.md): calls through
// import aliases (B.foo) are runtime-checked, not statically
// effect-checked — the prelude carries unqualified exported names only.
//
// programs[0] is the entry; the rest are its transitive imports (as
// produced by interpreter.CollectImportASTs).
func CheckMultiFile(programs []*parser.Program) *CheckResult {
	// Pass 0: build the prelude — exported declarations from every file.
	// A file's exports are the decls under an `export { ... }` block or
	// `export fn ...`; when a file has no explicit exports, all its
	// top-level declarations are exported (matching interpreter
	// bindModule's semantics).
	prelude := NewChecker()
	for _, prog := range programs {
		prelude.collectDeclarations(prog)
	}

	// Pass 1: check each file against the shared prelude.
	result := &CheckResult{}
	for _, prog := range programs {
		c := NewChecker()
		// Seed this file's scope with the prelude's global types/fns so
		// cross-file references resolve. The file's own collectDeclarations
		// then overlays (or re-declares) its own names — a re-declaration
		// of a name that exists only in the prelude is the file seeing its
		// OWN declaration echoed back, not a collision, so duplicates are
		// silently accepted here (cross-file true collisions remain legal:
		// separate modules).
		c.inheritPrelude(prelude, true)
		c.collectDeclarations(prog)
		c.checkBodies(prog)
		result.Errors = append(result.Errors, c.errors...)
		result.Warnings = append(result.Warnings, c.warnings...)
	}
	return result
}

// inheritPrelude copies another checker's collected global state into c
// as a starting scope. With allowShadow=true, names the file re-declares
// simply overwrite the prelude entry instead of colliding.
func (c *Checker) inheritPrelude(prelude *Checker, allowShadow bool) {
	for name, t := range prelude.globalTypes {
		c.globalTypes[name] = t
	}
	if allowShadow {
		// Names owned by the prelude may be re-declared by the file (it is
		// seeing its own declaration echoed back through the shared
		// prelude) without triggering "already declared".
		for name := range prelude.globalTypes {
			c.preludeOwned[name] = true
		}
	}
	for name, fn := range prelude.globalFns {
		c.globalFns[name] = fn
	}
	for name, a := range prelude.globalActors {
		c.globalActors[name] = a
	}
	for name, td := range prelude.globalTools {
		c.globalTools[name] = td
	}
	for name, cd := range prelude.globalCapabilities {
		c.globalCapabilities[name] = cd
	}
	for name, fx := range prelude.knownFnEffects {
		c.knownFnEffects[name] = fx
	}
}
