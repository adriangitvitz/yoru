package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParser_Pipeline_UnknownStage_IsSingleError(t *testing.T) {
	errs := parseErrors(t, "pipeline P {\n  source: [1]\n  |> transfrom: fn(x: Int) -> Int { x }\n  |> sink: Collector.collect()\n}")
	assert.Equal(t, []string{"pipeline 'P': unknown stage 'transfrom' (line 3, col 6) — use source, transform, partition, sink, on_error, back_pressure, checkpoint or effect"}, errs)
}

func TestParser_Pipeline_UnexpectedToken_IsError(t *testing.T) {
	errs := parseErrors(t, "pipeline P {\n  source: [1]\n  42\n}")
	assert.Equal(t, []string{"pipeline 'P': unexpected INT_LIT '42' (line 3, col 3)"}, errs)
}
