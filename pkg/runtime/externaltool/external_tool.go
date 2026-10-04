package externaltool

import (
	"context"
	"fmt"
	"maps"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A Definition represents a definition of a tool that can be used by Partite. A tool is uniquely
// identified by its URL.
type Definition struct {
	URL *url.URL

	// Name is the tool name as it should be exposed to the LLM. This is not necessarily
	// the same as the URL, and is used to provide a more user-friendly name for the tool.
	Name string

	// Description is a human-readable description of the tool, which can be used to help the LLM
	// understand what the tool does and how to use it.
	Description string

	// MessageType is the type of messages that this tool can handle. This is used to validate
	// the input to the tool and to encode the messages in a format that the tool can understand.
	MessageType messagetype.MessageType

	// ResourceParameters names the parameters that take a resource, each with
	// the media types it takes. The agent sees the tool only when the
	// conversation holds a resource each such parameter takes, and passes a
	// resource's handle, which is replaced with its URI before the call goes
	// out. A tool with none is always offered.
	ResourceParameters map[string][]string

	// Enabled is a binding that indicates whether the tool is enabled or not. This can be used to
	// dynamically enable or disable the tool based on user preferences or other conditions.
	Enabled binding.Binding[bool]
}

// CallRequest represents a request to call an external tool. It contains the necessary information
// to identify the conversation, the tool to be called, and the input to the tool.
// It also includes a Replier interface that allows the tool to reply with the result of the call.
type CallRequest struct {
	Conversation conversation.Conversation
	RequestID    conversation.RequestID
	ToolURL      *url.URL
	Input        serializable.VMap
	Replier      Replier
}

// CallResponse represents the response from an external tool call. It contains the output of the
// tool, each item either a serializable.Value or a *resource.Returned, and a boolean indicating
// whether the call resulted in an error.
type CallResponse struct {
	Output  []any // Either a serializable.Value or a *resource.Returned
	IsError bool
}

type Replier interface {
	Reply(response *CallResponse) error
	GetResumeToken() serializable.Value
}

type ToolExecutor interface {
	HandleToolRequest(ctx context.Context, request *CallRequest) error
}

type SchemeToolExecutor struct {
	m map[string]ToolExecutor
}

func NewSchemeToolExecutor(m map[string]ToolExecutor) *SchemeToolExecutor {
	return &SchemeToolExecutor{
		m: maps.Clone(m),
	}
}

func (e *SchemeToolExecutor) HandleToolRequest(ctx context.Context, request *CallRequest) error {
	if request.ToolURL == nil {
		return fmt.Errorf("tool URL is required")
	}

	executor, ok := e.m[request.ToolURL.Scheme]
	if !ok {
		return fmt.Errorf("no executor found for tool URL scheme: %s", request.ToolURL.Scheme)
	}

	return executor.HandleToolRequest(ctx, request)
}
