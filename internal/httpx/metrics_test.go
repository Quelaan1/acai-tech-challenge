package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestMetrics(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

	mw, err := Metrics(provider.Meter("test"))
	if err != nil {
		t.Fatalf("Metrics() error: %v", err)
	}

	router := mux.NewRouter()
	router.Use(mw)
	router.HandleFunc("/hello/{name}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	router.HandleFunc("/boom", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	// Two hits to the parameterised route (different ids) and one 5xx.
	for _, path := range []string{"/hello/world", "/hello/there", "/boom"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}

	reqTotal, reqByRoute := sumCounter(t, rm, "http.server.requests")
	if reqTotal != 3 {
		t.Errorf("total requests = %d, want 3", reqTotal)
	}
	// Both /hello/world and /hello/there must collapse into one route series,
	// proving raw path ids are not leaking into label cardinality.
	if got := reqByRoute["/hello/{name}"]; got != 2 {
		t.Errorf("requests for /hello/{name} = %d, want 2 (routes: %v)", got, reqByRoute)
	}
	if got := reqByRoute["/boom"]; got != 1 {
		t.Errorf("requests for /boom = %d, want 1", got)
	}

	errTotal, _ := sumCounter(t, rm, "http.server.errors")
	if errTotal != 1 {
		t.Errorf("total errors = %d, want 1 (only /boom is 5xx)", errTotal)
	}

	if count := histogramCount(t, rm, "http.server.request.duration"); count != 3 {
		t.Errorf("duration histogram count = %d, want 3", count)
	}
}

// TestMetrics_PanickingRequest verifies that a request whose handler panics is
// still counted (as a 5xx) when Recovery is placed innermost — the production
// middleware ordering.
func TestMetrics_PanickingRequest(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))

	mw, err := Metrics(provider.Meter("test"))
	if err != nil {
		t.Fatalf("Metrics() error: %v", err)
	}

	router := mux.NewRouter()
	// Metrics outside, Recovery innermost — the same order as cmd/server/main.go.
	router.Use(mw, Recovery())
	router.HandleFunc("/panic", func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect: %v", err)
	}

	reqTotal, byRoute := sumCounter(t, rm, "http.server.requests")
	if reqTotal != 1 || byRoute["/panic"] != 1 {
		t.Errorf("requests = %d (routes %v), want 1 for /panic", reqTotal, byRoute)
	}
	if errTotal, _ := sumCounter(t, rm, "http.server.errors"); errTotal != 1 {
		t.Errorf("errors = %d, want 1 (a panic must be counted as a 5xx)", errTotal)
	}
}

// sumCounter returns the grand total of an Int64 counter and its totals broken
// down by the http.route attribute.
func sumCounter(t *testing.T, rm metricdata.ResourceMetrics, name string) (int64, map[string]int64) {
	t.Helper()
	byRoute := make(map[string]int64)
	var total int64
	found := false

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			found = true
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("metric %q is %T, want Sum[int64]", name, m.Data)
			}
			for _, dp := range sum.DataPoints {
				total += dp.Value
				if v, ok := dp.Attributes.Value(attribute.Key("http.route")); ok {
					byRoute[v.AsString()] += dp.Value
				}
			}
		}
	}

	if !found {
		t.Fatalf("metric %q not found", name)
	}
	return total, byRoute
}

// histogramCount returns the total number of samples recorded by a float64
// histogram across all data points.
func histogramCount(t *testing.T, rm metricdata.ResourceMetrics, name string) uint64 {
	t.Helper()
	var count uint64
	found := false

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			found = true
			hist, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("metric %q is %T, want Histogram[float64]", name, m.Data)
			}
			for _, dp := range hist.DataPoints {
				count += dp.Count
			}
		}
	}

	if !found {
		t.Fatalf("metric %q not found", name)
	}
	return count
}
