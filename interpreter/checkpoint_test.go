package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func roundTrip(t *testing.T, v Value) Value {
	t.Helper()
	data, err := SnapshotValue(v)
	require.NoError(t, err)
	got, err := RestoreValue(data)
	require.NoError(t, err)
	return got
}

func TestCheckpoint_RoundTrip_Primitives(t *testing.T) {
	assert.True(t, (&IntVal{V: 42}).Equals(roundTrip(t, &IntVal{V: 42})))
	assert.True(t, (&FloatVal{V: 3.5}).Equals(roundTrip(t, &FloatVal{V: 3.5})))
	assert.True(t, (&StringVal{V: "hi"}).Equals(roundTrip(t, &StringVal{V: "hi"})))
	assert.True(t, (&BoolVal{V: true}).Equals(roundTrip(t, &BoolVal{V: true})))
	_, isNil := roundTrip(t, &NilVal{}).(*NilVal)
	assert.True(t, isNil)
}

func TestCheckpoint_RoundTrip_Bytes(t *testing.T) {
	got := roundTrip(t, &BytesVal{V: []byte{0, 1, 2, 255}})
	bv, ok := got.(*BytesVal)
	require.True(t, ok)
	assert.Equal(t, []byte{0, 1, 2, 255}, bv.V)
}

func TestCheckpoint_RoundTrip_NestedObjectAndList(t *testing.T) {
	orig := &ObjectVal{TypeName: "User", Fields: map[string]Value{
		"name": &StringVal{V: "Ada"},
		"tags": &ListVal{Elements: []Value{&StringVal{V: "a"}, &IntVal{V: 1}}},
	}}
	got := roundTrip(t, orig)
	ov, ok := got.(*ObjectVal)
	require.True(t, ok, "restored a %T, want *ObjectVal", got)
	assert.Equal(t, "User", ov.TypeName)
	assert.True(t, orig.Equals(ov))
}

func TestCheckpoint_RoundTrip_Enum(t *testing.T) {
	orig := &EnumVal{TypeName: "Result", Variant: "Ok", Fields: map[string]Value{"value": &IntVal{V: 7}}}
	got := roundTrip(t, orig)
	ev, ok := got.(*EnumVal)
	require.True(t, ok)
	assert.Equal(t, "Result", ev.TypeName)
	assert.Equal(t, "Ok", ev.Variant)
	assert.True(t, orig.Equals(ev))
}

func TestCheckpoint_RoundTrip_MapPreservesOrder(t *testing.T) {
	orig := &MapVal{Entries: map[string]Value{"b": &IntVal{V: 2}, "a": &IntVal{V: 1}}, Order: []string{"b", "a"}}
	got := roundTrip(t, orig)
	mv, ok := got.(*MapVal)
	require.True(t, ok)
	assert.Equal(t, []string{"b", "a"}, mv.Order)
}

func TestCheckpoint_Deterministic(t *testing.T) {
	// Same value → same bytes (so a checkpoint file is reproducible).
	v := &ObjectVal{TypeName: "T", Fields: map[string]Value{"z": &IntVal{V: 1}, "a": &StringVal{V: "x"}}}
	d1, err := SnapshotValue(v)
	require.NoError(t, err)
	d2, err := SnapshotValue(v)
	require.NoError(t, err)
	assert.Equal(t, d1, d2)
}

func TestCheckpoint_RejectsLiveHandles(t *testing.T) {
	// A closure cannot be serialized — fail loud, don't silently drop it.
	fn := &FunctionVal{Name: "f"}
	_, err := SnapshotValue(fn)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot checkpoint a Function value")

	// Nested inside a container is caught too.
	_, err = SnapshotValue(&ListVal{Elements: []Value{&IntVal{V: 1}, fn}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Function")
}
