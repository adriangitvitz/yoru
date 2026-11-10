package stdlib

import (
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
)

func mapOf(pairs ...interpreter.Value) *interpreter.MapVal {
	m := &interpreter.MapVal{Entries: map[string]interpreter.Value{}, Order: []string{}}
	for i := 0; i+1 < len(pairs); i += 2 {
		k := pairs[i].(*interpreter.StringVal).V
		m.Entries[k] = pairs[i+1]
		m.Order = append(m.Order, k)
	}
	return m
}

func mustSecret(t *testing.T, interp *interpreter.Interpreter) interpreter.Value {
	t.Helper()
	res := evalRaw(t, interp, `Cred.secret("middleware/db-password")`)
	return unwrapOk(t, res)
}
