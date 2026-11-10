package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLabels_LabelledValue_EqualsUnlabelledTwin(t *testing.T) {
	cases := []Value{
		&StringVal{V: "a"},
		&IntVal{V: 7},
		&FloatVal{V: 1.5},
		&BoolVal{V: true},
		&BytesVal{V: []byte{1, 2}},
		&ListVal{Elements: []Value{&StringVal{V: "x"}}},
		&ObjectVal{TypeName: "User", Fields: map[string]Value{"id": &StringVal{V: "1"}}},
		&EnumVal{TypeName: "Color", Variant: "Red"},
		&MapVal{Entries: map[string]Value{"k": &IntVal{V: 1}}, Order: []string{"k"}},
	}
	for _, v := range cases {
		lv := withLabels(v, LabelUntrusted|LabelPrivate)
		assert.True(t, lv.Equals(v), "%s: labelled value must equal its twin", v.Type())
		assert.True(t, v.Equals(lv), "%s: equality must be symmetric", v.Type())
		assert.Equal(t, v.Inspect(), lv.Inspect(), "%s: Inspect must not show labels", v.Type())
		assert.Equal(t, LabelUntrusted|LabelPrivate, labelsOf(lv), v.Type())
	}
}

func TestLabels_WithLabels_ReturnsNewValueAndLeavesOriginalUntouched(t *testing.T) {
	orig := &StringVal{V: "a"}
	lv := withLabels(orig, LabelUntrusted)

	assert.NotSame(t, orig, lv)
	assert.Equal(t, Label(0), labelsOf(orig))
	assert.Equal(t, LabelUntrusted, labelsOf(lv))
}

func TestLabels_WithLabels_JoinsExistingLabels(t *testing.T) {
	v := withLabels(withLabels(&StringVal{V: "a"}, LabelUntrusted), LabelPrivate)
	assert.Equal(t, LabelUntrusted|LabelPrivate, labelsOf(v))
}

func TestLabels_WithLabels_ZeroLabelReturnsSameValue(t *testing.T) {
	v := &StringVal{V: "a"}
	assert.Same(t, v, withLabels(v, 0))
}

func TestLabels_NonDataValues_CarryNoLabels(t *testing.T) {
	fn := &BuiltinVal{Name: "f"}
	assert.Same(t, Value(fn), withLabels(fn, LabelUntrusted))
	assert.Equal(t, Label(0), labelsOf(fn))
	assert.Equal(t, Label(0), labelsOf(&NilVal{}))
}

func TestLabels_LabelsOf_UnionsNestedElements(t *testing.T) {
	u := withLabels(&StringVal{V: "u"}, LabelUntrusted)
	p := withLabels(&IntVal{V: 1}, LabelPrivate)
	v := &ObjectVal{TypeName: "Envelope", Fields: map[string]Value{
		"items": &ListVal{Elements: []Value{&StringVal{V: "clean"}, u}},
		"meta": &MapVal{
			Entries: map[string]Value{"n": &EnumVal{TypeName: "Wrap", Variant: "Some", Fields: map[string]Value{"v": p}}},
			Order:   []string{"n"},
		},
	}}

	assert.Equal(t, LabelUntrusted|LabelPrivate, labelsOf(v))
}

func TestLabels_LabelsOf_TerminatesOnCycles(t *testing.T) {
	list := &ListVal{}
	obj := &ObjectVal{TypeName: "Node", Fields: map[string]Value{"self": list}}
	list.Elements = []Value{obj, withLabels(&StringVal{V: "u"}, LabelUntrusted)}

	assert.Equal(t, LabelUntrusted, labelsOf(obj))
}

func TestLabels_DeepLabel_LabelsEveryNestedElement(t *testing.T) {
	inner := &StringVal{V: "body"}
	resp := &ObjectVal{TypeName: "Response", Fields: map[string]Value{
		"body":    inner,
		"headers": &MapVal{Entries: map[string]Value{"ct": &StringVal{V: "text"}}, Order: []string{"ct"}},
		"lines":   &ListVal{Elements: []Value{&StringVal{V: "l1"}}},
	}}

	got := deepLabel(resp, LabelUntrusted).(*ObjectVal)

	assert.Equal(t, LabelUntrusted, labelsOf(got.Fields["body"]))
	assert.Equal(t, LabelUntrusted, labelsOf(got.Fields["headers"].(*MapVal).Entries["ct"]))
	assert.Equal(t, LabelUntrusted, labelsOf(got.Fields["lines"].(*ListVal).Elements[0]))
	assert.Equal(t, LabelUntrusted, got.Labels())
	assert.Equal(t, Label(0), labelsOf(inner), "deepLabel must not mutate the source tree")
	require.True(t, got.Equals(resp))
}

func TestLabels_LabelNames_AreStableAndSorted(t *testing.T) {
	assert.Equal(t, []string(nil), Label(0).Names())
	assert.Equal(t, []string{"untrusted"}, LabelUntrusted.Names())
	assert.Equal(t, []string{"private", "untrusted"}, (LabelUntrusted | LabelPrivate).Names())
}
