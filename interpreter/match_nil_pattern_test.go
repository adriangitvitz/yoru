package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const nilMatcher = "fn f(x) {\n  match x {\n    nil => \"none\",\n    v => \"some\"\n  }\n}\n"

func TestMatch_NilPattern_MatchesNil(t *testing.T) {
	assert.Equal(t, "none", evalOK(t, nilMatcher+"f(nil)").(*StringVal).V)
}

func TestMatch_NilPattern_DoesNotBindOtherValues(t *testing.T) {
	assert.Equal(t, "some", evalOK(t, nilMatcher+"f(1)").(*StringVal).V)
}

func TestMatch_NilPattern_DoesNotMatchObjects(t *testing.T) {
	assert.Equal(t, "some", evalOK(t, nilMatcher+"f({ a: 1 })").(*StringVal).V)
}
