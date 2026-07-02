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
		newWeatherTool(weather.NewOpenMeteo()),
		newHolidaysTool(),
	)
}

func (a *Assistant) Title(ctx context.Context, conv *model.Conversation) (string, error) {
	if len(conv.Messages) == 0 {
		return "An empty conversation", nil
	}

	slog.InfoContext(ctx, "Generating title for conversation", "conversation_id", conv.ID)

	msgs := make([]openai.ChatCompletionMessageParamUnion, len(conv.Messages))

	msgs[0] = openai.AssistantMessage("Generate a concise, descriptive title for the conversation based on the user message. The title should be a single line, no more than 80 characters, and should not include any special characters or emojis.")
	for i, m := range conv.Messages {
		msgs[i] = openai.UserMessage(m.Content)
	}

	resp, err := a.cli.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model:    openai.ChatModelO1,
		Messages: msgs,
	})

	if err != nil {
		return "", err
	}

	if len(resp.Choices) == 0 || strings.TrimSpace(resp.Choices[0].Message.Content) == "" {
		return "", errors.New("empty response from OpenAI for title generation")
	}

	title := resp.Choices[0].Message.Content
	title = strings.ReplaceAll(title, "\n", " ")
	title = strings.Trim(title, " \t\r\n-\"'")

	if len(title) > 80 {
		title = title[:80]
	}

	return title, nil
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
