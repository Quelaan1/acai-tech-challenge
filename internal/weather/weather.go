// Package weather provides a small, provider-agnostic client for looking up
// current weather and short-term forecasts by free-text location name.
//
// The default implementation is backed by Open-Meteo (https://open-meteo.com),
// which is free and requires no API key, so it works out of the box. The Client
// interface keeps callers decoupled from the provider: a different backend
// (e.g. WeatherAPI.com) can satisfy the same interface without changing callers.
package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// ErrLocationNotFound is returned when a location name cannot be resolved to
// coordinates.
var ErrLocationNotFound = errors.New("weather: location not found")

// Client resolves weather information for a free-text location.
type Client interface {
	// Weather resolves location and returns the current conditions. When
	// forecastDays > 0 it also includes an n-day daily forecast (clamped to the
	// provider's supported range).
	Weather(ctx context.Context, location string, forecastDays int) (*Report, error)
}

// Place is a resolved geographic location.
type Place struct {
	Name      string
	Country   string
	Timezone  string
	Latitude  float64
	Longitude float64
}

// Conditions describes the weather at a single point in time.
type Conditions struct {
	TempC       float64
	WindKmh     float64
	WeatherCode int
	Condition   string
}

// Daily describes the forecast for a single day.
type Daily struct {
	Date        string // ISO-8601 date, e.g. "2026-07-02"
	TempMinC    float64
	TempMaxC    float64
	WeatherCode int
	Condition   string
}

// Report bundles the current conditions and an optional daily forecast for a
// resolved place.
type Report struct {
	Place   Place
	Current Conditions
	Daily   []Daily // empty when no forecast was requested
}

const (
	defaultGeocodeURL  = "https://geocoding-api.open-meteo.com/v1/search"
	defaultForecastURL = "https://api.open-meteo.com/v1/forecast"

	// maxForecastDays is the largest forecast window Open-Meteo supports.
	maxForecastDays = 16
)

// OpenMeteo is a Client backed by the Open-Meteo APIs.
type OpenMeteo struct {
	http        *http.Client
	geocodeURL  string
	forecastURL string
}

// NewOpenMeteo returns an OpenMeteo client with sensible defaults.
func NewOpenMeteo() *OpenMeteo {
	return &OpenMeteo{
		http:        &http.Client{Timeout: 10 * time.Second},
		geocodeURL:  defaultGeocodeURL,
		forecastURL: defaultForecastURL,
	}
}

// Weather implements Client.
func (c *OpenMeteo) Weather(ctx context.Context, location string, forecastDays int) (*Report, error) {
	place, err := c.geocode(ctx, location)
	if err != nil {
		return nil, err
	}

	q := url.Values{}
	q.Set("latitude", strconv.FormatFloat(place.Latitude, 'f', -1, 64))
	q.Set("longitude", strconv.FormatFloat(place.Longitude, 'f', -1, 64))
	q.Set("current", "temperature_2m,wind_speed_10m,weather_code")
	q.Set("timezone", "auto")

	if forecastDays > 0 {
		if forecastDays > maxForecastDays {
			forecastDays = maxForecastDays
		}
		q.Set("daily", "temperature_2m_max,temperature_2m_min,weather_code")
		q.Set("forecast_days", strconv.Itoa(forecastDays))
	}

	var fr forecastResponse
	if err := c.getJSON(ctx, c.forecastURL, q, &fr); err != nil {
		return nil, fmt.Errorf("weather: fetch forecast: %w", err)
	}

	report := &Report{
		Place: *place,
		Current: Conditions{
			TempC:       fr.Current.Temperature2m,
			WindKmh:     fr.Current.WindSpeed10m,
			WeatherCode: fr.Current.WeatherCode,
			Condition:   describeCode(fr.Current.WeatherCode),
		},
	}

	// daily.* are parallel arrays indexed by day; zip them together.
	for i := range fr.Daily.Time {
		report.Daily = append(report.Daily, Daily{
			Date:        fr.Daily.Time[i],
			TempMaxC:    at(fr.Daily.Temperature2mMax, i),
			TempMinC:    at(fr.Daily.Temperature2mMin, i),
			WeatherCode: at(fr.Daily.WeatherCode, i),
			Condition:   describeCode(at(fr.Daily.WeatherCode, i)),
		})
	}

	return report, nil
}

// geocode resolves a free-text location to its best-matching coordinates.
func (c *OpenMeteo) geocode(ctx context.Context, location string) (*Place, error) {
	q := url.Values{}
	q.Set("name", location)
	q.Set("count", "1")
	q.Set("language", "en")
	q.Set("format", "json")

	var gr geocodeResponse
	if err := c.getJSON(ctx, c.geocodeURL, q, &gr); err != nil {
		return nil, fmt.Errorf("weather: geocode %q: %w", location, err)
	}

	if len(gr.Results) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrLocationNotFound, location)
	}

	r := gr.Results[0]
	return &Place{
		Name:      r.Name,
		Country:   r.Country,
		Timezone:  r.Timezone,
		Latitude:  r.Latitude,
		Longitude: r.Longitude,
	}, nil
}

// getJSON performs a GET request and decodes a JSON response into dst.
func (c *OpenMeteo) getJSON(ctx context.Context, base string, q url.Values, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		// Open-Meteo signals bad requests with {"error":true,"reason":"..."}.
		var apiErr struct {
			Reason string `json:"reason"`
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(body, &apiErr)
		if apiErr.Reason != "" {
			return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, apiErr.Reason)
		}
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(dst)
}

// at safely reads index i from a parallel array, returning the zero value if the
// arrays are ragged (which the API should not do, but we guard anyway).
func at[T any](s []T, i int) T {
	if i < len(s) {
		return s[i]
	}
	var zero T
	return zero
}

// --- wire types mirroring the Open-Meteo JSON responses ---

type geocodeResponse struct {
	// Results is omitted entirely when there are no matches, so treat a nil
	// slice as "not found".
	Results []struct {
		Name      string  `json:"name"`
		Country   string  `json:"country"`
		Timezone  string  `json:"timezone"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"results"`
}

type forecastResponse struct {
	Timezone string `json:"timezone"`
	Current  struct {
		Temperature2m float64 `json:"temperature_2m"`
		WindSpeed10m  float64 `json:"wind_speed_10m"`
		WeatherCode   int     `json:"weather_code"`
	} `json:"current"`
	Daily struct {
		Time             []string  `json:"time"`
		Temperature2mMax []float64 `json:"temperature_2m_max"`
		Temperature2mMin []float64 `json:"temperature_2m_min"`
		WeatherCode      []int     `json:"weather_code"`
	} `json:"daily"`
}
