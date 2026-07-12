package interpreter

import (
	"testing"

	"github.com/adriangitvitz/yoru/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockEffect is a test effect provider that echoes its first argument and
// counts how many times it was actually performed.
type mockEffect struct {
	name  string
	calls *int
}

func (m *mockEffect) EffectName() string { return m.name }
func (m *mockEffect) Methods() map[string]Value {
	return map[string]Value{
		"echo": &BuiltinVal{Name: m.name + ".echo", Fn: func(args []Value) (Value, error) {
			*m.calls++
			if len(args) > 0 {
				return args[0], nil
			}
			return &NilVal{}, nil
		}},
	}
}

func TestEffectBroker_AllowedEffect_PerformedAndTrailed(t *testing.T) {
	interp := NewInterpreter()
	calls := 0
	interp.InstallProvider(&mockEffect{name: "Widget", calls: &calls})
	tr := audit.New("sdk-run")
	interp.SetAuditTrail(tr)

	// An SDK tool that declared effect [Widget].
	broker := NewEffectBroker(interp, "PyTool", []string{"Widget"})
	res, ok := broker.Request("Widget", "echo", []Value{&StringVal{V: "hi"}})

	require.True(t, ok, "declared effect must be performed")
	assert.Equal(t, "hi", res.(*StringVal).V)
	assert.Equal(t, 1, calls, "the native provider actually ran")

	entries := tr.Entries()
	require.Len(t, entries, 1)
	assert.Equal(t, "PyTool", entries[0].Tool)
	assert.Equal(t, audit.Allowed, entries[0].Decision)
	assert.Equal(t, []string{"Widget"}, entries[0].Effects)
	assert.Equal(t, "sdk", entries[0].Context.Agent)
}

func TestEffectBroker_UndeclaredEffect_DeniedAndTrailed(t *testing.T) {
	interp := NewInterpreter()
	calls := 0
	interp.InstallProvider(&mockEffect{name: "Widget", calls: &calls})
	tr := audit.New("sdk-run")
	interp.SetAuditTrail(tr)

	// The SDK tool did NOT declare Widget — the broker must deny it, and the
	// native provider must NOT run (a Python body cannot bypass the gate).
	broker := NewEffectBroker(interp, "PyTool", []string{"HTTP"})
	res, ok := broker.Request("Widget", "echo", []Value{&StringVal{V: "hi"}})

	require.False(t, ok, "undeclared effect must be denied")
	ev, isEnum := res.(*EnumVal)
	require.True(t, isEnum)
	assert.Equal(t, "Err", ev.Variant)
	assert.Equal(t, "effect_denied", ev.Fields["error"].(*ObjectVal).Fields["kind"].(*StringVal).V)
	assert.Equal(t, 0, calls, "denied effect must not reach the native provider")

	entries := tr.Entries()
	require.Len(t, entries, 1)
	assert.Equal(t, audit.Denied, entries[0].Decision)
}
