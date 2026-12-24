package stdlib

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/adriangitvitz/yoru/interpreter"
)

type JSONProvider struct {
	Interp *interpreter.Interpreter
}

func (p *JSONProvider) EffectName() string { return "JSON" }

func (p *JSONProvider) Methods() map[string]interpreter.Value {
	return map[string]interpreter.Value{
		"encode": &interpreter.BuiltinVal{Name: "JSON.encode", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("JSON.encode() takes 1 argument")
			}
			if bad := unencodable(args[0]); bad != "" {
				return interpreter.MakeErrResult("json_encode_failed", "JSON.encode: a "+bad+" cannot be encoded as JSON"), nil
			}
			data := valueToGo(args[0])
			b, err := json.Marshal(data)
			if err != nil {
				return interpreter.MakeErrResult("json_encode_failed", "JSON.encode: "+err.Error()), nil
			}
			return &interpreter.StringVal{V: string(b)}, nil
		}},
		"decode": &interpreter.BuiltinVal{Name: "JSON.decode", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("JSON.decode() takes 1 or 2 arguments, got %d", len(args))
			}
			s, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("JSON.decode() argument must be String")
			}
			var raw any
			if err := json.Unmarshal([]byte(s.V), &raw); err != nil {
				return interpreter.MakeErrResult("json_decode_failed", "JSON.decode: invalid JSON: "+err.Error()), nil
			}
			decoded := goToValue(raw)

			if len(args) == 1 {
				return decoded, nil
			}

			typeNameVal, ok := args[1].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("JSON.decode() second argument must be a type-name String")
			}
			obj, isObj := decoded.(*interpreter.ObjectVal)
			if !isObj {
				return interpreter.MakeErrResult("json_decode_failed",
					"JSON.decode("+typeNameVal.V+") expected a JSON object, got "+decoded.Type()), nil
			}
			if p.Interp == nil {
				obj.TypeName = typeNameVal.V
				return obj, nil
			}
			if _, found := p.Interp.GetObjectFields(typeNameVal.V); !found {
				return interpreter.MakeErrResult("json_decode_failed",
					"JSON.decode: unknown type '"+typeNameVal.V+"'"), nil
			}
			typed, problem := p.decodeAs(typeNameVal.V, obj, "")
			if problem != "" {
				return interpreter.MakeErrResult("json_decode_failed", "JSON.decode("+typeNameVal.V+"): "+problem), nil
			}
			return typed, nil
		}},
		"pretty": &interpreter.BuiltinVal{Name: "JSON.pretty", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("JSON.pretty() takes 1 argument")
			}
			if bad := unencodable(args[0]); bad != "" {
				return interpreter.MakeErrResult("json_encode_failed", "JSON.pretty: a "+bad+" cannot be encoded as JSON"), nil
			}
			data := valueToGo(args[0])
			b, err := json.MarshalIndent(data, "", "  ")
			if err != nil {
				return interpreter.MakeErrResult("json_encode_failed", "JSON.pretty: "+err.Error()), nil
			}
			return &interpreter.StringVal{V: string(b)}, nil
		}},
		"get": &interpreter.BuiltinVal{Name: "JSON.get", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("JSON.get() takes 2 arguments")
			}
			obj, ok := args[0].(*interpreter.ObjectVal)
			if !ok {
				return &interpreter.NilVal{}, nil
			}
			key, ok := args[1].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("JSON.get() key must be String")
			}
			if val, exists := obj.Fields[key.V]; exists {
				return val, nil
			}
			return &interpreter.NilVal{}, nil
		}},
		"merge": &interpreter.BuiltinVal{Name: "JSON.merge", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("JSON.merge() takes 2 arguments")
			}
			a, aOk := args[0].(*interpreter.ObjectVal)
			b, bOk := args[1].(*interpreter.ObjectVal)
			if !aOk || !bOk {
				return nil, fmt.Errorf("JSON.merge() arguments must be Objects")
			}
			fields := make(map[string]interpreter.Value)
			maps.Copy(fields, a.Fields)
			maps.Copy(fields, b.Fields)
			return &interpreter.ObjectVal{TypeName: "Object", Fields: fields}, nil
		}},
	}
}

func valueToGo(v interpreter.Value) any {
	switch val := v.(type) {
	case *interpreter.IntVal:
		return val.V
	case *interpreter.FloatVal:
		return val.V
	case *interpreter.StringVal:
		return val.V
	case *interpreter.BoolVal:
		return val.V
	case *interpreter.NilVal:
		return nil
	case *interpreter.ListVal:
		result := make([]any, len(val.Elements))
		for i, elem := range val.Elements {
			result[i] = valueToGo(elem)
		}
		return result
	case *interpreter.ObjectVal:
		result := make(map[string]any)
		for k, field := range val.Fields {
			result[k] = valueToGo(field)
		}
		return result
	}
	return v.Inspect()
}

