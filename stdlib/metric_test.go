package stdlib

// Metric effect provider tests (Sprint 34, T6). The Prometheus text
// exposition output is golden-string tested — the format IS the API.
// Concurrency tests are the heart of this provider: a metrics registry
// that loses increments under load is worse than no metrics at all.

import (
	"fmt"
	"sync"
	"testing"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func metricInterp(t *testing.T) (*interpreter.Interpreter, *MetricProvider) {
	t.Helper()
	interp := interpreter.NewInterpreter()
	p := NewMetricProvider()
	interp.InstallProvider(p)
	return interp, p
}

func TestMetric_Counter_IncrementAndExpose_GoldenFormat(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `
Metric.inc("requests_total")
Metric.inc("requests_total")
Metric.inc("requests_total")
Metric.expose()
`)
	got := v.(*interpreter.StringVal).V
	want := "# TYPE requests_total counter\nrequests_total 3\n"
	assert.Equal(t, want, got, "exposition format is API — byte-exact")
}

func TestMetric_Counter_LabeledSeries_SortedDeterministically(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `
Metric.inc("hits", Map.of("route", "/b"))
Metric.inc("hits", Map.of("route", "/a"))
Metric.inc("hits", Map.of("route", "/a"))
Metric.expose()
`)
	got := v.(*interpreter.StringVal).V
	want := "# TYPE hits counter\n" +
		"hits{route=\"/a\"} 2\n" +
		"hits{route=\"/b\"} 1\n"
	assert.Equal(t, want, got, "series must be sorted for scrape-diff stability")
}

func TestMetric_Gauge_SetOverwrites(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `
Metric.gauge_set("queue_depth", 7)
Metric.gauge_set("queue_depth", 3)
Metric.expose()
`)
	got := v.(*interpreter.StringVal).V
	want := "# TYPE queue_depth gauge\nqueue_depth 3\n"
	assert.Equal(t, want, got)
}

func TestMetric_Histogram_BucketsSumCount_GoldenFormat(t *testing.T) {
	interp, _ := metricInterp(t)
	// Binary-exact observations (0.25, 0.5, 20.0) keep the _sum line
	// deterministic — float-dust would make the golden string flaky.
	v := evalLast(t, interp, `
Metric.observe("latency_seconds", 0.25)
Metric.observe("latency_seconds", 0.5)
Metric.observe("latency_seconds", 20.0)
Metric.expose()
`)
	got := v.(*interpreter.StringVal).V
	want := "# TYPE latency_seconds histogram\n" +
		"latency_seconds_bucket{le=\"0.005\"} 0\n" +
		"latency_seconds_bucket{le=\"0.01\"} 0\n" +
		"latency_seconds_bucket{le=\"0.025\"} 0\n" +
		"latency_seconds_bucket{le=\"0.05\"} 0\n" +
		"latency_seconds_bucket{le=\"0.1\"} 0\n" +
		"latency_seconds_bucket{le=\"0.25\"} 1\n" +
		"latency_seconds_bucket{le=\"0.5\"} 2\n" +
		"latency_seconds_bucket{le=\"1\"} 2\n" +
		"latency_seconds_bucket{le=\"2.5\"} 2\n" +
		"latency_seconds_bucket{le=\"5\"} 2\n" +
		"latency_seconds_bucket{le=\"10\"} 2\n" +
		"latency_seconds_bucket{le=\"+Inf\"} 3\n" +
		"latency_seconds_sum 20.75\n" +
		"latency_seconds_count 3\n"
	assert.Equal(t, want, got, "cumulative buckets, +Inf == count")
}

func TestMetric_LabelValueEscaping(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `
Metric.inc("odd", Map.of("q", "say \"hi\"\nplease\\now"))
Metric.expose()
`)
	got := v.(*interpreter.StringVal).V
	assert.Contains(t, got, `odd{q="say \"hi\"\nplease\\now"} 1`,
		"quotes, newlines and backslashes must be escaped per exposition spec")
}

func TestMetric_InvalidName_metric_invalid_name(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `Metric.inc("bad-name-with-dashes")`)
	assert.Equal(t, "metric_invalid_name", resultErrKind(t, v))
}

