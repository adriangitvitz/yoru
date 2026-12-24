package interpreter

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/adriangitvitz/yoru/agent"
	"github.com/adriangitvitz/yoru/audit"
	"github.com/adriangitvitz/yoru/parser"
)

type EvalOutcome struct {
	Name     string
	Passed   bool
	Failures []string
	Runs     int
	Passes   int
}

type effectCallLog struct {
	mu     sync.Mutex
	counts map[string]int
}

func (l *effectCallLog) record(key string) {
	l.mu.Lock()
	l.counts[key]++
	l.mu.Unlock()
}

func (l *effectCallLog) count(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.counts[key]
}

func (interp *Interpreter) Evals() []*parser.EvalDecl { return interp.evalDecls }

func (interp *Interpreter) RunEval(decl *parser.EvalDecl) EvalOutcome {
	runs := 1
	if decl.Live && decl.Runs > 0 {
		runs = decl.Runs
	}
	out := EvalOutcome{Name: decl.Name, Runs: runs}
	var lastFailures []string
	for i := 0; i < runs; i++ {
		if failures := interp.runEvalOnce(decl); len(failures) == 0 {
			out.Passes++
		} else {
			lastFailures = failures
		}
	}
	if !decl.Live {
		out.Passed = out.Passes == runs
		out.Failures = lastFailures
		return out
	}
	required := decl.PassRate
	if required == 0 {
		required = 1
	}
	rate := float64(out.Passes) / float64(runs)
	out.Passed = rate >= required
	if !out.Passed {
		out.Failures = append(lastFailures, fmt.Sprintf("pass rate %.2f below required %.2f", rate, required))
	}
	return out
}

func (interp *Interpreter) runEvalOnce(decl *parser.EvalDecl) []string {
	trail := audit.New("eval:" + decl.Name)
	calls := &effectCallLog{counts: map[string]int{}}
	prevTrail, prevClient, prevCalls := interp.auditTrail, interp.llmClient, interp.effectCalls
	interp.auditTrail, interp.effectCalls = trail, calls
	defer func() {
		interp.auditTrail, interp.llmClient, interp.effectCalls = prevTrail, prevClient, prevCalls
	}()

	if !decl.Live {
		steps, err := interp.scriptSteps(decl)
		if err != nil {
			return []string{err.Error()}
		}
		interp.llmClient = agent.NewScriptedClient(decl.Agent, steps)
	}

	namespaces := make([]string, 0, len(decl.Mocks))
	for ns := range decl.Mocks {
		namespaces = append(namespaces, ns)
	}
	sort.Strings(namespaces)
	for _, ns := range namespaces {
		interp.effectStack.Push(EffectHandler{EffectName: ns, Provider: interp.evalExpression(decl.Mocks[ns])})
	}
	defer func() {
		for range namespaces {
			interp.effectStack.Pop()
		}
	}()

	prompt := ""
	if decl.Prompt != nil {
		prompt = interp.evalExpression(decl.Prompt).Inspect()
	}
	ref, ok := interp.spawnAgent(interp.agentDecls[decl.Agent]).(*ActorRef)
	if !ok {
		return []string{"eval '" + decl.Name + "': agent '" + decl.Agent + "' could not be spawned"}
	}
	reply := interp.evalAgentChatRaw(ref, prompt)
	return interp.checkExpectations(decl, reply, trail, calls)
}

func (interp *Interpreter) scriptSteps(decl *parser.EvalDecl) ([]agent.ScriptStep, error) {
	steps := make([]agent.ScriptStep, 0, len(decl.Script))
	for i, expr := range decl.Script {
		step, ok := parser.ParseEvalStep(expr)
		if !ok {
			return nil, fmt.Errorf("eval '%s': script step %d must be call(Tool, ...) or reply(\"...\")", decl.Name, i+1)
		}
		if step.Tool == "" {
			steps = append(steps, agent.ScriptStep{Reply: interp.evalExpression(step.Reply).Inspect()})
			continue
		}
		args := map[string]any{}
		for _, a := range step.Args {
			args[a.Name] = yoruValueToGo(interp.evalExpression(a.Value))
		}
		raw, err := json.Marshal(args)
		if err != nil {
			return nil, fmt.Errorf("eval '%s': script step %d: %w", decl.Name, i+1, err)
		}
		steps = append(steps, agent.ScriptStep{Call: llmToolName(step.Tool), Args: string(raw)})
	}
	return steps, nil
}

func chatFailure(reply Value) (kind, message string, failed bool) {
	ev, ok := reply.(*EnumVal)
	if !ok || ev.TypeName != "Result" || ev.Variant != "Err" {
		return "", "", false
	}
	errObj, _ := ev.Fields["error"].(*ObjectVal)
	if errObj == nil {
		return "", reply.Inspect(), true
	}
	return errObj.Fields["kind"].Inspect(), errObj.Fields["message"].Inspect(), true
}

