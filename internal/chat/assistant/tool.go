package assistant

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/openai/openai-go/v2"
)

// Tool is a single capability the assistant can invoke through OpenAI function
// calling. Implementations are provider-agnostic: they describe their
// parameters as a JSON schema and execute against the raw JSON arguments the
// model produces.
//
// Adding a new capability is therefore just a matter of implementing this
// interface in its own file and registering it in defaultTools — no changes to
// the assistant's reply loop are required.
type Tool interface {
	// Name is the unique function name advertised to the model.
	Name() string

	// Description tells the model what the tool does and when to use it.
	Description() string

	// Parameters returns the JSON-schema object describing the tool's
	// arguments. Return nil for a tool that takes no arguments.
	Parameters() map[string]any

	// Call executes the tool. args carries the raw JSON arguments chosen by the
	// model (nil or empty for argument-less tools). The returned string is fed
	// back to the model as the result of the call.
	Call(ctx context.Context, args json.RawMessage) (string, error)
}

// Registry is an ordered collection of tools keyed by name. It builds the tool
// definitions advertised to OpenAI and dispatches tool calls back to the right
// implementation.
type Registry struct {
	order  []string
	byName map[string]Tool
}

// NewRegistry builds a registry from the given tools. If two tools share a
// name, the later one replaces the earlier one while keeping its position.
func NewRegistry(tools ...Tool) *Registry {
	r := &Registry{byName: make(map[string]Tool, len(tools))}
	for _, t := range tools {
		r.Register(t)
	}
	return r
}

// Register adds a tool to the registry, or replaces an existing one with the
// same name.
func (r *Registry) Register(t Tool) {
	if _, exists := r.byName[t.Name()]; !exists {
		r.order = append(r.order, t.Name())
	}
	r.byName[t.Name()] = t
}

// Definitions returns the OpenAI tool definitions for every registered tool,
// in registration order.
func (r *Registry) Definitions() []openai.ChatCompletionToolUnionParam {
	defs := make([]openai.ChatCompletionToolUnionParam, 0, len(r.order))
	for _, name := range r.order {
		defs = append(defs, definition(r.byName[name]))
	}
	return defs
}

// Dispatch runs the named tool with the provided raw arguments. It returns an
// error if no tool with that name is registered.
func (r *Registry) Dispatch(ctx context.Context, name string, args json.RawMessage) (string, error) {
	t, ok := r.byName[name]
	if !ok {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	return t.Call(ctx, args)
}

// definition translates a Tool into the OpenAI function-tool parameter.
func definition(t Tool) openai.ChatCompletionToolUnionParam {
	fn := openai.FunctionDefinitionParam{
		Name:        t.Name(),
		Description: openai.String(t.Description()),
	}
	if params := t.Parameters(); params != nil {
		fn.Parameters = openai.FunctionParameters(params)
	}
	return openai.ChatCompletionFunctionTool(fn)
}
