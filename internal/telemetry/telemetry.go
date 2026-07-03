// Package telemetry wires up the OpenTelemetry providers for the application.
//
// The configuration is intentionally minimal: both metrics and traces are
// exported to stdout using OpenTelemetry's first-party stdout exporters (no
// third-party dependencies). Metrics are flushed periodically; traces are
// printed per span. The interesting part lives in the httpx middleware, which
// is where individual metrics and spans are captured.
package telemetry

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// metricInterval is how often collected metrics are flushed to stdout.
const metricInterval = 30 * time.Second

// Telemetry owns the configured OpenTelemetry providers.
type Telemetry struct {
	meterProvider  *sdkmetric.MeterProvider
	tracerProvider *sdktrace.TracerProvider
}

// Setup configures stdout-backed metric and trace providers, registers them as
// the global OpenTelemetry providers, and installs the W3C trace-context
// propagator. Call Shutdown on exit to flush.
func Setup() (*Telemetry, error) {
	// Metrics: a periodic reader flushes the collected metrics to stdout every
	// metricInterval (and once more on Shutdown).
	metricExporter, err := stdoutmetric.New()
	if err != nil {
		return nil, fmt.Errorf("telemetry: create stdout metric exporter: %w", err)
	}
	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(metricInterval))),
	)

	// Traces: WithSyncer flushes each span immediately so output is easy to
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

	return &Telemetry{meterProvider: meterProvider, tracerProvider: tracerProvider}, nil
}

// Shutdown flushes and stops the providers.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	err := t.meterProvider.Shutdown(ctx)
	if terr := t.tracerProvider.Shutdown(ctx); terr != nil && err == nil {
		err = terr
	}
	return err
}
