package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckpoint_Labels_RoundTripAtEveryLevel(t *testing.T) {
	v := withLabels(&ObjectVal{TypeName: "Doc", Fields: map[string]Value{
		"body":  untrustedStr("page"),
		"email": privateStr("a@b"),
		"tags":  &ListVal{Elements: []Value{&StringVal{V: "clean"}, withLabels(&IntVal{V: 1}, LabelUntrusted)}},
	}}, LabelPrivate)

	raw, err := SnapshotValue(v)
	require.NoError(t, err)
	got, err := RestoreValue(raw)
	require.NoError(t, err)

	obj := got.(*ObjectVal)
	assert.Equal(t, LabelPrivate, obj.Labels())
	assert.Equal(t, LabelUntrusted, labelsOf(obj.Fields["body"]))
	assert.Equal(t, LabelPrivate, labelsOf(obj.Fields["email"]))
	tags := obj.Fields["tags"].(*ListVal)
	assert.Equal(t, Label(0), labelsOf(tags.Elements[0]))
	assert.Equal(t, LabelUntrusted, labelsOf(tags.Elements[1]))
}

func TestCheckpoint_UnlabelledSnapshot_IsByteIdenticalToTheLabelFreeFormat(t *testing.T) {
	raw, err := SnapshotValue(&ListVal{Elements: []Value{&StringVal{V: "a"}, &IntVal{V: 1}}})
	require.NoError(t, err)
	assert.Equal(t, `{"t":"List","items":[{"t":"String","val":"a"},{"t":"Int","val":1}]}`, string(raw))
}

func TestCheckpoint_SnapshotWrittenBeforeLabels_RestoresUnlabelled(t *testing.T) {
	got, err := RestoreValue([]byte(`{"t":"Object","name":"Doc","fields":{"body":{"t":"String","val":"x"}}}`))
	require.NoError(t, err)
	assert.Equal(t, Label(0), labelsOf(got))
}

func TestCheckpoint_UnknownLabelInSnapshot_FailsLoudly(t *testing.T) {
	_, err := RestoreValue([]byte(`{"t":"String","val":"x","labels":["secret"]}`))
	require.Error(t, err)
	assert.Equal(t, `malformed checkpoint: unknown label "secret"`, err.Error())
}

func TestCheckpoint_NonUTF8String_RoundTripsByteForByte(t *testing.T) {
	v := withLabels(&StringVal{V: "\x89PNG\r\n\x1a\n"}, LabelUntrusted)

	raw, err := SnapshotValue(v)
	require.NoError(t, err)
	got, err := RestoreValue(raw)
	require.NoError(t, err)

	assert.Equal(t, "\x89PNG\r\n\x1a\n", got.(*StringVal).V)
	assert.Equal(t, LabelUntrusted, labelsOf(got))
}

func TestCheckpoint_ValidUTF8String_FormatUnchanged(t *testing.T) {
	raw, err := SnapshotValue(&StringVal{V: "añil"})
	require.NoError(t, err)
	assert.Equal(t, `{"t":"String","val":"añil"}`, string(raw))
}
