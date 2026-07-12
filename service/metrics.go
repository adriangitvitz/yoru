package service

// Metrics integration (Sprint 34, T7): the auto /metrics endpoint and the
// `Metrics` middleware. Both reach the Metric effect provider through the
// interpreter's effect stack, so a handle(Metric) override is honored.

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
)

const routePatternKey contextKey = "route_pattern"

// metricCall invokes a method on the active Metric provider with the
// given args. Silently a no-op when no provider is installed — metrics
// must never take a request down.
func metricCall(interp *interpreter.Interpreter, method string, args ...interpreter.Value) {
	provider, ok := interp.ResolveEffectProvider("Metric")
	if !ok {
		return
	}
	obj, ok := provider.(*interpreter.ObjectVal)
	if !ok {
		return
	}
	fn, ok := obj.Fields[method].(*interpreter.BuiltinVal)
	if !ok {
		return
	}
	_, _ = fn.Fn(args)
}

func labelMap(pairs ...string) *interpreter.MapVal {
	m := &interpreter.MapVal{Entries: make(map[string]interpreter.Value)}
	for i := 0; i+1 < len(pairs); i += 2 {
		m.Entries[pairs[i]] = &interpreter.StringVal{V: pairs[i+1]}
		m.Order = append(m.Order, pairs[i])
	}
	return m
}

// MetricsMiddleware records requests_total{method,route,status} and
// request_duration_seconds{method,route} for every request.
//
// The route label is ALWAYS the matched route pattern (/users/:id), never
// the raw path — raw paths mint one series per URL and exhaust the
// cardinality cap. Unmatched requests are labeled route="unmatched".
//
// A panic from an inner handler is recorded as status=500 and re-panicked
// so an outer Recover middleware still produces the HTTP response.
func MetricsMiddleware(interp *interpreter.Interpreter) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pattern := "unmatched"
			r = r.WithContext(context.WithValue(r.Context(), routePatternKey, &pattern))
			rw := &responseWriter{ResponseWriter: w, status: 200}
			start := time.Now()

			defer func() {
				rec := recover()
				status := rw.status
				if rec != nil {
					status = 500
				}
				metricCall(interp, "inc",
					&interpreter.StringVal{V: "requests_total"},
					labelMap("method", r.Method, "route", pattern, "status", strconv.Itoa(status)))
				metricCall(interp, "observe",
					&interpreter.StringVal{V: "request_duration_seconds"},
					&interpreter.FloatVal{V: time.Since(start).Seconds()},
					labelMap("method", r.Method, "route", pattern))
				if rec != nil {
					panic(rec)
				}
			}()

			next.ServeHTTP(rw, r)
		})
	}
}

// stampRoutePattern records the matched pattern into the holder the
// Metrics middleware planted, if one is present.
func stampRoutePattern(r *http.Request, pattern string) {
	if holder, ok := r.Context().Value(routePatternKey).(*string); ok {
		*holder = pattern
	}
}

// serveMetrics renders the active Metric provider's exposition.
func serveMetrics(interp *interpreter.Interpreter, w http.ResponseWriter) {
	provider, ok := interp.ResolveEffectProvider("Metric")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	obj, isObj := provider.(*interpreter.ObjectVal)
	if !isObj {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	fn, isFn := obj.Fields["expose"].(*interpreter.BuiltinVal)
	if !isFn {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	out, err := fn.Fn(nil)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body := ""
	if s, isStr := out.(*interpreter.StringVal); isStr {
		body = s.V
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}
