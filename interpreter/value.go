package interpreter

import (
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/adriangitvitz/yoru/parser"
)

type Value interface {
	Type() string
	Inspect() string
	Equals(other Value) bool
}

type IntVal struct {
	V int64
	labelled
}

func (v *IntVal) Type() string    { return "Int" }
func (v *IntVal) Inspect() string { return fmt.Sprintf("%d", v.V) }
func (v *IntVal) Equals(o Value) bool {
	if ov, ok := o.(*IntVal); ok {
		return v.V == ov.V
	}
	return false
}

type FloatVal struct {
	V float64
	labelled
}

func (v *FloatVal) Type() string { return "Float" }
func (v *FloatVal) Inspect() string {
	format := byte('g')
	if abs := math.Abs(v.V); abs == 0 || (abs >= 1e-4 && abs < 1e21) {
		format = 'f'
	}
	s := strconv.FormatFloat(v.V, format, -1, 64)
	if strings.ContainsAny(s, ".eIN") {
		return s
	}
	return s + ".0"
}
func (v *FloatVal) Equals(o Value) bool {
	if ov, ok := o.(*FloatVal); ok {
		return v.V == ov.V
	}
	return false
}

type StringVal struct {
	V string
	labelled
}

func (v *StringVal) Type() string    { return "String" }
func (v *StringVal) Inspect() string { return v.V }
func (v *StringVal) Equals(o Value) bool {
	if ov, ok := o.(*StringVal); ok {
		return v.V == ov.V
	}
	return false
}

type BoolVal struct {
	V bool
	labelled
}

func (v *BoolVal) Type() string    { return "Bool" }
func (v *BoolVal) Inspect() string { return fmt.Sprintf("%t", v.V) }
func (v *BoolVal) Equals(o Value) bool {
	if ov, ok := o.(*BoolVal); ok {
		return v.V == ov.V
	}
	return false
}

type NilVal struct{}

func (v *NilVal) Type() string        { return "Nil" }
func (v *NilVal) Inspect() string     { return "nil" }
func (v *NilVal) Equals(o Value) bool { _, ok := o.(*NilVal); return ok }

type ListVal struct {
	Elements []Value
	labelled
}

func (v *ListVal) Type() string { return "List" }
func (v *ListVal) Inspect() string {
	elems := make([]string, len(v.Elements))
	for i, e := range v.Elements {
		elems[i] = e.Inspect()
	}
	return "[" + strings.Join(elems, ", ") + "]"
}
func (v *ListVal) Equals(o Value) bool {
	ov, ok := o.(*ListVal)
	if !ok || len(v.Elements) != len(ov.Elements) {
		return false
	}
	for i, e := range v.Elements {
		if !e.Equals(ov.Elements[i]) {
			return false
		}
	}
	return true
}

type ObjectVal struct {
	TypeName        string
	Fields          map[string]Value
	HandleNamespace string
	labelled
}

func (v *ObjectVal) Type() string { return v.TypeName }
func (v *ObjectVal) Inspect() string {
	return v.TypeName + " { " + strings.Join(sortedPairs(v.Fields), ", ") + " }"
}

func sortedPairs(fields map[string]Value) []string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, k := range keys {
		pairs[i] = k + ": " + fields[k].Inspect()
	}
	return pairs
}
func (v *ObjectVal) Equals(o Value) bool {
	ov, ok := o.(*ObjectVal)
	if !ok || v.TypeName != ov.TypeName {
		return false
	}
	for k, val := range v.Fields {
		if oval, exists := ov.Fields[k]; !exists || !val.Equals(oval) {
			return false
		}
	}
	return true
}

type EnumVal struct {
	TypeName string
	Variant  string
	Fields   map[string]Value
	labelled
}

func (v *EnumVal) Type() string { return v.TypeName }
func (v *EnumVal) Inspect() string {
	if len(v.Fields) == 0 {
		return v.TypeName + "." + v.Variant
	}
	return v.TypeName + "." + v.Variant + "(" + strings.Join(sortedPairs(v.Fields), ", ") + ")"
}
func (v *EnumVal) Equals(o Value) bool {
	ov, ok := o.(*EnumVal)
	if !ok || v.TypeName != ov.TypeName || v.Variant != ov.Variant {
		return false
	}
	for k, val := range v.Fields {
		if oval, exists := ov.Fields[k]; !exists || !val.Equals(oval) {
			return false
		}
	}
	return true
}

type FunctionVal struct {
	Name       string
	ReturnType string
	Declared   bool
	Params     []parser.Param
	Body       *parser.BlockExpression
	Env        *Environment
	Effects    []string
	Self       Value
	caller     *Interpreter
}

func (v *FunctionVal) Type() string        { return "Function" }
func (v *FunctionVal) Inspect() string     { return "<fn " + v.Name + ">" }
func (v *FunctionVal) Equals(o Value) bool { return v == o }

type BuiltinVal struct {
	Name     string
	Fn       func(args []Value) (Value, error)
	endorses Label
}

func (v *BuiltinVal) Type() string        { return "Builtin" }
func (v *BuiltinVal) Inspect() string     { return "<builtin " + v.Name + ">" }
func (v *BuiltinVal) Equals(o Value) bool { return v == o }

type ActorRef struct {
	Name        string
	Mailbox     chan ActorMessage
	Done        chan struct{}
	crashReason atomic.Pointer[string]
}

func (v *ActorRef) CrashReason() string {
	if r := v.crashReason.Load(); r != nil {
		return *r
	}
	return ""
}

func (v *ActorRef) Type() string        { return "Actor" }
func (v *ActorRef) Inspect() string     { return "<actor " + v.Name + ">" }
func (v *ActorRef) Equals(o Value) bool { return v == o }

