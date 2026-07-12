package interpreter

import (
	"fmt"

	"github.com/adriangitvitz/yoru/parser"
)

// validatePayloadShape checks that an emit / mcp_notify payload value
// matches the declared field list. Returns nil on success, or an error
// whose text is the bare error kind (callers prefix with `emit_` or
// `mcp_notify_` to namespace the surface).
//
// The contract is intentionally loose on extra fields — the payload may
// carry extras the declaration didn't name, on the principle of being
// liberal in what you produce. Required fields must all be present and
// type-correct.
func validatePayloadShape(declared []parser.Field, payload Value) error {
	obj, ok := payload.(*ObjectVal)
	if !ok {
		return fmt.Errorf("payload_must_be_object")
	}
	for _, f := range declared {
		got, present := obj.Fields[f.Name]
		if !present {
			return fmt.Errorf("payload_missing_field: %s", f.Name)
		}
		if !typeMatchesField(got, f.TypeExpr) {
			return fmt.Errorf("payload_type_mismatch: %s expected %s", f.Name, f.TypeExpr)
		}
	}
	return nil
}

// typeMatchesField is a loose runtime check — the four primitives plus
// loose object / list. Declared types beyond these match anything
// (typechecker is the strict path; runtime is just a guardrail).
func typeMatchesField(v Value, typeExpr string) bool {
	switch typeExpr {
	case "String":
		_, ok := v.(*StringVal)
		return ok
	case "Int":
		_, ok := v.(*IntVal)
		return ok
	case "Float":
		if _, ok := v.(*FloatVal); ok {
			return true
		}
		// Allow Int where Float is declared — JSON-style numeric coercion.
		_, ok := v.(*IntVal)
		return ok
	case "Bool":
		_, ok := v.(*BoolVal)
		return ok
	}
	// Unknown declared type — accept anything (the typechecker is
	// responsible for the strict check).
	return true
}
