package interpreter

import (
	"fmt"
	"strings"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/flow"
	"github.com/adriangitvitz/yoru/manifest"
	"github.com/adriangitvitz/yoru/parser"
)

type Label = flow.Label

const (
	LabelUntrusted = flow.Untrusted
	LabelPrivate   = flow.Private
)

func LabelsOf(v Value) Label { return labelsOf(v) }

func DeepLabel(v Value, add Label) Value { return deepLabel(v, add) }

type labelled struct{ labels Label }

func (l *labelled) Labels() Label { return l.labels }

type labelCarrier interface {
	Labels() Label
	setLabels(Label)
}

func (l *labelled) setLabels(x Label) { l.labels = x }

func withLabels(v Value, add Label) Value {
	if add == 0 {
		return v
	}
	c, ok := shallowCopy(v).(labelCarrier)
	if !ok {
		return v
	}
	c.setLabels(c.Labels() | add)
	return c.(Value)
}

func shallowCopy(v Value) Value {
	switch x := v.(type) {
	case *StringVal:
		c := *x
		return &c
	case *IntVal:
		c := *x
		return &c
	case *FloatVal:
		c := *x
		return &c
	case *BoolVal:
		c := *x
		return &c
	case *BytesVal:
		c := *x
		return &c
	case *ListVal:
		c := *x
		c.Elements = append([]Value(nil), x.Elements...)
		return &c
	case *ObjectVal:
		c := *x
		c.Fields = copyFields(x.Fields)
		return &c
	case *EnumVal:
		c := *x
		c.Fields = copyFields(x.Fields)
		return &c
	case *MapVal:
		c := *x
		c.Entries = copyFields(x.Entries)
		c.Order = append([]string(nil), x.Order...)
		return &c
	}
	return v
}

