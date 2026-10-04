package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// ResourceReadTool serves read_resource: it reads a resource of a
// conversation by its handle. A resource a server returned is read from that
// server; one mesh made is read from its asset. Text comes back as text, a
// part of it when offset and limit are given. Bytes come back as an asset the
// result refers to, so no checkpoint holds a copy of them.
type ResourceReadTool struct {
	gateway *Gateway
}

// ResourceReadTool returns the executor of read_resource.
func (g *Gateway) ResourceReadTool() *ResourceReadTool {
	return &ResourceReadTool{gateway: g}
}

var _ externaltool.ToolExecutor = (*ResourceReadTool)(nil)

func (t *ResourceReadTool) HandleToolRequest(ctx context.Context, req *externaltool.CallRequest) error {
	output, queued, err := t.read(ctx, req)
	if err != nil {
		return req.Replier.Reply(&externaltool.CallResponse{
			Output:  []any{serializable.VString(err.Error())},
			IsError: true,
		})
	}
	if queued {
		// The read went on a queue, and its reply resumes the run.
		return nil
	}
	return req.Replier.Reply(&externaltool.CallResponse{Output: output})
}

// read reads the resource, or queues the read when the connection is a tunnel
// and reports queued.
func (t *ResourceReadTool) read(ctx context.Context, req *externaltool.CallRequest) (output []any, queued bool, err error) {
	handle, _ := serializable.GetMapValue[string](req.Input, "handle")
	offset, _ := serializable.GetMapValue[int](req.Input, "offset")
	limit, _ := serializable.GetMapValue[int](req.Input, "limit")

	resources, err := req.Conversation.Resources(ctx)
	if err != nil {
		return nil, false, err
	}
	var held *resource.Resource
	for _, r := range resources {
		if r.Handle == handle {
			held = r
			break
		}
	}
	if held == nil {
		return nil, false, fmt.Errorf("%q is not a resource of this conversation", handle)
	}

	if assetID, ok := resource.AssetOf(&held.Descriptor); ok {
		stored, err := req.Conversation.GetAsset(ctx, assetID)
		if err != nil {
			return nil, false, err
		}
		if !resource.IsText(stored.ContentType()) {
			return []any{resource.Reference(held.Handle), resource.AssetReference(assetID)}, false, nil
		}
		data, err := asset.ReadAll(ctx, stored)
		if err != nil {
			return nil, false, err
		}
		return []any{resource.Reference(held.Handle), serializable.VString(textPart(string(data), offset, limit))}, false, nil
	}

	connectionID, ok := resource.ConnectionOf(held.Source)
	if !ok {
		return nil, false, fmt.Errorf("resource %s cannot be read", handle)
	}
	transport, release, err := t.gateway.conversationTransport(ctx, connectionID, req.Conversation)
	if err != nil {
		return nil, false, err
	}
	defer release()

	if async, ok := transport.(asyncTransport); ok {
		resumeToken := resumeTokenFor(req, connectionID, &queuedRead{Handle: held.Handle, Offset: offset, Limit: limit})
		if err := async.readResourceAsync(ctx, held.URI, resumeToken); err != nil {
			return nil, false, fmt.Errorf("resource %s could not be read: %w", handle, err)
		}
		return nil, true, nil
	}

	result, err := transport.readResource(ctx, held.URI)
	if err != nil {
		return nil, false, fmt.Errorf("resource %s could not be read: %w", handle, err)
	}
	output, err = t.gateway.readOutput(ctx, held.Handle, result, offset, limit)
	return output, false, err
}

// queuedRead is what a queued read has to remember to build its output when
// the reply arrives: which resource, and which part of its text.
type queuedRead struct {
	Handle string
	Offset int
	Limit  int
}

// readOutput is a read as the tool result holds it: the resource, then each of
// its contents. Text is cut to the part asked for. Bytes are stored as an asset
// the result refers to.
func (g *Gateway) readOutput(ctx context.Context, handle string, result *sdk.ReadResourceResult, offset, limit int) ([]any, error) {
	output := []any{resource.Reference(handle)}
	for _, contents := range result.Contents {
		part, err := g.contentsOutput(ctx, contents, offset, limit)
		if err != nil {
			return nil, err
		}
		output = append(output, part)
	}
	return output, nil
}

// contentsOutput is one contents block of a read, as the result holds it.
func (g *Gateway) contentsOutput(ctx context.Context, contents *sdk.ResourceContents, offset, limit int) (serializable.Value, error) {
	if contents.Blob == nil {
		return serializable.VString(textPart(contents.Text, offset, limit)), nil
	}
	if resource.IsText(contents.MIMEType) {
		return serializable.VString(textPart(string(contents.Blob), offset, limit)), nil
	}
	stored, err := g.storeAsset(ctx, contents.Blob, contents.MIMEType)
	if err != nil {
		return nil, err
	}
	return resource.AssetReference(stored.ID()), nil
}

// textPart returns the part of a text the agent asked for, counted in
// characters. With neither offset nor limit, it is the whole text.
func textPart(text string, offset, limit int) string {
	runes := []rune(text)
	if offset < 0 {
		offset = 0
	}
	if offset > len(runes) {
		offset = len(runes)
	}
	end := len(runes)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return string(runes[offset:end])
}
