package manifest

import (
	"sort"

	"github.com/adriangitvitz/yoru/parser"
)

func FromPrograms(programs []*parser.Program) *Manifest {
	m := &Manifest{SchemaVersion: SchemaVersion}
	seen := map[string]bool{}
	addConstruct := func(c Construct) {
		key := c.Kind + ":" + c.Name
		if seen[key] {
			return
		}
		seen[key] = true
		c.Effects = sortedCopy(c.Effects)
		c.Capabilities = sortedCopy(c.Capabilities)
		m.Constructs = append(m.Constructs, c)
	}
	for _, prog := range programs {
		for _, stmt := range prog.Statements {
			switch s := stmt.(type) {
			case *parser.ToolDecl:
				addConstruct(Construct{Kind: "tool", Name: s.Name, Effects: s.Effects, Capabilities: s.Capabilities, Ungoverned: s.UngovernedReason})
			case *parser.AgentDecl:
				addConstruct(Construct{Kind: "agent", Name: s.Name, Effects: s.Effects, Capabilities: s.Capabilities})
			case *parser.MCPImportDecl:
				for _, t := range s.Tools {
					addConstruct(Construct{Kind: "tool", Name: s.Name + "." + t.Name, Effects: t.Effects})
				}
			case *parser.PipelineDecl:
				addConstruct(Construct{Kind: "pipeline", Name: s.Name, Effects: s.Effects})
			case *parser.ServiceDecl:
				addConstruct(Construct{Kind: "service", Name: s.Name, Effects: s.Effects})
			case *parser.CapabilityDecl:
				key := "capability:" + s.Name
				if seen[key] {
					continue
				}
				seen[key] = true
				m.Capabilities = append(m.Capabilities, Grant{
					Name: s.Name, Effects: sortedCopy(s.Effects), AllowFlow: sortedCopy(s.AllowFlow),
				})
			}
		}
	}
	sort.Slice(m.Constructs, func(i, j int) bool {
		if m.Constructs[i].Kind != m.Constructs[j].Kind {
			return m.Constructs[i].Kind < m.Constructs[j].Kind
		}
		return m.Constructs[i].Name < m.Constructs[j].Name
	})
	sort.Slice(m.Capabilities, func(i, j int) bool {
		return m.Capabilities[i].Name < m.Capabilities[j].Name
	})
	return m
}
