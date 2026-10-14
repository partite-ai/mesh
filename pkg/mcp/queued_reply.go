package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// resumeTokenFor is the correlation key a queued request carries: the run to
// resume, the connection the reply comes from and, for a read, what the read
// output needs.
func resumeTokenFor(conversationID, connectionID string, token serializable.Value, read *queuedRead) serializable.Value {
	properties := []serializable.ObjectProperty{
		{Key: "conversation_id", Value: serializable.VString(conversationID)},
		{Key: "connection_id", Value: serializable.VString(connectionID)},
		{Key: "token", Value: token},
	}
	if read != nil {
		properties = append(properties, serializable.ObjectProperty{Key: "resource_read", Value: serializable.NewMap(
			serializable.ObjectProperty{Key: "handle", Value: serializable.VString(read.Handle)},
			serializable.ObjectProperty{Key: "offset", Value: serializable.VInt(read.Offset)},
			serializable.ObjectProperty{Key: "limit", Value: serializable.VInt(read.Limit)},
		)})
	}
	return serializable.NewMap(properties...)
}

// CreateQueuedReplyResponse turns a relay's reply to a queued request into the
// response that resumes the run waiting on it. The correlation key says whether
// the request was a tool call or a resource read.
//
// An error the server answered with is a failed call or read, so it becomes an
// error response the agent sees, not a failure to deliver. So does a reply that
// cannot be read: reading it again would fail the same way.
func (g *Gateway) CreateQueuedReplyResponse(ctx context.Context, reply *QueueRequest, correlationKey serializable.Value) (*externaltool.CallResponse, error) {
	connectionID, ok := serializable.GetMapValue[string](correlationKey, "connection_id")
	if !ok {
		return nil, fmt.Errorf("queued reply has no connection_id")
	}

	response, err := decodeQueuedResponse(reply.Message)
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

	read, isRead := serializable.GetMapValue[serializable.VMap](correlationKey, "resource_read")
	if !isRead {
		var result sdk.CallToolResult
		if err := json.Unmarshal(response.Result, &result); err != nil {
			return unreadableReply(fmt.Errorf("the tool result: %w", err)), nil
		}
		return g.CreateToolCallResponse(ctx, connectionID, &result)
	}

	handle, _ := serializable.GetMapValue[string](read, "handle")
	offset, _ := serializable.GetMapValue[int](read, "offset")
	limit, _ := serializable.GetMapValue[int](read, "limit")
	var result sdk.ReadResourceResult
	if err := json.Unmarshal(response.Result, &result); err != nil {
		return unreadableReply(fmt.Errorf("the resource read result: %w", err)), nil
	}
	output, err := g.readOutput(ctx, handle, &result, offset, limit)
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
