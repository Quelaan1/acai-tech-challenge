package httpx

import (
	"net/http"

	"github.com/gorilla/mux"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Tracing returns middleware that starts a server span for each request,
// annotates it with HTTP attributes and the response status, and injects the
// span into the request context so downstream handlers can create child spans.
//
// Like Metrics, it should be attached with (*mux.Router).Use so the matched
// route template is available for the span name and attributes.
func Tracing(tracer trace.Tracer) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			route := routeTemplate(r)

			// Span name follows the HTTP convention of "METHOD /route".
			ctx, span := tracer.Start(r.Context(), r.Method+" "+route,
				trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(
					attribute.String("http.request.method", r.Method),
					attribute.String("http.route", route),
					attribute.String("url.path", r.URL.Path),
					attribute.String("url.scheme", scheme(r)),
				),
			)
			defer span.End()

			rec := newStatusRecorder(w)

			// Set the status in a defer so a panicking request (converted to a
			// 500 downstream) is still recorded as an error rather than looking
			// successful. The defers run LIFO, so this executes before End().
			defer func() {
				span.SetAttributes(attribute.Int("http.response.status_code", rec.status))
				if rec.status >= 500 {
					span.SetStatus(codes.Error, http.StatusText(rec.status))
				}
			}()

			next.ServeHTTP(rec, r.WithContext(ctx))
		})
	}
}

func scheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	return "http"
}
