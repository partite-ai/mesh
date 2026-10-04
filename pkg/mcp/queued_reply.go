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
func resumeTokenFor(req *externaltool.CallRequest, connectionID string, read *queuedRead) serializable.Value {
	properties := []serializable.ObjectProperty{
		{Key: "conversation_id", Value: serializable.VString(req.Conversation.ID())},
		{Key: "connection_id", Value: serializable.VString(connectionID)},
		{Key: "token", Value: req.Replier.GetResumeToken()},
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
// error response the agent sees, not a failure to deliver.
func (g *Gateway) CreateQueuedReplyResponse(ctx context.Context, reply *QueueRequest, correlationKey serializable.Value) (*externaltool.CallResponse, error) {
	connectionID, ok := serializable.GetMapValue[string](correlationKey, "connection_id")
	if !ok {
		return nil, fmt.Errorf("queued reply has no connection_id")
	}

	response, err := decodeQueuedResponse(reply.Message)
	if err != nil {
		var wire *sdkjsonrpc.Error
		if !errors.As(err, &wire) {
			return nil, err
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
			return nil, fmt.Errorf("failed to unmarshal tool result: %w", err)
		}
		return g.CreateToolCallResponse(ctx, connectionID, &result)
	}

	handle, _ := serializable.GetMapValue[string](read, "handle")
	offset, _ := serializable.GetMapValue[int](read, "offset")
	limit, _ := serializable.GetMapValue[int](read, "limit")
	var result sdk.ReadResourceResult
	if err := json.Unmarshal(response.Result, &result); err != nil {
		return nil, fmt.Errorf("failed to unmarshal resource read result: %w", err)
	}
	output, err := g.readOutput(ctx, handle, &result, offset, limit)
	if err != nil {
		return nil, err
	}
	return &externaltool.CallResponse{Output: output}, nil
}
