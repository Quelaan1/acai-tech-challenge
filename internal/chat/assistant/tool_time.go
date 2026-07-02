package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// localTimeTool reports the current wall-clock time in a given IANA time zone.
// It complements get_today_date (which reports the server's time) and is handy
// for a travel assistant answering "what time is it in Tokyo?".
//
// It relies on the system time-zone database (present on macOS/Linux). To make
// it work in a minimal container too, add a blank import of "time/tzdata".
type localTimeTool struct{}

func (localTimeTool) Name() string { return "get_local_time" }

func (localTimeTool) Description() string {
	return `Get the current local time in a given IANA time zone, e.g. "Europe/Madrid" or "Asia/Tokyo".`
}

func (localTimeTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"timezone": map[string]any{
				"type":        "string",
				"description": `IANA time zone name, e.g. "Europe/Madrid", "Asia/Tokyo" or "America/New_York".`,
			},
		},
		"required": []string{"timezone"},
	}
}

func (localTimeTool) Call(_ context.Context, args json.RawMessage) (string, error) {
	var payload struct {
		Timezone string `json:"timezone"`
	}
	if err := json.Unmarshal(args, &payload); err != nil {
		return "", fmt.Errorf("failed to parse tool call arguments: %w", err)
	}
	if strings.TrimSpace(payload.Timezone) == "" {
		return "", fmt.Errorf("timezone is required")
	}

	loc, err := time.LoadLocation(payload.Timezone)
	if err != nil {
		return "", fmt.Errorf("unknown time zone %q: %w", payload.Timezone, err)
	}

	return time.Now().In(loc).Format("Monday, 2 January 2006, 15:04 MST"), nil
}
