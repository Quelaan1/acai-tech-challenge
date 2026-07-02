package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/acai-travel/tech-challenge/internal/chat/model"
	"github.com/acai-travel/tech-challenge/internal/weather"
	"github.com/openai/openai-go/v2"
	"github.com/openai/openai-go/v2/option"
)

// maxToolCalls bounds how many tool-call round trips a single reply may make
// before we give up, guarding against a model that loops indefinitely.
const maxToolCalls = 15

type Assistant struct {
	cli   openai.Client
	tools *Registry
}

// New builds an Assistant backed by OpenAI. Extra request options (base URL,
// API key, HTTP client, ...) are forwarded to the OpenAI client; this is mainly
// useful for pointing tests at a fake OpenAI server.
func New(opts ...option.RequestOption) *Assistant {
	return &Assistant{
		cli:   openai.NewClient(opts...),
		tools: defaultTools(),
	}
}

// defaultTools returns the tools available to the assistant. Register a new
// tool here to give the assistant a new capability.
func defaultTools() *Registry {
	return NewRegistry(
		dateTool{},
		localTimeTool{},
		newWeatherTool(weather.NewOpenMeteo()),
		newHolidaysTool(),
	)
}

// titlePrompt instructs the model to summarise the conversation topic rather
// than answer the question.
const titlePrompt = "You generate a short, descriptive title that summarizes the topic of a conversation. " +
	"Summarize the user's request — do not answer it. " +
	"Reply with the title only: a single line, at most 80 characters, with no surrounding quotes and no emojis. " +
	`For example, for the message "What is the weather like in Barcelona?" a good title is "Weather in Barcelona".`

func (a *Assistant) Title(ctx context.Context, conv *model.Conversation) (string, error) {
	if len(conv.Messages) == 0 {
		return "An empty conversation", nil
	}

	slog.InfoContext(ctx, "Generating title for conversation", "conversation_id", conv.ID)

	// The instruction goes in a system message; the conversation messages follow
	// with their real roles. (The previous implementation overwrote the
	// instruction with the first user message, so the model just answered the
	// question instead of summarising it.)
	msgs := []openai.ChatCompletionMessageParamUnion{
		openai.SystemMessage(titlePrompt),
	}
	for _, m := range conv.Messages {
		switch m.Role {
		case model.RoleUser:
			msgs = append(msgs, openai.UserMessage(m.Content))
		case model.RoleAssistant:
			msgs = append(msgs, openai.AssistantMessage(m.Content))
		}
	}

	// gpt-4o-mini is fast and cheap and more than capable of writing a title —
	// far better suited than the previous o1 reasoning model, which is slow and
	// expensive for this job.
	resp, err := a.cli.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model:               openai.ChatModelGPT4oMini,
		Messages:            msgs,
		Temperature:         openai.Float(0.3),
		MaxCompletionTokens: openai.Int(64),
	})

	if err != nil {
		return "", err
	}

	if len(resp.Choices) == 0 || strings.TrimSpace(resp.Choices[0].Message.Content) == "" {
		return "", errors.New("empty response from OpenAI for title generation")
	}

	return sanitizeTitle(resp.Choices[0].Message.Content), nil
}

// sanitizeTitle normalises a model-generated title into a single trimmed line of
// at most 80 characters, stripping wrapping quotes/dashes the model sometimes
// adds. Truncation is rune-aware so multi-byte characters are never split.
func sanitizeTitle(title string) string {
	title = strings.ReplaceAll(title, "\n", " ")
	title = strings.TrimSpace(title)
	title = strings.Trim(title, `-"'`)
	title = strings.TrimSpace(title)

	if runes := []rune(title); len(runes) > 80 {
		title = strings.TrimSpace(string(runes[:80]))
	}

	return title
}

func (a *Assistant) Reply(ctx context.Context, conv *model.Conversation) (string, error) {
	if len(conv.Messages) == 0 {
		return "", errors.New("conversation has no messages")
	}

	slog.InfoContext(ctx, "Generating reply for conversation", "conversation_id", conv.ID)

	msgs := []openai.ChatCompletionMessageParamUnion{
		openai.SystemMessage("You are a helpful, concise AI assistant. Provide accurate, safe, and clear responses."),
	}

	for _, m := range conv.Messages {
		switch m.Role {
		case model.RoleUser:
			msgs = append(msgs, openai.UserMessage(m.Content))
		case model.RoleAssistant:
			msgs = append(msgs, openai.AssistantMessage(m.Content))
		}
	}

	tools := a.tools.Definitions()

	for i := 0; i < maxToolCalls; i++ {
		resp, err := a.cli.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
			Model:    openai.ChatModelGPT4_1,
			Messages: msgs,
			Tools:    tools,
		})

		if err != nil {
			return "", err
		}

		if len(resp.Choices) == 0 {
			return "", errors.New("no choices returned by OpenAI")
		}

		msg := resp.Choices[0].Message
		if len(msg.ToolCalls) == 0 {
			return msg.Content, nil
		}

		// Record the assistant's tool-call message, then answer every call it
		// made by dispatching to the registered tool implementation.
		msgs = append(msgs, msg.ToParam())
		for _, call := range msg.ToolCalls {
			slog.InfoContext(ctx, "Tool call received", "name", call.Function.Name, "args", call.Function.Arguments)

			result, err := a.tools.Dispatch(ctx, call.Function.Name, json.RawMessage(call.Function.Arguments))
			if err != nil {
				// Surface the failure to the model as the tool result so it can
				// recover gracefully rather than aborting the whole reply.
				slog.ErrorContext(ctx, "Tool call failed", "name", call.Function.Name, "error", err)
				result = "tool error: " + err.Error()
			}

			msgs = append(msgs, openai.ToolMessage(result, call.ID))
		}
	}

	return "", errors.New("too many tool calls, unable to generate reply")
}
