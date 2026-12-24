package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const statusDecl = "enum Status {\n  Active(score: Int)\n  Pending\n  Inactive(reason: String)\n}\n"

func TestEnum_UnknownVariant_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"Status.Nope", "runtime error: enum 'Status' has no variant 'Nope'")
}

func TestEnum_UnknownVariantCall_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"Status.Nope(1)", "runtime error: enum 'Status' has no variant 'Nope'")
}

func TestEnum_UnknownField_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"Status.Active(points: 1)", "runtime error: variant 'Status.Active' has no field 'points'")
}

func TestEnum_MissingField_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"Status.Active()", "runtime error: variant 'Status.Active' is missing field 'score'")
}

func TestEnum_BareVariantWithFields_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"Status.Active", "runtime error: variant 'Status.Active' is missing field 'score'")
}

func TestEnum_WrongFieldType_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"Status.Active(score: \"hi\")", "runtime error: field 'score' of 'Status.Active': expected Int, got String")
}

func TestEnum_TooManyPositionalFields_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"Status.Pending(1)", "runtime error: variant 'Status.Pending' expects 0 fields, got 1")
}

func TestEnum_PositionalConstruction_Works(t *testing.T) {
	assert.Equal(t, "Status.Active(score: 7)", evalRawLast(t, statusDecl+"Status.Active(7)").Inspect())
}

func TestMatch_NonBoolGuard_Panics(t *testing.T) {
	evalPanicExactly(t, "match 1 {\n  x if x => \"weird\"\n  _ => \"other\"\n}", "runtime error: match guard must be Bool, got Int")
}

func TestMatch_PatternBindsMoreFieldsThanVariant_Panics(t *testing.T) {
	evalPanicExactly(t, statusDecl+"match Status.Active(score: 1) {\n  Active(a, b) => \"two\"\n  _ => \"o\"\n}",
		"runtime error: pattern 'Active' binds 2 fields but variant 'Status.Active' has 1")
}

func TestMatch_ResultPatterns_StillBind(t *testing.T) {
	assert.Equal(t, &IntVal{V: 3}, evalRawLast(t, "match Result.Ok(3) {\n  Ok(v) => v\n  Err(e) => 0\n}"))
}
