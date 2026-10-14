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
type CallRequest struct {
	Conversation conversation.Conversation
	RequestID    conversation.RequestID
	ToolURL      *url.URL
	Input        serializable.VMap
}

// CallResponse represents the response from an external tool call. It contains the output of the
// tool, each item either a serializable.Value or a *resource.Returned, and a boolean indicating
// whether the call resulted in an error.
type CallResponse struct {
	Output  []any // Either a serializable.Value or a *resource.Returned
	IsError bool
}

// A ToolExecutor prepares tool calls. PrepareToolRequest runs in the
// transaction of the work that makes the call, and only reads.
type ToolExecutor interface {
	PrepareToolRequest(ctx context.Context, request *CallRequest) (ToolRequest, error)
}

// A ToolRequest is one prepared tool call.
//
// Perform makes the call, with no transaction open. An error from Perform means
// the tool failed: the agent sees it, and Commit is not called.
//
// Commit runs in the write transaction of the work that makes the call, once the
// call is known to be still due. It returns what the call produced. An error
// from Commit means the commit failed: the transaction rolls back and the work
// is retried.
type ToolRequest interface {
	Perform(ctx context.Context) error
	Commit(ctx context.Context, req conversation.Request, suspend Suspend) (ToolCallResult, error)
}

// A ToolCallResult is what a tool call produced: a reply, made with
// ToolCallResultOf, or a suspension, made by calling Suspend.
type ToolCallResult interface {
	// Reply is the reply the result holds. It reports false for a suspension.
	Reply() (*CallResponse, bool)

	// IsSuspended reports whether the result is a suspension.
	IsSuspended() bool

	toolCallResult()
}

type replyResult struct {
	response *CallResponse
}

func (r replyResult) Reply() (*CallResponse, bool) { return r.response, true }
func (replyResult) IsSuspended() bool              { return false }
func (replyResult) toolCallResult()                {}

type suspendedResult struct{}

func (suspendedResult) Reply() (*CallResponse, bool) { return nil, false }
func (suspendedResult) IsSuspended() bool            { return true }
func (suspendedResult) toolCallResult()              {}

// ToolCallResultOf is a reply. A tool that failed replies with IsError set.
func ToolCallResultOf(response *CallResponse) ToolCallResult {
	return replyResult{response: response}
}

// Suspend says the reply comes later. It returns the token the reply must carry
// back, and the result that says the call is waiting for it.
type Suspend func() (resumeToken serializable.Value, result ToolCallResult)

// NewSuspend makes the Suspend for one tool call. Its second result reports
// whether the Suspend was called.
func NewSuspend(resumeToken serializable.Value) (Suspend, func() bool) {
	called := false
	return func() (serializable.Value, ToolCallResult) {
			called = true
			return resumeToken, suspendedResult{}
		}, func() bool {
			return called
		}
}

type SchemeToolExecutor struct {
	m map[string]ToolExecutor
}

func NewSchemeToolExecutor(m map[string]ToolExecutor) *SchemeToolExecutor {
	return &SchemeToolExecutor{
		m: maps.Clone(m),
	}
}

func (e *SchemeToolExecutor) PrepareToolRequest(ctx context.Context, request *CallRequest) (ToolRequest, error) {
	if request.ToolURL == nil {
		return nil, fmt.Errorf("tool URL is required")
	}

	executor, ok := e.m[request.ToolURL.Scheme]
	if !ok {
		return nil, fmt.Errorf("no executor found for tool URL scheme: %s", request.ToolURL.Scheme)
	}

	return executor.PrepareToolRequest(ctx, request)
}

// NoCommitToolRequest is a ToolRequest with nothing to commit: Perform runs
// perform, and Commit returns its response.
func NoCommitToolRequest(perform func(ctx context.Context) (*CallResponse, error)) ToolRequest {
	return &noCommitToolRequest{perform: perform}
}

type noCommitToolRequest struct {
	perform  func(ctx context.Context) (*CallResponse, error)
	response *CallResponse
}

func (c *noCommitToolRequest) Perform(ctx context.Context) error {
	response, err := c.perform(ctx)
	if err != nil {
		return err
	}
	c.response = response
	return nil
}

func (c *noCommitToolRequest) Commit(context.Context, conversation.Request, Suspend) (ToolCallResult, error) {
	return ToolCallResultOf(c.response), nil
}

// FixedResponseToolRequest is a ToolRequest whose response is fixed when it is
// prepared, for a tool that only reads.
func FixedResponseToolRequest(response *CallResponse) ToolRequest {
	return &noCommitToolRequest{perform: func(context.Context) (*CallResponse, error) { return response, nil }}
}