func copyFields(m map[string]Value) map[string]Value {
	if m == nil {
		return nil
	}
	out := make(map[string]Value, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func labelsOf(v Value) Label {
	return collectLabels(v, map[Value]bool{})
}

func collectLabels(v Value, seen map[Value]bool) Label {
	carrier, ok := v.(interface{ Labels() Label })
	if !ok {
		return 0
	}
	l := carrier.Labels()
	switch x := v.(type) {
	case *ListVal:
		if seen[x] {
			return l
		}
		seen[x] = true
		for _, e := range x.Elements {
			l |= collectLabels(e, seen)
		}
	case *ObjectVal:
		if seen[x] {
			return l
		}
		seen[x] = true
		for _, f := range x.Fields {
			l |= collectLabels(f, seen)
		}
	case *EnumVal:
		if seen[x] {
			return l
		}
		seen[x] = true
		for _, f := range x.Fields {
			l |= collectLabels(f, seen)
		}
	case *MapVal:
		if seen[x] {
			return l
		}
		seen[x] = true
		for _, e := range x.Entries {
			l |= collectLabels(e, seen)
		}
	}
	return l
}

func deepLabel(v Value, add Label) Value {
	if add == 0 {
		return v
	}
	return deepLabelSeen(v, add, map[Value]Value{})
}

func deepLabelSeen(v Value, add Label, seen map[Value]Value) Value {
	if done, ok := seen[v]; ok {
		return done
	}
	out := withLabels(v, add)
	seen[v] = out
	switch x := out.(type) {
	case *ListVal:
		for i, e := range x.Elements {
			x.Elements[i] = deepLabelSeen(e, add, seen)
		}
	case *ObjectVal:
		for k, f := range x.Fields {
			x.Fields[k] = deepLabelSeen(f, add, seen)
		}
	case *EnumVal:
		for k, f := range x.Fields {
			x.Fields[k] = deepLabelSeen(f, add, seen)
		}
	case *MapVal:
		for k, e := range x.Entries {
			x.Entries[k] = deepLabelSeen(e, add, seen)
		}
	}
	return out
}

func (interp *Interpreter) flowWrapMethod(ns, name string, v Value) Value {
	var b *BuiltinVal
	switch f := v.(type) {
	case *BuiltinVal:
		b = f
	case *FunctionVal:
		b = &BuiltinVal{Name: ns + "." + name, Fn: func(args []Value) (Value, error) {
			return interp.applyCallback(f, args), nil
		}}
	default:
		return v
	}
	m := flow.Lookup(ns, name)
	return &BuiltinVal{Name: b.Name, endorses: b.endorses, Fn: func(args []Value) (Value, error) {
		if denial := interp.checkSink(ns, name, m.Sink, args); denial != nil {
			return denial, nil
		}
		if interp.effectCalls != nil {
			interp.effectCalls.record(ns + "." + name)
		}
		res, err := interp.journaledEffect(ns, name, args, func() (Value, error) { return b.Fn(interp.bindCallbacks(args)) })
		if err != nil {
			return res, err
		}
		if b.endorses != 0 && !isErrResult(res) {
			interp.recordEndorsement(b.endorses, args[1].(*StringVal).V)
		}
		return markHandles(ns, deepLabel(res, m.Sources)), nil
	}}
}

func (interp *Interpreter) checkSink(ns, method string, sink flow.Sink, args []Value) Value {
	if sink == flow.None {
		return nil
	}
	frame := interp.innermostGovernedFrame()
	if frame == nil {
		return nil
	}
	var in Label
	for _, a := range args {
		in |= labelsOf(a)
	}
	in &^= frame.allowedFlows[ns]
	var refused Label
	switch {
	case in&LabelUntrusted != 0:
		refused = LabelUntrusted
	case sink == flow.Egress && in&LabelPrivate != 0:
		refused = LabelPrivate
	default:
		return nil
	}
	interp.recordFlowDenial(frame.name, ns, method, refused, labelsOf(&ListVal{Elements: args}))
	return makeErrResult("flow_denied", fmt.Sprintf("flow denied: %s value reached %s.%s (%s) in %s '%s'",
		refused.Names()[0], ns, method, sink, frame.kind, frame.name))
}

func (interp *Interpreter) innermostGovernedFrame() *constructFrame {
	for i := len(interp.constructScope) - 1; i >= 0; i-- {
		if interp.constructScope[i].allowedEffects != nil {
			return &interp.constructScope[i]
		}
	}
	return nil
}

func (interp *Interpreter) recordFlowDenial(construct, ns, method string, refused, argLabels Label) {
	if interp.auditTrail == nil {
		return
	}
	interp.appendTrail(audit.Entry{
		Tool:       construct,
		Effects:    []string{ns},
		Decision:   audit.Denied,
		ArgLabels:  argLabels.Names(),
		DeniedFlow: refused.Names()[0] + " to " + ns + "." + method,
		Context:    audit.Context{Agent: interp.agentName, GrantedCaps: append([]string(nil), interp.capabilityStack...)},
	})
}

func (interp *Interpreter) recordEndorsement(removed Label, reason string) {
	if interp.auditTrail == nil {
		return
	}
	construct := ""
	if frame := interp.innermostGovernedFrame(); frame != nil {
		construct = frame.name
	}
	interp.appendTrail(audit.Entry{
		Tool:        construct,
		Effects:     []string{"Label"},
		Decision:    audit.Allowed,
		Endorsement: &audit.Endorsement{Label: removed.Names()[0], Reason: reason},
		Context:     audit.Context{Agent: interp.agentName, GrantedCaps: append([]string(nil), interp.capabilityStack...)},
	})
}

func isErrResult(v Value) bool {
	ev, ok := v.(*EnumVal)
	return ok && ev.TypeName == "Result" && ev.Variant == "Err"
}

func markHandles(ns string, v Value) Value {
	switch x := v.(type) {
	case *ObjectVal:
		fields, changed := markHandleFields(ns, x.Fields)
		if x.HandleNamespace == "" && holdsBuiltin(x.Fields) {
			c := *x
			c.Fields = fields
			c.HandleNamespace = ns
			return &c
		}
		if changed {
			c := *x
			c.Fields = fields
			return &c
		}
	case *EnumVal:
		if fields, changed := markHandleFields(ns, x.Fields); changed {
			c := *x
			c.Fields = fields
			return &c
		}
	}
	return v
}

func markHandleFields(ns string, fields map[string]Value) (map[string]Value, bool) {
	var out map[string]Value
	for k, f := range fields {
		w := markHandles(ns, f)
		if w == f {
			continue
		}
		if out == nil {
			out = copyFields(fields)
		}
		out[k] = w
	}
	if out == nil {
		return fields, false
	}
	return out, true
}

func holdsBuiltin(fields map[string]Value) bool {
	for _, f := range fields {
		if _, ok := f.(*BuiltinVal); ok {
			return true
		}
	}
	return false
}

func (interp *Interpreter) bindCallbacks(args []Value) []Value {
	var out []Value
	for i, a := range args {
		fn, ok := a.(*FunctionVal)
		if !ok || fn.caller == interp {
			continue
		}
		if out == nil {
			out = append([]Value(nil), args...)
		}
		bound := *fn
		bound.caller = interp
		out[i] = &bound
	}
	if out == nil {
		return args
	}
	return out
}

func stripLabels(v Value, remove Label) Value {
	return stripLabelsSeen(v, remove, map[Value]Value{})
}

func stripLabelsSeen(v Value, remove Label, seen map[Value]Value) Value {
	if done, ok := seen[v]; ok {
		return done
	}
	c, ok := shallowCopy(v).(labelCarrier)
	if !ok {
		return v
	}
	c.setLabels(c.Labels() &^ remove)
	out := c.(Value)
	seen[v] = out
	switch x := out.(type) {
	case *ListVal:
		for i, e := range x.Elements {
			x.Elements[i] = stripLabelsSeen(e, remove, seen)
		}
	case *ObjectVal:
		for k, f := range x.Fields {
			x.Fields[k] = stripLabelsSeen(f, remove, seen)
		}
	case *EnumVal:
		for k, f := range x.Fields {
			x.Fields[k] = stripLabelsSeen(f, remove, seen)
		}
	case *MapVal:
		for k, e := range x.Entries {
			x.Entries[k] = stripLabelsSeen(e, remove, seen)
		}
	}
	return out
}

type labelProvider struct{}

func (labelProvider) EffectName() string { return "Label" }

func (labelProvider) Methods() map[string]Value {
	return map[string]Value{
		"endorse":    labelRemover("Label.endorse", LabelUntrusted),
		"declassify": labelRemover("Label.declassify", LabelPrivate),
	}
}

func labelRemover(name string, remove Label) *BuiltinVal {
	return &BuiltinVal{Name: name, endorses: remove, Fn: func(args []Value) (Value, error) {
		if len(args) != 2 {
			return makeErrResult("label_reason_required", name+"(value, reason) takes 2 arguments"), nil
		}
		reason, ok := args[1].(*StringVal)
		if !ok || strings.TrimSpace(reason.V) == "" {
			return makeErrResult("label_reason_required", name+" requires a non-blank String reason"), nil
		}
		return stripLabels(args[0], remove), nil
	}}
}

func (interp *Interpreter) grantedFlows(decl *parser.ToolDecl) map[string]Label {
	caps := decl.Capabilities
	if len(caps) == 0 && decl.Capability != "" {
		caps = []string{decl.Capability}
	}
	var flows map[string]Label
	for _, name := range caps {
		for ns, allowed := range interp.manifestFlows[name] {
			if flows == nil {
				flows = map[string]Label{}
			}
			flows[ns] |= allowed
		}
	}
	return flows
}

func grantFlowTable(grants []manifest.Grant) map[string]map[string]Label {
	table := map[string]map[string]Label{}
	for _, g := range grants {
		var allowed Label
		for _, l := range g.AllowFlow {
			switch l {
			case "untrusted":
				allowed |= LabelUntrusted
			case "private":
				allowed |= LabelPrivate
			}
		}
		if allowed == 0 {
			continue
		}
		perNS := map[string]Label{}
		for _, e := range g.Effects {
			perNS[e] |= allowed
		}
		table[g.Name] = perNS
	}
	return table
}