func TestMetric_InvalidLabelKey_metric_invalid_name(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `Metric.inc("ok_name", Map.of("bad-key", "v"))`)
	assert.Equal(t, "metric_invalid_name", resultErrKind(t, v))
}

func TestMetric_NegativeObservation_metric_negative_observation(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `Metric.observe("latency_seconds", -0.5)`)
	assert.Equal(t, "metric_negative_observation", resultErrKind(t, v))
}

func TestMetric_LabelKeysMismatch_metric_label_mismatch(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `
Metric.inc("traffic", Map.of("route", "/a"))
Metric.inc("traffic", Map.of("method", "GET"))
`)
	assert.Equal(t, "metric_label_mismatch", resultErrKind(t, v))
}

func TestMetric_KindMismatch_metric_kind_mismatch(t *testing.T) {
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `
Metric.inc("confused")
Metric.gauge_set("confused", 5)
`)
	assert.Equal(t, "metric_kind_mismatch", resultErrKind(t, v))
}

func TestMetric_CardinalityCap_metric_cardinality_exceeded(t *testing.T) {
	interp := interpreter.NewInterpreter()
	p := NewMetricProvider()
	p.MaxSeriesPerMetric = 3
	interp.InstallProvider(p)

	src := `
Metric.inc("burst", Map.of("id", "a"))
Metric.inc("burst", Map.of("id", "b"))
Metric.inc("burst", Map.of("id", "c"))
Metric.inc("burst", Map.of("id", "d"))
`
	v := evalLast(t, interp, src)
	assert.Equal(t, "metric_cardinality_exceeded", resultErrKind(t, v))

	// Existing series keep working — only NEW series are refused.
	v = evalLast(t, interp, `Metric.inc("burst", Map.of("id", "a"))`)
	_, isErr := v.(*interpreter.EnumVal)
	assert.False(t, isErr && v.(*interpreter.EnumVal).Variant == "Err",
		"existing series must keep accepting increments")
}

func TestMetric_ConcurrentIncrements_ExactTotal(t *testing.T) {
	_, p := metricInterp(t)
	inc := p.Methods()["inc"].(*interpreter.BuiltinVal)

	const workers = 8
	const perWorker = 500
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				_, err := inc.Fn([]interpreter.Value{&interpreter.StringVal{V: "contended_total"}})
				if err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()

	expose := p.Methods()["expose"].(*interpreter.BuiltinVal)
	out, err := expose.Fn(nil)
	require.NoError(t, err)
	assert.Contains(t, out.(*interpreter.StringVal).V,
		fmt.Sprintf("contended_total %d", workers*perWorker),
		"no increment may be lost under contention")
}

func TestMetric_ConcurrentObserveWhileExposing_RaceClean(t *testing.T) {
	_, p := metricInterp(t)
	observe := p.Methods()["observe"].(*interpreter.BuiltinVal)
	expose := p.Methods()["expose"].(*interpreter.BuiltinVal)

	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_, _ = observe.Fn([]interpreter.Value{
					&interpreter.StringVal{V: "scraped_seconds"},
					&interpreter.FloatVal{V: 0.1},
				})
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_, _ = expose.Fn(nil)
		}
	}()
	wg.Wait()

	out, err := expose.Fn(nil)
	require.NoError(t, err)
	assert.Contains(t, out.(*interpreter.StringVal).V, "scraped_seconds_count 800")
}

func TestMetric_InstalledByInstallAll(t *testing.T) {
	interp := installAllInterp(t)
	v := evalLast(t, interp, `
Metric.inc("boot_total")
Metric.expose()
`)
	assert.Contains(t, v.(*interpreter.StringVal).V, "boot_total 1")
}

func TestMetric_HandleSwap_MockProviderReceivesCalls(t *testing.T) {
	// Effect-testing parity: handle(Metric) swaps the provider, same as
	// Log/HTTP/DB. The mock records calls instead of aggregating.
	interp, _ := metricInterp(t)
	v := evalLast(t, interp, `
let recorded = handle(Metric) {
  using: MockMetrics {
    inc: fn(name: String) -> String { "mock saw " + name }
  }
} in {
  Metric.inc("real_total")
}
recorded
`)
	assert.Equal(t, "mock saw real_total", v.(*interpreter.StringVal).V)
}
