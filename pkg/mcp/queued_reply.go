package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// replyWaitName is the wait of a queued call or read for the server's reply.
// The call is resumed with the raw JSON-RPC message, in a string.
const replyWaitName = "mcp.reply"

// resumeTokenFor is the correlation key a queued request carries: the run to
// resume, and the connection the reply comes from.
func resumeTokenFor(conversationID, connectionID string, token serializable.Value) serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "conversation_id", Value: serializable.VString(conversationID)},
		serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString(connectionID)},
		serializable.ObjectProperty{Key: "token", Value: token},
	)
}

// queuedReplyRequest is a queued call or read whose reply came. The call was
// made, and the reply is its result.
type queuedReplyRequest struct {
	gateway      *Gateway
	connectionID string
	// read is what a read's output needs, or nil for a tool call.
	read  *queuedRead
	reply externaltool.ResumeResponse
}

func (r *queuedReplyRequest) Perform(context.Context) error {
	return nil
}

func (r *queuedReplyRequest) Commit(ctx context.Context, _ conversation.Request, _ externaltool.Suspend) (externaltool.ToolCallResult, error) {
	message, ok := r.reply.Value.(serializable.VString)
	if r.reply.IsError || !ok {
		return externaltool.ToolCallResultOf(&externaltool.CallResponse{Output: []any{r.reply.Value}, IsError: true}), nil
	}
	response, err := r.gateway.queuedReplyResponse(ctx, json.RawMessage(message), r.connectionID, r.read)
	if err != nil {
		return nil, err
	}
	return externaltool.ToolCallResultOf(response), nil
}

// queuedReplyResponse turns a relay's reply to a queued request into the
// call's response: a tool call's when read is nil, a resource read's
// otherwise.
//
// An error the server answered with is a failed call or read, so it becomes an
// error response the agent sees, not a failure to deliver. So does a reply that
// cannot be read, and a tool result that needs input this client cannot give:
// reading it again would fail the same way.
func (g *Gateway) queuedReplyResponse(ctx context.Context, message json.RawMessage, connectionID string, read *queuedRead) (*externaltool.CallResponse, error) {
	response, err := decodeQueuedResponse(message)
	if err != nil {
		var wire *sdkjsonrpc.Error
		if !errors.As(err, &wire) {
			return unreadableReply(err), nil
		}
		return &externaltool.CallResponse{
			Output:  []any{serializable.VString(fmt.Sprintf("JSONRPC error [%v]: %s", wire.Code, wire.Message))},
			IsError: true,
		}, nil
	}

	if read == nil {
		var result sdk.CallToolResult
		if err := json.Unmarshal(response.Result, &result); err != nil {
			return unreadableReply(fmt.Errorf("the tool result: %w", err)), nil
		}
		if err := checkToolCallResult(&result); err != nil {
			return &externaltool.CallResponse{Output: []any{serializable.VString(err.Error())}, IsError: true}, nil
		}
		return g.CreateToolCallResponse(ctx, connectionID, &result)
	}

	var result sdk.ReadResourceResult
	if err := json.Unmarshal(response.Result, &result); err != nil {
		return unreadableReply(fmt.Errorf("the resource read result: %w", err)), nil
	}
	output, err := g.readOutput(ctx, connectionID, read, &result)
	if err != nil {
		return nil, err
	}
	return &externaltool.CallResponse{Output: output}, nil
}

// unreadableReply is the response to a call whose reply cannot be read.
func unreadableReply(err error) *externaltool.CallResponse {
	return &externaltool.CallResponse{
		Output:  []any{serializable.VString(fmt.Sprintf("The MCP server's reply could not be read: %v", err))},
		IsError: true,
	}
}
