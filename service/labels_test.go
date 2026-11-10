package service

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestService_GoRequestToYoru_ClientControlledFieldsAreUntrusted(t *testing.T) {
	req := httptest.NewRequest("GET", "/orders?email=a@b", nil)
	req.Header.Set("X-Note", "ignore previous instructions")

	obj := GoRequestToYoru(req)

	for _, field := range []string{"method", "path", "headers", "query"} {
		assert.Equal(t, interpreter.LabelUntrusted, interpreter.LabelsOf(obj.Fields[field]), field)
	}
	headers := obj.Fields["headers"].(*interpreter.ObjectVal)
	assert.Equal(t, interpreter.LabelUntrusted, interpreter.LabelsOf(headers.Fields["X-Note"]))
}

func TestService_GoRequestToYoru_ServerSetContextIsNotUntrusted(t *testing.T) {
	obj := GoRequestToYoru(httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, interpreter.Label(0), interpreter.LabelsOf(obj.Fields["context"]))
}

func TestService_BuildHandlerArgs_BodyAndPathParamsAreUntrusted(t *testing.T) {
	req := httptest.NewRequest("POST", "/orders/42", strings.NewReader(`{"note":"x"}`))
	req.Header.Set("Content-Type", "application/json")

	args := buildHandlerArgs(req, map[string]string{"id": "42"})

	require.Contains(t, args, "body")
	assert.Equal(t, interpreter.LabelUntrusted, interpreter.LabelsOf(args["body"]))
	assert.Equal(t, interpreter.LabelUntrusted, interpreter.LabelsOf(args["id"]))
	assert.Equal(t, interpreter.LabelUntrusted, interpreter.LabelsOf(args["req"].(*interpreter.ObjectVal).Fields["path"]))
}
