package assistant

import (
	"context"
	"encoding/json"
	"time"
)

// dateTool reports the current server date and time. It takes no arguments.
type dateTool struct{}

func (dateTool) Name() string { return "get_today_date" }

func (dateTool) Description() string {
	return "Get today's date and time in RFC3339 format"
}

func (dateTool) Parameters() map[string]any { return nil }

func (dateTool) Call(context.Context, json.RawMessage) (string, error) {
	return time.Now().Format(time.RFC3339), nil
}
