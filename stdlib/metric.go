package stdlib

// MetricProvider implements the Metric effect namespace (Sprint 34, T6):
// counters, gauges, and histograms with Prometheus text exposition.
//
//	Metric.inc(name)                  — counter +1
//	Metric.inc(name, labels)          — labeled counter +1
//	Metric.gauge_set(name, v, labels?) — gauge set
//	Metric.observe(name, v, labels?)  — histogram observation
//	Metric.expose() -> String         — Prometheus text format
//
// The exposition output is deterministic (names and series sorted) and
// byte-pinned by tests: the format is API. Zero external dependencies.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/adriangitvitz/yoru/interpreter"
)

// DefaultMaxSeriesPerMetric guards against the classic unbounded-label
// production incident: one metric exploding into millions of series.
const DefaultMaxSeriesPerMetric = 1000

// defBuckets are the Prometheus default histogram buckets.
var defBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

var (
	reMetricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	reLabelKey   = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

type metricSeries struct {
	labels map[string]string
	value  float64  // counter / gauge
	counts []uint64 // histogram: per-bucket (non-cumulative)
	inf    uint64   // histogram: observations above the last bucket
	sum    float64
	count  uint64
}

type metricFamily struct {
	kind      string // "counter" | "gauge" | "histogram"
	labelKeys []string
	series    map[string]*metricSeries
}

// MetricProvider is safe for concurrent use from any number of actors.
type MetricProvider struct {
	mu                 sync.Mutex
	families           map[string]*metricFamily
	MaxSeriesPerMetric int
}

func NewMetricProvider() *MetricProvider {
	return &MetricProvider{
		families:           make(map[string]*metricFamily),
		MaxSeriesPerMetric: DefaultMaxSeriesPerMetric,
	}
}

func (p *MetricProvider) EffectName() string { return "Metric" }

func metricErr(kind, message string) interpreter.Value {
	return interpreter.MakeErrResult(kind, message)
}

// parseLabels validates and extracts an optional labels Map argument.
func parseLabels(args []interpreter.Value, idx int) (map[string]string, interpreter.Value) {
	if len(args) <= idx {
		return nil, nil
	}
	if _, isNil := args[idx].(*interpreter.NilVal); isNil {
		return nil, nil
	}
	m, ok := args[idx].(*interpreter.MapVal)
	if !ok {
		return nil, metricErr("metric_invalid_name", "labels must be a Map[String, String]")
	}
	out := make(map[string]string, len(m.Entries))
	for k, v := range m.Entries {
		if !reLabelKey.MatchString(k) {
			return nil, metricErr("metric_invalid_name", "invalid label key: "+k)
		}
		s, ok := v.(*interpreter.StringVal)
		if !ok {
			return nil, metricErr("metric_invalid_name", "label values must be Strings")
		}
		out[k] = s.V
	}
	return out, nil
}

func numArg(v interpreter.Value) (float64, bool) {
	switch n := v.(type) {
	case *interpreter.IntVal:
		return float64(n.V), true
	case *interpreter.FloatVal:
		return n.V, true
	}
	return 0, false
}

// record locates (or creates) the series for name+labels under kind,
// enforcing name validity, kind/label-key consistency, and the
// cardinality cap. Returns an error VALUE (Result.Err), not a Go error.
func (p *MetricProvider) record(kind, name string, labels map[string]string, apply func(*metricSeries)) interpreter.Value {
	if !reMetricName.MatchString(name) {
		return metricErr("metric_invalid_name", "invalid metric name: "+name)
	}

	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	p.mu.Lock()
	defer p.mu.Unlock()

	fam := p.families[name]
	if fam == nil {
		fam = &metricFamily{kind: kind, labelKeys: keys, series: make(map[string]*metricSeries)}
		p.families[name] = fam
	}
	if fam.kind != kind {
		return metricErr("metric_kind_mismatch",
			fmt.Sprintf("metric '%s' is a %s, used as a %s", name, fam.kind, kind))
	}
	if !equalStrings(fam.labelKeys, keys) {
		return metricErr("metric_label_mismatch",
			fmt.Sprintf("metric '%s' was registered with labels %v, got %v", name, fam.labelKeys, keys))
	}

	seriesKey := canonicalLabels(keys, labels)
	s := fam.series[seriesKey]
	if s == nil {
		max := p.MaxSeriesPerMetric
		if max <= 0 {
			max = DefaultMaxSeriesPerMetric
		}
		if len(fam.series) >= max {
			return metricErr("metric_cardinality_exceeded",
				fmt.Sprintf("metric '%s' exceeds %d series — unbounded label values?", name, max))
		}
		s = &metricSeries{labels: labels}
		if kind == "histogram" {
			s.counts = make([]uint64, len(defBuckets))
		}
		fam.series[seriesKey] = s
	}
	apply(s)
	return nil
}

func (p *MetricProvider) Methods() map[string]interpreter.Value {
	return map[string]interpreter.Value{
		"inc": &interpreter.BuiltinVal{Name: "Metric.inc", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) < 1 {
				return nil, fmt.Errorf("Metric.inc(name, labels?) requires a name")
			}
			name, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("Metric.inc name must be a String")
			}
			labels, errVal := parseLabels(args, 1)
			if errVal != nil {
				return errVal, nil
			}
			if errVal := p.record("counter", name.V, labels, func(s *metricSeries) { s.value++ }); errVal != nil {
				return errVal, nil
			}
			return &interpreter.NilVal{}, nil
		}},
		"gauge_set": &interpreter.BuiltinVal{Name: "Metric.gauge_set", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) < 2 {
				return nil, fmt.Errorf("Metric.gauge_set(name, value, labels?) requires name and value")
			}
			name, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("Metric.gauge_set name must be a String")
			}
			v, ok := numArg(args[1])
			if !ok {
				return nil, fmt.Errorf("Metric.gauge_set value must be Int or Float")
			}
			labels, errVal := parseLabels(args, 2)
			if errVal != nil {
				return errVal, nil
			}
			if errVal := p.record("gauge", name.V, labels, func(s *metricSeries) { s.value = v }); errVal != nil {
				return errVal, nil
			}
			return &interpreter.NilVal{}, nil
		}},
		"observe": &interpreter.BuiltinVal{Name: "Metric.observe", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) < 2 {
				return nil, fmt.Errorf("Metric.observe(name, value, labels?) requires name and value")
			}
			name, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("Metric.observe name must be a String")
			}
			v, ok := numArg(args[1])
			if !ok {
				return nil, fmt.Errorf("Metric.observe value must be Int or Float")
			}
			if v < 0 {
				return metricErr("metric_negative_observation",
					fmt.Sprintf("histogram '%s' cannot observe negative value %g", name.V, v)), nil
			}
			labels, errVal := parseLabels(args, 2)
			if errVal != nil {
				return errVal, nil
			}
			errVal2 := p.record("histogram", name.V, labels, func(s *metricSeries) {
				placed := false
				for i, bound := range defBuckets {
					if v <= bound {
						s.counts[i]++
						placed = true
						break
					}
				}
				if !placed {
					s.inf++
				}
				s.sum += v
				s.count++
			})
			if errVal2 != nil {
				return errVal2, nil
			}
			return &interpreter.NilVal{}, nil
		}},
		"expose": &interpreter.BuiltinVal{Name: "Metric.expose", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			return &interpreter.StringVal{V: p.Expose()}, nil
		}},
	}
}

