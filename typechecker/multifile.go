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
		c.reportUnknownRunTargets()
		result.Errors = append(result.Errors, c.errors...)
		result.Warnings = append(result.Warnings, c.warnings...)
	}
	return result
}

func (c *Checker) inheritPrelude(prelude *Checker, allowShadow bool) {
	for name, t := range prelude.globalTypes {
		c.globalTypes[name] = t
	}
	if allowShadow {
		for name := range prelude.globalTypes {
			if !prelude.builtinObjects[name] {
				c.preludeOwned[name] = true
			}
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
	for name, d := range prelude.objectDecls {
		c.objectDecls[name] = d
	}
	for name := range prelude.runTargets {
		c.runTargets[name] = true
	}
	for name, d := range prelude.effectDecls {
		c.effectDecls[name] = d
	}
	for name := range prelude.messages {
		c.messages[name] = true
	}
	for name, d := range prelude.enumDecls {
		c.enumDecls[name] = d
	}
	for name, d := range prelude.protocols {
		c.protocols[name] = d
	}
	for target, methods := range prelude.implMethods {
		if c.implMethods[target] == nil {
			c.implMethods[target] = make(map[string]*parser.FnDecl)
		}
		for name, m := range methods {
			c.implMethods[target][name] = m
		}
	}
}
