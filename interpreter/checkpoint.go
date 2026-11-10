package interpreter

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"unicode/utf8"
)

// Durable execution — value serialization (governance Item 6).
//
// The hard wall: a Yoru Value can be a live handle (a FunctionVal closing
// over an *Environment, an ActorRef holding channels, a BuiltinVal wrapping a
// Go func) that cannot be serialized. So a checkpoint captures only the
// SERIALIZABLE DATA subset — primitives plus lists/maps/objects/enums/bytes
// of serializable values — and fails LOUDLY on anything else, rather than
// silently dropping state. A resumed workflow recovers its behavior from the
// (unchanged) source and its data from the checkpoint; live handles are
// recreated fresh on resume, never restored from bytes.
//
// The format is TAGGED so types round-trip faithfully: an ObjectVal restores
// as an ObjectVal (not a MapVal), an EnumVal keeps its variant, Bytes stay
// Bytes. json.Marshal sorts map keys, so the same value yields the same bytes.

type snapNode struct {
	T      string              `json:"t"`
	Name   string              `json:"name,omitempty"`   // Object/Enum type name
	Var    string              `json:"var,omitempty"`    // Enum variant
	Val    json.RawMessage     `json:"val,omitempty"`    // primitive / bytes payload
	Items  []snapNode          `json:"items,omitempty"`  // List elements
	Fields map[string]snapNode `json:"fields,omitempty"` // Object/Enum/Map entries
	Order  []string            `json:"order,omitempty"`  // Map key order
	Labels []string            `json:"labels,omitempty"`
	Enc    string              `json:"enc,omitempty"`
}

// SnapshotValue serializes a Value into deterministic, tagged JSON bytes, or
// returns an error naming the first non-serializable (live-handle) value.
func SnapshotValue(v Value) ([]byte, error) {
	node, err := toSnap(v)
	if err != nil {
		return nil, err
	}
	return json.Marshal(node)
}

// RestoreValue reconstructs a Value from bytes produced by SnapshotValue.
func RestoreValue(data []byte) (Value, error) {
	var node snapNode
	if err := json.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("malformed checkpoint: %w", err)
	}
	return fromSnap(node)
}

func toSnap(v Value) (snapNode, error) {
	n, err := toSnapNode(v)
	if err != nil {
		return n, err
	}
	if carrier, ok := v.(labelCarrier); ok {
		n.Labels = carrier.Labels().Names()
	}
	return n, nil
}

func toSnapNode(v Value) (snapNode, error) {
	switch val := v.(type) {
	case *IntVal:
		raw, _ := json.Marshal(val.V)
		return snapNode{T: "Int", Val: raw}, nil
	case *FloatVal:
		raw, _ := json.Marshal(val.V)
		return snapNode{T: "Float", Val: raw}, nil
	case *StringVal:
		if !utf8.ValidString(val.V) {
			raw, _ := json.Marshal(base64.StdEncoding.EncodeToString([]byte(val.V)))
			return snapNode{T: "String", Val: raw, Enc: "base64"}, nil
		}
		raw, _ := json.Marshal(val.V)
		return snapNode{T: "String", Val: raw}, nil
	case *BoolVal:
		raw, _ := json.Marshal(val.V)
		return snapNode{T: "Bool", Val: raw}, nil
	case *NilVal:
		return snapNode{T: "Nil"}, nil
	case *BytesVal:
		raw, _ := json.Marshal(base64.StdEncoding.EncodeToString(val.V))
		return snapNode{T: "Bytes", Val: raw}, nil
	case *ListVal:
		items := make([]snapNode, 0, len(val.Elements))
		for _, e := range val.Elements {
			n, err := toSnap(e)
			if err != nil {
				return snapNode{}, err
			}
			items = append(items, n)
		}
		return snapNode{T: "List", Items: items}, nil
	case *ObjectVal:
		fields, err := snapFields(val.Fields)
		if err != nil {
			return snapNode{}, err
		}
		return snapNode{T: "Object", Name: val.TypeName, Fields: fields}, nil
	case *EnumVal:
		fields, err := snapFields(val.Fields)
		if err != nil {
			return snapNode{}, err
		}
		return snapNode{T: "Enum", Name: val.TypeName, Var: val.Variant, Fields: fields}, nil
	case *MapVal:
		fields, err := snapFields(val.Entries)
		if err != nil {
			return snapNode{}, err
		}
		return snapNode{T: "Map", Fields: fields, Order: val.Order}, nil
	default:
		return snapNode{}, fmt.Errorf("cannot checkpoint a %s value (live handles are not serializable)", v.Type())
	}
}

