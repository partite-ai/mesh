package externaltool

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"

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
}

// CallRequest represents a request to call an external tool. It contains the necessary information
// to identify the conversation, the tool to be called, and the input to the tool.
type CallRequest struct {
	Conversation conversation.Conversation
	RequestID    conversation.RequestID
	ToolURL      *url.URL
	Input        serializable.VMap
}

// ResumeRequest resumes a tool call from its latest suspension, with the
// response it waited for. It has no arguments: the call was already prepared
// with them, and what the tool needs to continue is in State, as it saved it when
// it suspended.
type ResumeRequest struct {
	Conversation conversation.Conversation
	RequestID    conversation.RequestID
	ToolURL      *url.URL
	// WaitName is what the call waited for, as the tool that suspended named
	// it.
	WaitName string
	// State is what the tool that suspended saved to resume with.
	State    serializable.Value
	Response ResumeResponse
}

// ResumeResponse is what a suspended tool call is resumed with, such as a
// user's reply to a task. An error response's Value is what the model is
// told.
type ResumeResponse struct {
	Value   serializable.Value
	IsError bool
}

// ErrNeverSuspends is what an executor whose calls never suspend returns when
// asked to resume one.
var ErrNeverSuspends = errors.New("the tool never suspends, so there is no call to resume")

// ErrToolsNotReady reports tools that cannot be listed yet but will be, such as
// those of a tunnel connection no relay has served yet. An agent step that needs
// them is tried again later instead of waiting for them.
var ErrToolsNotReady = errors.New("the tools are not ready yet")

// CallResponse represents the response from an external tool call. It contains the output of the
// tool, each item either a serializable.Value or a resource.Resource, and a boolean indicating
// whether the call resulted in an error.
type CallResponse struct {
	Output  []any // Either a serializable.Value or a resource.Resource
	IsError bool
}

// A ToolExecutor prepares tool calls. PrepareToolRequest prepares a new call,
// with the agent's arguments. ResumeToolRequest prepares a call that suspended
// to continue, once the response it waited for came; an executor that wraps
// another and didn't suspend the call itself passes the resume on. Both run
// in the transaction of the work that makes the call, and only read.
type ToolExecutor interface {
	PrepareToolRequest(ctx context.Context, request *CallRequest) (ToolRequest, error)
	ResumeToolRequest(ctx context.Context, request *ResumeRequest) (ToolRequest, error)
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

	// Suspension is what a suspension waits for and the state the tool saved
	// to resume with. It reports empty for a reply.
	Suspension() (waitName string, state serializable.Value)

	toolCallResult()
}

type replyResult struct {
	response *CallResponse
}

func (r replyResult) Reply() (*CallResponse, bool) { return r.response, true }
func (replyResult) IsSuspended() bool              { return false }
func (replyResult) Suspension() (string, serializable.Value) {
	return "", nil
}
func (replyResult) toolCallResult() {}

type suspendedResult struct {
	waitName string
	state    serializable.Value
}

func (suspendedResult) Reply() (*CallResponse, bool) { return nil, false }
func (suspendedResult) IsSuspended() bool            { return true }
func (suspendedResult) toolCallResult()              {}

func (r suspendedResult) Suspension() (string, serializable.Value) {
	return r.waitName, r.state
}

// ToolCallResultOf is a reply. A tool that failed replies with IsError set.
func ToolCallResultOf(response *CallResponse) ToolCallResult {
	return replyResult{response: response}
}

// Suspend says the call waits for a response that comes later. waitName says
// what it waits for, prefixed with the package that waits, such as mcp.reply,
// and state is what the tool needs to resume, or nil. It returns the token
// the response must carry back, and the result that says the call is waiting.
// Once the response comes, the call is resumed with it, waitName and state.
type Suspend func(waitName string, state serializable.Value) (resumeToken serializable.Value, result ToolCallResult)

// NewSuspend makes the Suspend for one tool call. Its second result reports
// whether the Suspend was called.
func NewSuspend(resumeToken serializable.Value) (Suspend, func() bool) {
	called := false
	return func(waitName string, state serializable.Value) (serializable.Value, ToolCallResult) {
			called = true
			return resumeToken, suspendedResult{waitName: waitName, state: state}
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

func (e *SchemeToolExecutor) ResumeToolRequest(ctx context.Context, request *ResumeRequest) (ToolRequest, error) {
	if request.ToolURL == nil {
		return nil, fmt.Errorf("tool URL is required")
	}
	executor, ok := e.m[request.ToolURL.Scheme]
	if !ok {
		return nil, fmt.Errorf("no executor found for tool URL scheme: %s", request.ToolURL.Scheme)
	}
	return executor.ResumeToolRequest(ctx, request)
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