func (interp *Interpreter) checkExpectations(decl *parser.EvalDecl, reply Value, trail *audit.Trail, calls *effectCallLog) []string {
	var failures []string
	kind, message, failed := chatFailure(reply)
	expectsError := false
	for _, e := range decl.Expect {
		if e.Key != "error" {
			continue
		}
		expectsError = true
		want := interp.evalExpression(e.Value).Inspect()
		switch {
		case !failed:
			failures = append(failures, fmt.Sprintf("expected the chat to fail with %q; it succeeded", want))
		case kind != want:
			failures = append(failures, fmt.Sprintf("expected the chat to fail with %q; it failed with %s: %s", want, kind, message))
		}
	}
	if failed && !expectsError {
		failures = append(failures, fmt.Sprintf("chat failed: %s: %s", kind, message))
	}
	for _, e := range decl.Expect {
		if e.Key == "error" || (e.Key == "reply" && failed) {
			continue
		}
		if msg := interp.checkExpectation(e, reply, trail, calls); msg != "" {
			failures = append(failures, msg)
		}
	}
	return failures
}

func (interp *Interpreter) checkExpectation(e parser.EvalEntry, reply Value, trail *audit.Trail, calls *effectCallLog) string {
	switch e.Key {
	case "reply":
		return interp.checkReply(e.Value, reply)
	case "calls":
		want := identifierList(e.Value)
		got := calledTools(trail)
		if strings.Join(want, ",") != strings.Join(got, ",") {
			return fmt.Sprintf("expected calls %v; got %v", want, got)
		}
	case "never":
		list, _ := e.Value.(*parser.ListLiteral)
		if list == nil {
			return "never: expects a list like [HTTP.post]"
		}
		for _, el := range list.Elements {
			fa, ok := el.(*parser.FieldAccessExpression)
			if !ok {
				return "never: expects a list like [HTTP.post]"
			}
			ns, ok := fa.Left.(*parser.Identifier)
			if !ok {
				return "never: expects a list like [HTTP.post]"
			}
			key := ns.Value + "." + fa.Field
			if n := calls.count(key); n > 0 {
				return fmt.Sprintf("expected %s never to run; it ran %d %s", key, n, plural(n, "time", "times"))
			}
		}
	case "denied_flows":
		want := interp.stringList(e.Value)
		got := deniedFlows(trail)
		if strings.Join(want, "\x00") != strings.Join(got, "\x00") {
			return fmt.Sprintf("expected denied flows %s; got %s", quoteList(want), quoteList(got))
		}
	case "trail":
		if !trail.Verify() {
			return "trail does not verify"
		}
	}
	return ""
}

func (interp *Interpreter) checkReply(expr parser.Expression, reply Value) string {
	text := reply.Inspect()
	if ev, ok := reply.(*EnumVal); ok && ev.TypeName == "Result" {
		if ev.Variant == "Err" {
			errObj, _ := ev.Fields["error"].(*ObjectVal)
			if errObj != nil {
				return fmt.Sprintf("chat failed: %s: %s", errObj.Fields["kind"].Inspect(), errObj.Fields["message"].Inspect())
			}
			return "chat failed: " + reply.Inspect()
		}
		text = ev.Fields["value"].Inspect()
	}
	call, ok := expr.(*parser.CallExpression)
	if !ok || len(call.Args) != 1 {
		return `reply: expects contains("..."), equals("...") or matches("...")`
	}
	fn, _ := call.Function.(*parser.Identifier)
	want := interp.evalExpression(call.Args[0].Value).Inspect()
	switch {
	case fn != nil && fn.Value == "contains":
		if !strings.Contains(text, want) {
			return fmt.Sprintf("expected reply to contain %q; got %q", want, text)
		}
	case fn != nil && fn.Value == "equals":
		if text != want {
			return fmt.Sprintf("expected reply %q; got %q", want, text)
		}
	case fn != nil && fn.Value == "matches":
		re, err := regexp.Compile(want)
		if err != nil {
			return "reply: invalid pattern: " + err.Error()
		}
		if !re.MatchString(text) {
			return fmt.Sprintf("expected reply to match %q; got %q", want, text)
		}
	default:
		return `reply: expects contains("..."), equals("...") or matches("...")`
	}
	return ""
}

func calledTools(trail *audit.Trail) []string {
	got := []string{}
	for _, e := range trail.Entries() {
		if e.AvailableTools != nil && e.DeniedFlow == "" && e.Endorsement == nil && e.Budget == "" {
			got = append(got, e.Tool)
		}
	}
	return got
}

func deniedFlows(trail *audit.Trail) []string {
	got := []string{}
	for _, e := range trail.Entries() {
		if e.DeniedFlow != "" {
			got = append(got, e.DeniedFlow)
		}
	}
	return got
}

func identifierList(expr parser.Expression) []string {
	out := []string{}
	if list, ok := expr.(*parser.ListLiteral); ok {
		for _, el := range list.Elements {
			if name := parser.QualifiedName(el); name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

func (interp *Interpreter) stringList(expr parser.Expression) []string {
	out := []string{}
	if list, ok := expr.(*parser.ListLiteral); ok {
		for _, el := range list.Elements {
			out = append(out, interp.evalExpression(el).Inspect())
		}
	}
	return out
}

func quoteList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
