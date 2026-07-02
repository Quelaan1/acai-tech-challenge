// Package telemetry wires up the OpenTelemetry providers for the application.
//
// The configuration is intentionally minimal: metrics are exported via a
// Prometheus /metrics endpoint (pull-based, scraped on demand) and traces are
// printed to stdout. The interesting part lives in the httpx middleware, which
// is where individual metrics and spans are captured.
package telemetry

import (
	"context"
	"fmt"
	"net/http"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Telemetry holds the configured providers and the handler that exposes metrics
// in Prometheus format.
type Telemetry struct {
	meterProvider  *sdkmetric.MeterProvider
	tracerProvider *sdktrace.TracerProvider

	// MetricsHandler serves collected metrics in the Prometheus text format.
	// Mount it at /metrics.
	MetricsHandler http.Handler
}

// Setup configures a Prometheus-backed MeterProvider and a stdout-backed
// TracerProvider, registers them as the global OpenTelemetry providers, and
// installs the W3C trace-context propagator. Call Shutdown on exit to flush.
func Setup() (*Telemetry, error) {
	// The Prometheus exporter is itself a metric.Reader and is scraped on
	// demand, so no periodic reader is required.
	promExporter, err := otelprom.New()
	if err != nil {
		return nil, fmt.Errorf("telemetry: create prometheus exporter: %w", err)
	}
	meterProvider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(promExporter))

	// A stdout exporter keeps the demo self-contained — spans print to the
	// console. WithSyncer flushes each span immediately so output is easy to
	// follow (a batcher would be used in production).
	traceExporter, err := stdouttrace.New(stdouttrace.WithPrettyPrint())
	if err != nil {
		return nil, fmt.Errorf("telemetry: create stdout trace exporter: %w", err)
	}
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(traceExporter))

	otel.SetMeterProvider(meterProvider)
	otel.SetTracerProvider(tracerProvider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return &Telemetry{
		meterProvider:  meterProvider,
		tracerProvider: tracerProvider,
		MetricsHandler: promhttp.Handler(),
	}, nil
}

// Shutdown flushes and stops the providers.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	err := t.meterProvider.Shutdown(ctx)
	if terr := t.tracerProvider.Shutdown(ctx); terr != nil && err == nil {
		err = terr
	}
	return err
}