type ToolVal struct {
	Name   string
	interp *Interpreter
}

func (v *ToolVal) Type() string    { return "Tool" }
func (v *ToolVal) Inspect() string { return "<tool " + v.Name + ">" }
func (v *ToolVal) Equals(o Value) bool {
	other, ok := o.(*ToolVal)
	return ok && other.Name == v.Name
}

type SupervisorVal struct {
	Sup        *Supervisor
	ChildNames []string
	interp     *Interpreter
}

func (v *SupervisorVal) Type() string        { return "Supervisor" }
func (v *SupervisorVal) Inspect() string     { return "<supervisor>" }
func (v *SupervisorVal) Equals(o Value) bool { return v == o }

type EffectNamespaceVal struct {
	Name string
}

func (v *EffectNamespaceVal) Type() string        { return "EffectNamespace" }
func (v *EffectNamespaceVal) Inspect() string     { return "<effect " + v.Name + ">" }
func (v *EffectNamespaceVal) Equals(o Value) bool { return false }

func MakeErrResult(kind, message string) *EnumVal {
	return makeErrResult(kind, message)
}

func makeOkResult(v Value) *EnumVal {
	return &EnumVal{
		TypeName: "Result",
		Variant:  "Ok",
		Fields:   map[string]Value{"value": v},
	}
}

func makeSomeResult(v Value) *EnumVal {
	return &EnumVal{TypeName: "Option", Variant: "Some", Fields: map[string]Value{"value": v}}
}

func makeNoneResult() *EnumVal {
	return &EnumVal{TypeName: "Option", Variant: "None", Fields: map[string]Value{}}
}

func MakeOkResult(v Value) *EnumVal {
	return makeOkResult(v)
}

func makeErrResult(kind, message string) *EnumVal {
	return makeErrResultWithFields(kind, message)
}

type errField struct {
	Name  string
	Value Value
}

func makeErrResultWithFields(kind, message string, fields ...errField) *EnumVal {
	errObj := &ObjectVal{
		TypeName: "Error",
		Fields: map[string]Value{
			"kind":    &StringVal{V: kind},
			"message": &StringVal{V: message},
		},
	}
	for _, f := range fields {
		if f.Name != "" {
			errObj.Fields[f.Name] = f.Value
		}
	}
	return &EnumVal{
		TypeName: "Result",
		Variant:  "Err",
		Fields:   map[string]Value{"error": errObj},
	}
}

type ReturnSignal struct {
	Value Value
	Try   bool
}

func (v *ReturnSignal) Type() string        { return "ReturnSignal" }
func (v *ReturnSignal) Inspect() string     { return "<return " + v.Value.Inspect() + ">" }
func (v *ReturnSignal) Equals(o Value) bool { return false }

type BreakSignal struct{}

func (b *BreakSignal) Type() string        { return "BreakSignal" }
func (b *BreakSignal) Inspect() string     { return "<break>" }
func (b *BreakSignal) Equals(o Value) bool { return false }

type ContinueSignal struct{}

func (c *ContinueSignal) Type() string        { return "ContinueSignal" }
func (c *ContinueSignal) Inspect() string     { return "<continue>" }
func (c *ContinueSignal) Equals(o Value) bool { return false }

type ResponseVal struct {
	Status int
	Body   Value
}

func (v *ResponseVal) Type() string { return "Response" }
func (v *ResponseVal) Inspect() string {
	return fmt.Sprintf("Response(%d, %s)", v.Status, v.Body.Inspect())
}
func (v *ResponseVal) Equals(o Value) bool {
	ov, ok := o.(*ResponseVal)
	if !ok {
		return false
	}
	return v.Status == ov.Status && v.Body.Equals(ov.Body)
}

type BytesVal struct {
	V []byte
	labelled
}

func (v *BytesVal) Type() string    { return "Bytes" }
func (v *BytesVal) Inspect() string { return fmt.Sprintf("Bytes(%d)", len(v.V)) }
func (v *BytesVal) Equals(o Value) bool {
	ov, ok := o.(*BytesVal)
	if !ok || len(v.V) != len(ov.V) {
		return false
	}
	for i, b := range v.V {
		if b != ov.V[i] {
			return false
		}
	}
	return true
}

func (v *BytesVal) ToHex() string { return hex.EncodeToString(v.V) }

type TokenVal struct{ V string }

func (v *TokenVal) Type() string    { return "Token" }
func (v *TokenVal) Inspect() string { return "Token(<redacted>)" }
func (v *TokenVal) Equals(o Value) bool {
	ov, ok := o.(*TokenVal)
	return ok && v.V == ov.V
}

type SecretVal struct{ V string }

func (v *SecretVal) Type() string    { return "Secret" }
func (v *SecretVal) Inspect() string { return "Secret(<redacted>)" }
func (v *SecretVal) Equals(o Value) bool {
	ov, ok := o.(*SecretVal)
	return ok && v.V == ov.V
}

type MapVal struct {
	Entries map[string]Value
	Order   []string
	labelled
}

func (v *MapVal) Type() string { return "Map" }
func (v *MapVal) Inspect() string {
	pairs := make([]string, 0, len(v.Order))
	for _, k := range v.Order {
		pairs = append(pairs, k+": "+v.Entries[k].Inspect())
	}
	return "{" + strings.Join(pairs, ", ") + "}"
}
func (v *MapVal) Equals(o Value) bool {
	ov, ok := o.(*MapVal)
	if !ok || len(v.Entries) != len(ov.Entries) {
		return false
	}
	for k, val := range v.Entries {
		if oval, exists := ov.Entries[k]; !exists || !val.Equals(oval) {
			return false
		}
	}
	return true
}
