package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRegistry_Dispatch(t *testing.T) {
	reg := NewRegistry(dateTool{}, localTimeTool{})

	if got := len(reg.Definitions()); got != 2 {
		t.Errorf("Definitions() length = %d, want 2", got)
	}

	// A registered tool is dispatched by name.
	out, err := reg.Dispatch(context.Background(), "get_today_date", nil)
	if err != nil {
		t.Fatalf("dispatch get_today_date: %v", err)
	}
	if out == "" {
		t.Error("expected a non-empty date")
	}

	// An unknown tool is an error, not a panic.
	if _, err := reg.Dispatch(context.Background(), "does_not_exist", nil); err == nil {
		t.Error("expected an error dispatching an unknown tool")
	}
}

func TestRegistry_RegisterReplacesByName(t *testing.T) {
	reg := NewRegistry(dateTool{})
	reg.Register(dateTool{}) // same name again

	if got := len(reg.Definitions()); got != 1 {
		t.Errorf("Definitions() length = %d, want 1 after re-registering same name", got)
	}
}

func TestLocalTimeTool(t *testing.T) {
	tool := localTimeTool{}

	t.Run("returns time for a valid zone", func(t *testing.T) {
		out, err := tool.Call(context.Background(), json.RawMessage(`{"timezone":"UTC"}`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out, "UTC") {
			t.Errorf("output %q does not mention the UTC zone", out)
		}
	})

	t.Run("unknown zone is an error", func(t *testing.T) {
		if _, err := tool.Call(context.Background(), json.RawMessage(`{"timezone":"Mars/Olympus_Mons"}`)); err == nil {
			t.Error("expected an error for an unknown time zone")
		}
	})

	t.Run("missing timezone is an error", func(t *testing.T) {
		if _, err := tool.Call(context.Background(), json.RawMessage(`{}`)); err == nil {
			t.Error("expected an error when timezone is missing")
		}
	})
}
