package weather

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestClient wires an OpenMeteo client to two fake endpoints so tests run
// fully offline.
func newTestClient(geocode, forecast http.HandlerFunc) (*OpenMeteo, func()) {
	geoSrv := httptest.NewServer(geocode)
	fcSrv := httptest.NewServer(forecast)

	c := NewOpenMeteo()
	c.http = geoSrv.Client()
	c.geocodeURL = geoSrv.URL
	c.forecastURL = fcSrv.URL

	return c, func() {
		geoSrv.Close()
		fcSrv.Close()
	}
}

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

func TestOpenMeteo_Weather_CurrentOnly(t *testing.T) {
	const geoBody = `{"results":[{"name":"Barcelona","country":"Spain","timezone":"Europe/Madrid","latitude":41.3888,"longitude":2.159}]}`
	const fcBody = `{"timezone":"Europe/Madrid","current":{"temperature_2m":26.3,"wind_speed_10m":11.5,"weather_code":2}}`

	var gotForecastQuery string
	c, cleanup := newTestClient(
		func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.Query().Get("name"); got != "Barcelona" {
				t.Errorf("geocode name = %q, want Barcelona", got)
			}
			writeJSON(w, geoBody)
		},
		func(w http.ResponseWriter, r *http.Request) {
			gotForecastQuery = r.URL.RawQuery
			writeJSON(w, fcBody)
		},
	)
	defer cleanup()

	report, err := c.Weather(context.Background(), "Barcelona", 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.Place.Name != "Barcelona" || report.Place.Country != "Spain" {
		t.Errorf("place = %+v, want Barcelona/Spain", report.Place)
	}
	if report.Current.TempC != 26.3 || report.Current.WindKmh != 11.5 {
		t.Errorf("current = %+v, want 26.3C / 11.5kmh", report.Current)
	}
	if report.Current.Condition != "Partly cloudy" {
		t.Errorf("condition = %q, want Partly cloudy", report.Current.Condition)
	}
	if len(report.Daily) != 0 {
		t.Errorf("expected no daily forecast, got %d entries", len(report.Daily))
	}
	// With forecastDays == 0 we must not request daily data.
	if strings.Contains(gotForecastQuery, "daily=") || strings.Contains(gotForecastQuery, "forecast_days=") {
		t.Errorf("forecast query unexpectedly requested daily data: %s", gotForecastQuery)
	}
}

func TestOpenMeteo_Weather_WithForecast(t *testing.T) {
	const geoBody = `{"results":[{"name":"Barcelona","country":"Spain","timezone":"Europe/Madrid","latitude":41.3888,"longitude":2.159}]}`
	const fcBody = `{
		"timezone":"Europe/Madrid",
		"current":{"temperature_2m":26.3,"wind_speed_10m":11.5,"weather_code":0},
		"daily":{
			"time":["2026-07-02","2026-07-03","2026-07-04"],
			"temperature_2m_max":[28.4,29.1,27.8],
			"temperature_2m_min":[21.0,21.6,20.9],
			"weather_code":[1,2,61]
		}
	}`

	var forecastDays string
	c, cleanup := newTestClient(
		func(w http.ResponseWriter, r *http.Request) { writeJSON(w, geoBody) },
		func(w http.ResponseWriter, r *http.Request) {
			forecastDays = r.URL.Query().Get("forecast_days")
			writeJSON(w, fcBody)
		},
	)
	defer cleanup()

	report, err := c.Weather(context.Background(), "Barcelona", 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if forecastDays != "3" {
		t.Errorf("forecast_days query = %q, want 3", forecastDays)
	}
	if len(report.Daily) != 3 {
		t.Fatalf("daily length = %d, want 3", len(report.Daily))
	}

	want := []Daily{
		{Date: "2026-07-02", TempMinC: 21.0, TempMaxC: 28.4, WeatherCode: 1, Condition: "Mainly clear"},
		{Date: "2026-07-03", TempMinC: 21.6, TempMaxC: 29.1, WeatherCode: 2, Condition: "Partly cloudy"},
		{Date: "2026-07-04", TempMinC: 20.9, TempMaxC: 27.8, WeatherCode: 61, Condition: "Slight rain"},
	}
	for i, w := range want {
		if report.Daily[i] != w {
			t.Errorf("daily[%d] = %+v, want %+v", i, report.Daily[i], w)
		}
	}
}

func TestOpenMeteo_Weather_ClampsForecastDays(t *testing.T) {
	const geoBody = `{"results":[{"name":"X","latitude":1,"longitude":2}]}`
	const fcBody = `{"current":{"temperature_2m":1,"wind_speed_10m":1,"weather_code":0}}`

	var forecastDays string
	c, cleanup := newTestClient(
		func(w http.ResponseWriter, r *http.Request) { writeJSON(w, geoBody) },
		func(w http.ResponseWriter, r *http.Request) {
			forecastDays = r.URL.Query().Get("forecast_days")
			writeJSON(w, fcBody)
		},
	)
	defer cleanup()

	if _, err := c.Weather(context.Background(), "X", 999); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if forecastDays != "16" {
		t.Errorf("forecast_days = %q, want clamped to 16", forecastDays)
	}
}

func TestOpenMeteo_Weather_LocationNotFound(t *testing.T) {
	// No "results" key at all — the API omits it when there are no matches.
	c, cleanup := newTestClient(
		func(w http.ResponseWriter, r *http.Request) { writeJSON(w, `{"generationtime_ms":0.1}`) },
		func(w http.ResponseWriter, r *http.Request) {
			t.Error("forecast should not be called when geocoding finds nothing")
		},
	)
	defer cleanup()

	_, err := c.Weather(context.Background(), "Nowheresville", 0)
	if !errors.Is(err, ErrLocationNotFound) {
		t.Fatalf("error = %v, want ErrLocationNotFound", err)
	}
}

func TestOpenMeteo_Weather_APIError(t *testing.T) {
	const geoBody = `{"results":[{"name":"X","latitude":1,"longitude":2}]}`
	c, cleanup := newTestClient(
		func(w http.ResponseWriter, r *http.Request) { writeJSON(w, geoBody) },
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, `{"error":true,"reason":"Value out of range"}`)
		},
	)
	defer cleanup()

	_, err := c.Weather(context.Background(), "X", 0)
	if err == nil {
		t.Fatal("expected an error from a non-2xx forecast response")
	}
}

func TestDescribeCode(t *testing.T) {
	cases := map[int]string{
		0:    "Clear sky",
		95:   "Thunderstorm",
		1234: "Unknown conditions",
	}
	for code, want := range cases {
		if got := describeCode(code); got != want {
			t.Errorf("describeCode(%d) = %q, want %q", code, got, want)
		}
	}
}
