package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

type Budget struct {
	Tokens      int64
	USD         float64
	ToolCalls   int64
	Wall        time.Duration
	RepeatLimit int
	Scope       string
	PriceInput  float64
	PriceOutput float64
	Clock       func() time.Time
	Usage       *BudgetUsage
}

type BudgetUsage struct {
	Tokens    int64
	USD       float64
	ToolCalls int64
	started   time.Time
}

type BudgetExceededError struct {
	Dimension string
	Limit     float64
	Spent     float64
}

func (e *BudgetExceededError) Error() string {
	return fmt.Sprintf("budget exceeded: %s spent %s of %s", e.Dimension, formatBudget(e.Dimension, e.Spent), formatBudget(e.Dimension, e.Limit))
}

func formatBudget(dimension string, v float64) string {
	if dimension == "usd" {
		return strconv.FormatFloat(v, 'f', 4, 64)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

type LoopDetectedError struct {
	Tool  string
	Count int
}

func (e *LoopDetectedError) Error() string {
	return fmt.Sprintf("tool '%s' called %d times with identical arguments", e.Tool, e.Count)
}

type budgetRun struct {
	b       *Budget
	repeats map[string]int
}

type budgetSet []*budgetRun

func (a *Agent) startBudget() budgetSet {
	var set budgetSet
	for _, b := range []*Budget{a.Config.Budget, a.Config.MeshBudget} {
		if b != nil {
			set = append(set, startRun(b))
		}
	}
	return set
}

func startRun(b *Budget) *budgetRun {
	if b.Clock == nil {
		b.Clock = time.Now
	}
	if b.Usage == nil {
		b.Usage = &BudgetUsage{}
	}
	if b.Scope != "instance" {
		*b.Usage = BudgetUsage{}
	}
	if b.Usage.started.IsZero() {
		b.Usage.started = b.Clock()
	}
	return &budgetRun{b: b, repeats: map[string]int{}}
}

func (s budgetSet) beforeCompletion() error {
	for _, r := range s {
		if err := r.beforeCompletion(); err != nil {
			return err
		}
	}
	return nil
}

func (s budgetSet) afterCompletion(usage TokenUsage) error {
	var first error
	for _, r := range s {
		if err := r.afterCompletion(usage); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (s budgetSet) beforeToolCall(name, input string) error {
	for _, r := range s {
		if err := r.beforeToolCall(name, input); err != nil {
			return err
		}
	}
	return nil
}

func (r *budgetRun) beforeCompletion() error {
	if err := r.checkWall(); err != nil {
		return err
	}
	u := r.b.Usage
	if r.b.Tokens > 0 && u.Tokens >= r.b.Tokens {
		return &BudgetExceededError{"tokens", float64(r.b.Tokens), float64(u.Tokens)}
	}
	if r.b.USD > 0 && u.USD >= r.b.USD {
		return &BudgetExceededError{"usd", r.b.USD, u.USD}
	}
	return nil
}

func (r *budgetRun) afterCompletion(usage TokenUsage) error {
	u := r.b.Usage
	u.Tokens += int64(usage.InputTokens + usage.OutputTokens)
	u.USD += float64(usage.InputTokens)*r.b.PriceInput + float64(usage.OutputTokens)*r.b.PriceOutput
	if r.b.Tokens > 0 && u.Tokens > r.b.Tokens {
		return &BudgetExceededError{"tokens", float64(r.b.Tokens), float64(u.Tokens)}
	}
	if r.b.USD > 0 && u.USD > r.b.USD {
		return &BudgetExceededError{"usd", r.b.USD, u.USD}
	}
	return nil
}

func (r *budgetRun) beforeToolCall(name, input string) error {
	if err := r.checkWall(); err != nil {
		return err
	}
	if r.b.ToolCalls > 0 && r.b.Usage.ToolCalls+1 > r.b.ToolCalls {
		return &BudgetExceededError{"tool_calls", float64(r.b.ToolCalls), float64(r.b.Usage.ToolCalls + 1)}
	}
	if r.b.RepeatLimit > 0 {
		key := name + "\x00" + canonicalJSON(input)
		r.repeats[key]++
		if r.repeats[key] >= r.b.RepeatLimit {
			return &LoopDetectedError{Tool: name, Count: r.repeats[key]}
		}
	}
	r.b.Usage.ToolCalls++
	return nil
}

func (r *budgetRun) checkWall() error {
	if r.b.Wall <= 0 {
		return nil
	}
	elapsed := r.b.Clock().Sub(r.b.Usage.started)
	if elapsed > r.b.Wall {
		return &BudgetExceededError{"wall", float64(r.b.Wall.Milliseconds()), float64(elapsed.Milliseconds())}
	}
	return nil
}

func canonicalJSON(raw string) string {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return raw
	}
	return buf.String()
}
