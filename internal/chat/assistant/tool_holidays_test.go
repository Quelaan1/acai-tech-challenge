package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"

	ics "github.com/arran4/golang-ical"
)

func TestHolidaysTool_SkipsEventsWithoutSummary(t *testing.T) {
	// The second event has a DTSTART but no SUMMARY. GetProperty(SUMMARY) then
	// returns nil, and dereferencing it used to panic (and, because Reply runs
	// on its own goroutine, would crash the process). It must be skipped.
	const cal = "BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"PRODID:-//test//test//EN\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:1\r\n" +
		"DTSTART;VALUE=DATE:20260101\r\n" +
		"SUMMARY:New Year's Day\r\n" +
		"END:VEVENT\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:2\r\n" +
		"DTSTART;VALUE=DATE:20260106\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"

	parsed, err := ics.ParseCalendar(strings.NewReader(cal))
	if err != nil {
		t.Fatalf("failed to parse calendar fixture: %v", err)
	}

	tool := &holidaysTool{
		link: "test",
		load: func(context.Context, string) ([]*ics.VEvent, error) {
			return parsed.Events(), nil
		},
	}

	out, err := tool.Call(context.Background(), nil)
	if err != nil {
		t.Fatalf("Call() error: %v", err)
	}

	if !strings.Contains(out, "2026-01-01: New Year's Day") {
		t.Errorf("expected the named holiday in output, got %q", out)
	}
	if strings.Contains(out, "2026-01-06") {
		t.Errorf("event without SUMMARY should be skipped, got %q", out)
	}
}

func TestHolidaysTool_LoadErrorSurfaces(t *testing.T) {
	tool := &holidaysTool{
		link: "test",
		load: func(context.Context, string) ([]*ics.VEvent, error) {
			return nil, errors.New("network down")
		},
	}

	if _, err := tool.Call(context.Background(), nil); err == nil {
		t.Fatal("expected an error when the calendar fails to load")
	}
}
