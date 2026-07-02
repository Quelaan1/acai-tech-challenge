package httpx

import (
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Metrics returns middleware that records OpenTelemetry metrics for every HTTP
// request:
//
//   - http.server.requests          — counter, total requests handled
//   - http.server.request.duration  — histogram of request latency in seconds
//   - http.server.errors            — counter of 5xx responses (error rate)
//
// Each measurement is labelled with the HTTP method, the matched route template
// (bounded cardinality), and the response status code, so request rate, latency
// and error rate can be sliced by endpoint.
//
// It must be attached with (*mux.Router).Use so it runs after routing, which is
// what makes the matched route template available.
func Metrics(meter metric.Meter) (mux.MiddlewareFunc, error) {
	reqCount, err := meter.Int64Counter(
		"http.server.requests",
		metric.WithDescription("Total number of HTTP requests handled."),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return nil, err
	}

	reqDuration, err := meter.Float64Histogram(
		"http.server.request.duration",
		metric.WithDescription("Duration of HTTP requests in seconds."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
	)
	if err != nil {
		return nil, err
	}

	errCount, err := meter.Int64Counter(
		"http.server.errors",
		metric.WithDescription("Total number of HTTP requests that resulted in a 5xx response."),
		metric.WithUnit("{error}"),
	)
	if err != nil {
		return nil, err
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := newStatusRecorder(w)

			// Record in a defer so the measurement is still captured if a
			// downstream handler panics and unwinds through this middleware.
			defer func() {
				attrs := metric.WithAttributes(
					attribute.String("http.request.method", r.Method),
					attribute.String("http.route", routeTemplate(r)),
					attribute.Int("http.response.status_code", rec.status),
				)

				reqCount.Add(r.Context(), 1, attrs)
				reqDuration.Record(r.Context(), time.Since(start).Seconds(), attrs)
				if rec.status >= 500 {
					errCount.Add(r.Context(), 1, attrs)
				}
			}()

			next.ServeHTTP(rec, r)
		})
	}, nil
}
