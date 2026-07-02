package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/acai-travel/tech-challenge/internal/weather"
)

// weatherTool answers questions about the current weather and short-term
// forecast at a given location. It delegates to a weather.Client so the
// underlying provider can be swapped without touching the tool.
type weatherTool struct {
	client weather.Client
}

func newWeatherTool(client weather.Client) *weatherTool {
	return &weatherTool{client: client}
}

func (*weatherTool) Name() string { return "get_weather" }

func (*weatherTool) Description() string {
	return "Get the current weather and, optionally, a multi-day daily forecast for a location."
}

func (*weatherTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"location": map[string]any{
				"type":        "string",
				"description": `City or place to get the weather for, e.g. "Barcelona".`,
			},
			"forecast_days": map[string]any{
				"type":        "integer",
				"description": "Optional number of days of daily forecast to include (1-16). Omit or use 0 for current conditions only.",
			},
		},
		"required": []string{"location"},
	}
}

func (t *weatherTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	var payload struct {
		Location     string `json:"location"`
		ForecastDays int    `json:"forecast_days"`
	}
	if err := json.Unmarshal(args, &payload); err != nil {
		return "", fmt.Errorf("failed to parse tool call arguments: %w", err)
	}
	if strings.TrimSpace(payload.Location) == "" {
		return "", fmt.Errorf("location is required")
	}

	report, err := t.client.Weather(ctx, payload.Location, payload.ForecastDays)
	if err != nil {
		return "", err
	}

	return formatReport(report), nil
}

// formatReport renders a weather report into a compact, human-readable summary
// that the model can relay to the user.
func formatReport(r *weather.Report) string {
	var b strings.Builder

	place := r.Place.Name
	if r.Place.Country != "" {
		place += ", " + r.Place.Country
	}

	fmt.Fprintf(&b, "Weather for %s", place)
	if r.Place.Timezone != "" {
		fmt.Fprintf(&b, " (%s)", r.Place.Timezone)
	}
	b.WriteString(":\n")
	fmt.Fprintf(&b, "Current: %.1f°C, wind %.1f km/h, %s.", r.Current.TempC, r.Current.WindKmh, r.Current.Condition)

	if len(r.Daily) > 0 {
		b.WriteString("\nForecast:")
		for _, d := range r.Daily {
			fmt.Fprintf(&b, "\n  %s: %.1f–%.1f°C, %s", d.Date, d.TempMinC, d.TempMaxC, d.Condition)
		}
	}

	return b.String()
}
