package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	ics "github.com/arran4/golang-ical"
)

// defaultHolidayCalendar is the iCalendar feed used when HOLIDAY_CALENDAR_LINK
// is not set. It lists public holidays for Catalonia (Barcelona).
const defaultHolidayCalendar = "https://www.officeholidays.com/ics/spain/catalonia"

// holidaysTool returns local bank and public holidays loaded from an iCalendar
// feed, optionally filtered by date range and count.
type holidaysTool struct {
	link string
	// load fetches and parses the calendar. It is a field so tests can inject a
	// fake loader instead of hitting the network.
	load func(ctx context.Context, link string) ([]*ics.VEvent, error)
}

func newHolidaysTool() *holidaysTool {
	link := defaultHolidayCalendar
	if v := os.Getenv("HOLIDAY_CALENDAR_LINK"); v != "" {
		link = v
	}
	return &holidaysTool{link: link, load: LoadCalendar}
}

func (*holidaysTool) Name() string { return "get_holidays" }

func (*holidaysTool) Description() string {
	return "Gets local bank and public holidays. Each line is a single holiday in the format 'YYYY-MM-DD: Holiday Name'."
}

func (*holidaysTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"before_date": map[string]any{
				"type":        "string",
				"description": "Optional date in RFC3339 format to get holidays before this date. If not provided, all holidays will be returned.",
			},
			"after_date": map[string]any{
				"type":        "string",
				"description": "Optional date in RFC3339 format to get holidays after this date. If not provided, all holidays will be returned.",
			},
			"max_count": map[string]any{
				"type":        "integer",
				"description": "Optional maximum number of holidays to return. If not provided, all holidays will be returned.",
			},
		},
	}
}

func (t *holidaysTool) Call(ctx context.Context, args json.RawMessage) (string, error) {
	events, err := t.load(ctx, t.link)
	if err != nil {
		return "", fmt.Errorf("failed to load holiday events: %w", err)
	}

	var payload struct {
		BeforeDate time.Time `json:"before_date,omitempty"`
		AfterDate  time.Time `json:"after_date,omitempty"`
		MaxCount   int       `json:"max_count,omitempty"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &payload); err != nil {
			return "", fmt.Errorf("failed to parse tool call arguments: %w", err)
		}
	}

	var holidays []string
	for _, event := range events {
		date, err := event.GetAllDayStartAt()
		if err != nil {
			continue
		}

		if payload.MaxCount > 0 && len(holidays) >= payload.MaxCount {
			break
		}
		if !payload.BeforeDate.IsZero() && date.After(payload.BeforeDate) {
			continue
		}
		if !payload.AfterDate.IsZero() && date.Before(payload.AfterDate) {
			continue
		}

		// SUMMARY is optional per RFC 5545, so GetProperty may return nil; skip
		// nameless events rather than dereferencing a nil pointer (which would
		// panic).
		summary := event.GetProperty(ics.ComponentPropertySummary)
		if summary == nil {
			continue
		}

		holidays = append(holidays, date.Format(time.DateOnly)+": "+summary.Value)
	}

	return strings.Join(holidays, "\n"), nil
}