func snapFields(in map[string]Value) (map[string]snapNode, error) {
	out := make(map[string]snapNode, len(in))
	for k, v := range in {
		n, err := toSnap(v)
		if err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, nil
}

func fromSnap(n snapNode) (Value, error) {
	v, err := fromSnapNode(n)
	if err != nil || len(n.Labels) == 0 {
		return v, err
	}
	var restored Label
	for _, name := range n.Labels {
		switch name {
		case "untrusted":
			restored |= LabelUntrusted
		case "private":
			restored |= LabelPrivate
		default:
			return nil, fmt.Errorf("malformed checkpoint: unknown label %q", name)
		}
	}
	if carrier, ok := v.(labelCarrier); ok {
		carrier.setLabels(restored)
	}
	return v, nil
}

func fromSnapNode(n snapNode) (Value, error) {
	switch n.T {
	case "Int":
		var i int64
		if err := json.Unmarshal(n.Val, &i); err != nil {
			return nil, err
		}
		return &IntVal{V: i}, nil
	case "Float":
		var f float64
		if err := json.Unmarshal(n.Val, &f); err != nil {
			return nil, err
		}
		return &FloatVal{V: f}, nil
	case "String":
		var s string
		if err := json.Unmarshal(n.Val, &s); err != nil {
			return nil, err
		}
		if n.Enc == "base64" {
			decoded, err := base64.StdEncoding.DecodeString(s)
			if err != nil {
				return nil, fmt.Errorf("malformed checkpoint: %w", err)
			}
			s = string(decoded)
		}
		return &StringVal{V: s}, nil
	case "Bool":
		var b bool
		if err := json.Unmarshal(n.Val, &b); err != nil {
			return nil, err
		}
		return &BoolVal{V: b}, nil
	case "Nil":
		return &NilVal{}, nil
	case "Bytes":
		var s string
		if err := json.Unmarshal(n.Val, &s); err != nil {
			return nil, err
		}
		raw, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, err
		}
		return &BytesVal{V: raw}, nil
	case "List":
		elems := make([]Value, 0, len(n.Items))
		for _, item := range n.Items {
			e, err := fromSnap(item)
			if err != nil {
				return nil, err
			}
			elems = append(elems, e)
		}
		return &ListVal{Elements: elems}, nil
	case "Object":
		fields, err := restoreFields(n.Fields)
		if err != nil {
			return nil, err
		}
		return &ObjectVal{TypeName: n.Name, Fields: fields}, nil
	case "Enum":
		fields, err := restoreFields(n.Fields)
		if err != nil {
			return nil, err
		}
		return &EnumVal{TypeName: n.Name, Variant: n.Var, Fields: fields}, nil
	case "Map":
		fields, err := restoreFields(n.Fields)
		if err != nil {
			return nil, err
		}
		// A checkpoint file is unsigned and may be corrupt/hand-edited: keep
		// only order keys that actually exist in fields (a dangling key would
		// panic any iteration that trusts Order), then append any fields the
		// order omits (sorted) so Order and Entries stay consistent.
		order := make([]string, 0, len(n.Order))
		seen := make(map[string]bool, len(n.Order))
		for _, k := range n.Order {
			if _, ok := fields[k]; ok && !seen[k] {
				order = append(order, k)
				seen[k] = true
			}
		}
		missing := make([]string, 0)
		for k := range fields {
			if !seen[k] {
				missing = append(missing, k)
			}
		}
		sort.Strings(missing)
		order = append(order, missing...)
		return &MapVal{Entries: fields, Order: order}, nil
	default:
		return nil, fmt.Errorf("unknown checkpoint node type %q", n.T)
	}
}

func restoreFields(in map[string]snapNode) (map[string]Value, error) {
	out := make(map[string]Value, len(in))
	for k, n := range in {
		v, err := fromSnap(n)
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, nil
}
