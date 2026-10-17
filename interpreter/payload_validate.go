package interpreter

import (
	"fmt"

	"github.com/adriangitvitz/yoru/parser"
)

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
		_, ok := v.(*IntVal)
		return ok
	case "Bool":
		_, ok := v.(*BoolVal)
		return ok
	}
	return true
}
