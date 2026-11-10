package flow

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFlow_Lookup_DeclaredMethod(t *testing.T) {
	assert.Equal(t, Method{Sources: Untrusted, Sink: Egress}, Lookup("HTTP", "post"))
	assert.Equal(t, Method{Sources: Private}, Lookup("DB", "query"))
	assert.Equal(t, Method{Sources: Private, Sink: Write}, Lookup("DB", "exec"))
	assert.Equal(t, Method{Sources: Private | Untrusted}, Lookup("FS", "read"))
	assert.Equal(t, Method{Sink: Write}, Lookup("FS", "write"))
	assert.Equal(t, Method{Sources: Private}, Lookup("Cred", "identity_token"))
	assert.Equal(t, Method{Sources: Untrusted}, Lookup("Kafka", "read_message"))
	assert.Equal(t, Method{Sink: Egress}, Lookup("Kafka", "write_message"))
	assert.Equal(t, Method{Sources: Untrusted, Sink: Egress}, Lookup("Subprocess", "run"))
}

func TestFlow_Lookup_UndeclaredMethodOfKnownNamespace_UsesNamespaceDefault(t *testing.T) {
	assert.Equal(t, Method{Sources: Untrusted, Sink: Egress}, Lookup("HTTP", "patch"))
	assert.Equal(t, Method{Sources: Private | Untrusted, Sink: Write}, Lookup("FS", "truncate"))
}

func TestFlow_Lookup_UnknownNamespace_SourcesUntrustedAndIsNotASink(t *testing.T) {
	assert.Equal(t, Method{Sources: Untrusted}, Lookup("Widget", "echo"))
}

func TestFlow_Lookup_PureNamespacesSourceNothing(t *testing.T) {
	for _, ns := range []string{"JSON", "Crypto", "Time", "Clock", "Diff", "Fuzzy", "Path", "Metric", "Log", "Checkpoint"} {
		assert.Equal(t, Method{}, Lookup(ns, "anything"), ns)
	}
}

func TestFlow_NamespaceSummary_UnionsDefaultAndMethods(t *testing.T) {
	sources, sinks := Summary("HTTP")
	assert.Equal(t, Untrusted, sources)
	assert.True(t, sinks[Egress])

	sources, sinks = Summary("DB")
	assert.Equal(t, Private, sources)
	assert.True(t, sinks[Write])
	assert.False(t, sinks[Egress])

	sources, sinks = Summary("JSON")
	assert.Equal(t, Label(0), sources)
	assert.Empty(t, sinks)
}

func TestFlow_LabelNames_AreStableAndSorted(t *testing.T) {
	assert.Equal(t, []string(nil), Label(0).Names())
	assert.Equal(t, []string{"untrusted"}, Untrusted.Names())
	assert.Equal(t, []string{"private", "untrusted"}, (Untrusted | Private).Names())
}

func TestFlow_SinkNames(t *testing.T) {
	assert.Equal(t, "", None.String())
	assert.Equal(t, "write", Write.String())
	assert.Equal(t, "egress", Egress.String())
}

func TestFlow_Declared_DistinguishesExplicitFromFallback(t *testing.T) {
	assert.True(t, Declared("HTTP", "client"))
	assert.False(t, Declared("HTTP", "get"))
	assert.True(t, Declared("JSON", "encode"), "a pure namespace declares every method by its fallback")
	assert.False(t, Declared("Widget", "echo"))
}