// Expose renders the registry in Prometheus text exposition format,
// deterministically sorted. Exported so the service /metrics endpoint
// (T7) can scrape without going through the interpreter.
func (p *MetricProvider) Expose() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	names := make([]string, 0, len(p.families))
	for n := range p.families {
		names = append(names, n)
	}
	sort.Strings(names)

	var b strings.Builder
	for _, name := range names {
		fam := p.families[name]
		fmt.Fprintf(&b, "# TYPE %s %s\n", name, fam.kind)

		seriesKeys := make([]string, 0, len(fam.series))
		for k := range fam.series {
			seriesKeys = append(seriesKeys, k)
		}
		sort.Strings(seriesKeys)

		for _, sk := range seriesKeys {
			s := fam.series[sk]
			switch fam.kind {
			case "histogram":
				var cum uint64
				for i, bound := range defBuckets {
					cum += s.counts[i]
					fmt.Fprintf(&b, "%s_bucket%s %d\n", name,
						labelString(fam.labelKeys, s.labels, "le", formatFloat(bound)), cum)
				}
				cum += s.inf
				fmt.Fprintf(&b, "%s_bucket%s %d\n", name,
					labelString(fam.labelKeys, s.labels, "le", "+Inf"), cum)
				fmt.Fprintf(&b, "%s_sum%s %s\n", name,
					labelString(fam.labelKeys, s.labels, "", ""), formatFloat(s.sum))
				fmt.Fprintf(&b, "%s_count%s %d\n", name,
					labelString(fam.labelKeys, s.labels, "", ""), s.count)
			default:
				fmt.Fprintf(&b, "%s%s %s\n", name,
					labelString(fam.labelKeys, s.labels, "", ""), formatFloat(s.value))
			}
		}
	}
	return b.String()
}

// labelString renders {k="v",...} with keys in registration order plus an
// optional extra label (le for histogram buckets). Empty → "".
func labelString(keys []string, labels map[string]string, extraKey, extraVal string) string {
	if len(keys) == 0 && extraKey == "" {
		return ""
	}
	var parts []string
	for _, k := range keys {
		// %q escapes backslash, quote, and newline — exactly the
		// exposition format's label escaping rules.
		parts = append(parts, fmt.Sprintf("%s=%q", k, labels[k]))
	}
	if extraKey != "" {
		// Bucket bounds are pre-formatted (no escaping needed).
		parts = append(parts, extraKey+`="`+extraVal+`"`)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func canonicalLabels(sortedKeys []string, labels map[string]string) string {
	var b strings.Builder
	for _, k := range sortedKeys {
		b.WriteString(k)
		b.WriteByte(1)
		b.WriteString(labels[k])
		b.WriteByte(2)
	}
	return b.String()
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
