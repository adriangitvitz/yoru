package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestInspect_ObjectFieldsPrintInSortedOrder(t *testing.T) {
	v := &ObjectVal{TypeName: "Error", Fields: map[string]Value{
		"message": &StringVal{V: "m"}, "kind": &StringVal{V: "k"}, "attempt": &IntVal{V: 1},
	}}
	for i := 0; i < 20; i++ {
		assert.Equal(t, "Error { attempt: 1, kind: k, message: m }", v.Inspect())
	}
}

func TestInspect_EnumFieldsPrintInSortedOrder(t *testing.T) {
	v := &EnumVal{TypeName: "Shape", Variant: "Rect", Fields: map[string]Value{"w": &IntVal{V: 2}, "h": &IntVal{V: 3}}}
	for i := 0; i < 20; i++ {
		assert.Equal(t, "Shape.Rect(h: 3, w: 2)", v.Inspect())
	}
}
