package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOk_WithResultErr_Is500WithKindOnly(t *testing.T) {
	v, err := NewInterpreter().EvalSourceRaw(`ok(Err(Error { kind: "db_query_failed", message: "secret table missing" }))`)
	require.NoError(t, err)
	assert.Equal(t, `Response(500,  { error: db_query_failed })`, v.LastValue.Inspect())
}

func TestCreated_WithResultOk_UnwrapsTheValue(t *testing.T) {
	v, err := NewInterpreter().EvalSourceRaw(`created(Ok(7))`)
	require.NoError(t, err)
	assert.Equal(t, `Response(201, 7)`, v.LastValue.Inspect())
}
