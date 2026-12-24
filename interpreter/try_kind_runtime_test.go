package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTry_ErrOutOfOptionFunction_Panics(t *testing.T) {
	src := "fn f() -> Option[Int] {\n  let v = parse_int(\"x\")?\n  Some(v)\n}\nf()"
	evalPanicExactly(t, src, "runtime error: '?' cannot propagate Err out of 'f' (it returns Option[Int]): parse_failed: cannot convert \"x\" to Int")
}

func TestTry_NoneOutOfResultFunction_Panics(t *testing.T) {
	src := "fn f() -> Result[Int, Error] {\n  let v = None?\n  Ok(v)\n}\nf()"
	evalPanicExactly(t, src, "runtime error: '?' cannot propagate None out of 'f' (it returns Result[Int, Error])")
}

func TestTry_ErrOutOfResultFunction_StillPropagates(t *testing.T) {
	src := "fn f() -> Result[Int, Error] {\n  let v = parse_int(\"x\")?\n  Ok(v)\n}\nf()"
	assert.Contains(t, evalRawLast(t, src).Inspect(), "Result.Err")
}

func TestTry_NoneOutOfOptionFunction_StillPropagates(t *testing.T) {
	src := "fn f() -> Option[Int] {\n  let v = None?\n  Some(v)\n}\nf()"
	assert.Equal(t, "Option.None", evalRawLast(t, src).Inspect())
}
