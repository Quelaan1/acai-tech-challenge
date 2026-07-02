package assistant

import (
	"context"
	"encoding/json"
)

// weatherTool answers questions about the weather at a given location.
//
// NOTE: this is a behaviour-preserving placeholder introduced by the tools
// refactor (task 3). Task 2 replaces the stubbed response with a real weather
// API call.
type weatherTool struct{}

func (weatherTool) Name() string { return "get_weather" }

func (weatherTool) Description() string {
	return "Get weather at the given location"
}

func (weatherTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"location": map[string]any{
				"type":        "string",
				"description": `City or place to get the weather for, e.g. "Barcelona".`,
			},
		},
		"required": []string{"location"},
	}
}

func (weatherTool) Call(context.Context, json.RawMessage) (string, error) {
	return "weather is fine", nil
}
