package typechecker

import (
	"github.com/adriangitvitz/yoru/parser"
)

func CheckMultiFile(programs []*parser.Program) *CheckResult {
	prelude := NewChecker()
	for _, prog := range programs {
		prelude.collectDeclarations(prog)
	}

	result := &CheckResult{}
	for _, prog := range programs {
		c := NewChecker()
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
