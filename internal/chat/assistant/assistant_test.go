package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/acai-travel/tech-challenge/internal/chat/model"
	"github.com/openai/openai-go/v2/option"
)

// chatRequest captures the parts of an OpenAI chat-completion request we assert
// on.
type chatRequest struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	} `json:"messages"`
}

// fakeOpenAI returns a test server that answers the chat-completions endpoint
// with a fixed assistant message. If capture is non-nil, the decoded request is
// stored there so tests can assert on what was sent.
func fakeOpenAI(t *testing.T, content string, capture *chatRequest) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("unexpected request path: %s", r.URL.Path)
		}
		if capture != nil {
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, capture); err != nil {
				t.Errorf("failed to decode request body: %v", err)
			}
		}
		// json.Marshal produces a safely-escaped JSON string literal for content.
		encoded, _ := json.Marshal(content)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"chatcmpl-test","object":"chat.completion","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%s}}]}`, encoded)
	}))
}

func newTestAssistant(t *testing.T, srv *httptest.Server) *Assistant {
	t.Helper()
	return New(option.WithBaseURL(srv.URL), option.WithAPIKey("test-key"))
}

func userConversation(contents ...string) *model.Conversation {
	conv := &model.Conversation{}
	for _, c := range contents {
		conv.Messages = append(conv.Messages, &model.Message{Role: model.RoleUser, Content: c})
	}
	return conv
}

func TestAssistant_Title(t *testing.T) {
	t.Run("summarizes the user question", func(t *testing.T) {
		var req chatRequest
		srv := fakeOpenAI(t, "Weather in Barcelona", &req)
		defer srv.Close()

		a := newTestAssistant(t, srv)
		got, err := a.Title(context.Background(), userConversation("What is the weather like in Barcelona?"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "Weather in Barcelona" {
			t.Errorf("title = %q, want %q", got, "Weather in Barcelona")
		}

		// Regression guard for the original bug: the instruction must be sent as
		// a system message and must NOT be overwritten by the user message.
		if len(req.Messages) < 2 {
			t.Fatalf("expected at least 2 messages, got %d", len(req.Messages))
		}
		if req.Messages[0].Role != "system" {
			t.Errorf("messages[0].role = %q, want system", req.Messages[0].Role)
		}
		if req.Messages[1].Role != "user" {
			t.Errorf("messages[1].role = %q, want user", req.Messages[1].Role)
		}
		if got, ok := req.Messages[1].Content.(string); !ok || got != "What is the weather like in Barcelona?" {
			t.Errorf("messages[1].content = %v, want the user question", req.Messages[1].Content)
		}
		if req.Model != "gpt-4o-mini" {
			t.Errorf("model = %q, want gpt-4o-mini", req.Model)
		}
	})

	t.Run("empty conversation short-circuits without calling OpenAI", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Error("OpenAI must not be called for an empty conversation")
		}))
		defer srv.Close()

		a := newTestAssistant(t, srv)
		got, err := a.Title(context.Background(), &model.Conversation{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "An empty conversation" {
			t.Errorf("title = %q, want %q", got, "An empty conversation")
		}
	})

	t.Run("strips wrapping quotes and whitespace", func(t *testing.T) {
		srv := fakeOpenAI(t, "  \"Trip to Tokyo\"\n", nil)
		defer srv.Close()

		a := newTestAssistant(t, srv)
		got, err := a.Title(context.Background(), userConversation("Help me plan a trip to Tokyo"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "Trip to Tokyo" {
			t.Errorf("title = %q, want %q", got, "Trip to Tokyo")
		}
	})

	t.Run("empty model response is an error", func(t *testing.T) {
		srv := fakeOpenAI(t, "", nil)
		defer srv.Close()

		a := newTestAssistant(t, srv)
		if _, err := a.Title(context.Background(), userConversation("hi")); err == nil {
			t.Fatal("expected an error for an empty model response")
		}
	})
}

func TestSanitizeTitle(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "Weather in Barcelona", "Weather in Barcelona"},
		{"outer spaces", "  spaced  ", "spaced"},
		{"double quotes", `"Quoted"`, "Quoted"},
		{"single quotes", "'Single'", "Single"},
		{"leading dash", "- Dashed", "Dashed"},
		{"newline", "line\nbreak", "line break"},
		{"truncates to 80 runes", strings.Repeat("a", 100), strings.Repeat("a", 80)},
		{"rune-aware truncation", strings.Repeat("é", 100), strings.Repeat("é", 80)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sanitizeTitle(c.in); got != c.want {
				t.Errorf("sanitizeTitle(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}
