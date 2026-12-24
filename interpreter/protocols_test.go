package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestImpl_StaticMethodCall(t *testing.T) {
	src := "object User {\n  id: String,\n}\nimpl User {\n  fn make(id: String) -> User { User { id: id } }\n}\nUser.make(\"u1\").id"
	assert.Equal(t, &StringVal{V: "u1"}, evalRawLast(t, src))
}

func TestImpl_StaticMethodCall_Unknown_Panics(t *testing.T) {
	src := "object User {\n  id: String,\n}\nUser.nope()"
	evalPanicExactly(t, src, "runtime error: User has no method 'nope'")
}