func goToValue(raw any) interpreter.Value {
	switch v := raw.(type) {
	case float64:
		if v == float64(int64(v)) {
			return &interpreter.IntVal{V: int64(v)}
		}
		return &interpreter.FloatVal{V: v}
	case string:
		return &interpreter.StringVal{V: v}
	case bool:
		return &interpreter.BoolVal{V: v}
	case nil:
		return &interpreter.NilVal{}
	case map[string]any:
		fields := make(map[string]interpreter.Value)
		for k, val := range v {
			fields[k] = goToValue(val)
		}
		return &interpreter.ObjectVal{TypeName: "Object", Fields: fields}
	case []any:
		elems := make([]interpreter.Value, len(v))
		for i, val := range v {
			elems[i] = goToValue(val)
		}
		return &interpreter.ListVal{Elements: elems}
	}
	return &interpreter.NilVal{}
}

func unencodable(v interpreter.Value) string {
	switch val := v.(type) {
	case *interpreter.FunctionVal, *interpreter.BuiltinVal:
		return "Function"
	case *interpreter.ListVal:
		for _, e := range val.Elements {
			if bad := unencodable(e); bad != "" {
				return bad
			}
		}
	case *interpreter.ObjectVal:
		for _, f := range val.Fields {
			if bad := unencodable(f); bad != "" {
				return bad
			}
		}
	case *interpreter.MapVal:
		for _, f := range val.Entries {
			if bad := unencodable(f); bad != "" {
				return bad
			}
		}
	}
	return ""
}

func (p *JSONProvider) decodeAs(typeName string, obj *interpreter.ObjectVal, prefix string) (interpreter.Value, string) {
	fields, _ := p.Interp.GetObjectFields(typeName)
	out := make(map[string]interpreter.Value, len(obj.Fields))
	maps.Copy(out, obj.Fields)
	for _, f := range fields {
		path := prefix + f.Name
		v, present := obj.Fields[f.Name]
		optional := strings.HasPrefix(f.TypeExpr, "Option[") || f.Default != nil
		if !present || isNil(v) {
			if optional {
				if !present {
					out[f.Name] = &interpreter.NilVal{}
				}
				continue
			}
			if !present {
				return nil, "missing required field '" + path + "'"
			}
		}
		typed, problem := p.decodeValue(f.TypeExpr, v, path)
		if problem != "" {
			return nil, problem
		}
		out[f.Name] = typed
	}
	return &interpreter.ObjectVal{TypeName: typeName, Fields: out}, ""
}

func isNil(v interpreter.Value) bool {
	_, ok := v.(*interpreter.NilVal)
	return ok
}

func (p *JSONProvider) decodeValue(typeExpr string, v interpreter.Value, path string) (interpreter.Value, string) {
	mismatch := func() (interpreter.Value, string) {
		return nil, fmt.Sprintf("field '%s': expected %s, got %s", path, typeExpr, v.Type())
	}
	switch {
	case strings.HasPrefix(typeExpr, "Option[") && strings.HasSuffix(typeExpr, "]"):
		if isNil(v) {
			return v, ""
		}
		return p.decodeValue(typeExpr[len("Option["):len(typeExpr)-1], v, path)
	case typeExpr == "Int" || typeExpr == "String" || typeExpr == "Bool":
		if v.Type() != typeExpr {
			return mismatch()
		}
	case typeExpr == "Float":
		switch n := v.(type) {
		case *interpreter.FloatVal:
		case *interpreter.IntVal:
			return &interpreter.FloatVal{V: float64(n.V)}, ""
		default:
			return mismatch()
		}
	case strings.HasPrefix(typeExpr, "List[") && strings.HasSuffix(typeExpr, "]"),
		strings.HasPrefix(typeExpr, "[") && strings.HasSuffix(typeExpr, "]"):
		list, ok := v.(*interpreter.ListVal)
		if !ok {
			return mismatch()
		}
		elemType := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(typeExpr, "List["), "["), "]")
		elems := make([]interpreter.Value, len(list.Elements))
		for i, e := range list.Elements {
			typed, problem := p.decodeValue(elemType, e, fmt.Sprintf("%s[%d]", path, i))
			if problem != "" {
				return nil, problem
			}
			elems[i] = typed
		}
		return &interpreter.ListVal{Elements: elems}, ""
	default:
		if _, isObjType := p.Interp.GetObjectFields(typeExpr); isObjType {
			obj, ok := v.(*interpreter.ObjectVal)
			if !ok {
				return mismatch()
			}
			return p.decodeAs(typeExpr, obj, path+".")
		}
	}
	return v, ""
}
