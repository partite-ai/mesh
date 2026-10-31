package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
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

// readResourceDefinition is read_resource as an agent is offered it.
var readResourceDefinition = func() *externaltool.Definition {
	schema, err := messagetype.MessageTypeFromRawJSONSchema(json.RawMessage(`{
  "type": "object",
  "properties": {
    "handle": {"type": "string", "description": "The handle of the resource to read, such as r1."},
    "offset": {"type": "integer", "minimum": 0, "description": "For text, the character to start at. Leave it out to start at the beginning."},
    "limit": {"type": "integer", "minimum": 1, "description": "For text, how many characters to read. Leave it out to read to the end."}
  },
  "required": ["handle"]
}`))
	if err != nil {
		panic(err)
	}
	return &externaltool.Definition{
		URL:         &url.URL{Scheme: resource.ReadToolScheme, Opaque: resource.ReadToolName},
		Name:        resource.ReadToolName,
		Description: "Read a resource of this conversation by its handle. Text over the size shown inline can be read in parts with offset and limit. A resource with nothing to read answers with an error.",
		MessageType: schema,
	}
}()

// ResourceReaderDescriber says a resource: URL calls read_resource, as
// boundary rules see it, and what input it takes.
var ResourceReaderDescriber boundary.ToolDescriber = resourceReaderDescriber{}

type resourceReaderDescriber struct{}

func (resourceReaderDescriber) DescribeTool(*url.URL) (boundary.Tool, error) {
	return boundary.ResourceReaderTool(), nil
}

func (resourceReaderDescriber) PrepareToolInput(context.Context, conversation.Conversation, *url.URL) (boundary.ToolInputFetch, error) {
	return boundary.FixedToolInput(readResourceDefinition.MessageType), nil
}

// PrepareAllowedContext offers read_resource once the conversation holds a
// resource to read, when allowed reports true for it.
func (t *ResourceReadTool) PrepareAllowedContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, allowed func(boundary.Provided) bool) (agentcontext.Context, error) {
	if !allowed(boundary.ResourceReaderTool()) {
		return agentcontext.Static{}, nil
	}
	held, err := convo.Resources(ctx)
	if err != nil || len(held) == 0 {
		return agentcontext.Static{}, err
	}
	return agentcontext.Static{Tools: []*externaltool.Definition{readResourceDefinition}}, nil
}

// ResumeToolRequest makes a queued read's reply its result, with the part of
// the resource the read saved when it was queued.
func (t *ResourceReadTool) ResumeToolRequest(_ context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	handle, _ := serializable.GetMapValue[string](resume.State, "handle")
	offset, _ := serializable.GetMapValue[int](resume.State, "offset")
	limit, _ := serializable.GetMapValue[int](resume.State, "limit")
	return &queuedReplyRequest{gateway: t.gateway, read: &queuedRead{Handle: handle, Offset: offset, Limit: limit}, reply: resume.Response}, nil
}

func (t *ResourceReadTool) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	handle, _ := serializable.GetMapValue[string](req.Input, "handle")
	offset, _ := serializable.GetMapValue[int](req.Input, "offset")
	limit, _ := serializable.GetMapValue[int](req.Input, "limit")

	resources, err := req.Conversation.Resources(ctx)
	if err != nil {
		return nil, err
	}
	var held *resource.Resource
	for _, r := range resources {
		if r.Handle == handle {
			held = r
			break
		}
	}
	if held == nil {
		return readError(fmt.Errorf("%q is not a resource of this conversation", handle)), nil
	}

	if assetID, ok := resource.AssetOf(&held.Descriptor); ok {
		stored, err := req.Conversation.GetAsset(ctx, assetID)
		if errors.Is(err, asset.ErrNotFound) {
			return readError(fmt.Errorf("the content of resource %s is no longer available", handle)), nil
		}
		if err != nil {
			return nil, err
		}
		if !resource.IsText(stored.ContentType()) {
			return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{
				Output: []any{resource.Reference(held.Handle), resource.AssetReference(assetID)},
			}), nil
		}
		data, err := asset.ReadAll(ctx, stored)
		if err != nil {
			return nil, err
		}
		return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{
			Output: []any{resource.Reference(held.Handle), serializable.VString(textPart(string(data), offset, limit))},
		}), nil
	}

	connectionID, ok := resource.ConnectionOf(held.Source)
	if !ok {
		return readError(fmt.Errorf("resource %s cannot be read", handle)), nil
	}
	prepared, err := t.gateway.prepareConnection(ctx, connectionID, req.Conversation)
	if err != nil {
		return readError(err), nil
	}
	return &resourceReadRequest{
		gateway:  t.gateway,
		prepared: prepared,
		read:     &queuedRead{Handle: held.Handle, Offset: offset, Limit: limit},
		uri:      held.URI,
	}, nil
}

func readError(err error) externaltool.ToolRequest {
	return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{
		Output:  []any{serializable.VString(err.Error())},
		IsError: true,
	})
}

// resourceReadRequest reads a resource from the server that returned it.
type resourceReadRequest struct {
	gateway  *Gateway
	prepared *preparedConnection
	read     *queuedRead
	uri      string

	async   asyncTransport
	release func()
	result  *sdk.ReadResourceResult
}

func (r *resourceReadRequest) Perform(ctx context.Context) error {
	transport, release, err := r.gateway.pool.transport(ctx, r.prepared.connection, r.prepared.request)
	if err != nil {
		return err
	}
	if async, ok := transport.(asyncTransport); ok {
		r.async = async
		r.release = release
		return nil
	}
	defer release()

	result, err := transport.readResource(ctx, r.uri)
	if err != nil {
		return errors.Enhanced(fmt.Errorf("resource %s could not be read: %w", r.read.Handle, err)).
			WithUserMessage(fmt.Sprintf("resource %s could not be read: %v", r.read.Handle, err))
	}
	r.result = result
	return nil
}

func (r *resourceReadRequest) Commit(ctx context.Context, _ conversation.Request, suspend externaltool.Suspend) (externaltool.ToolCallResult, error) {
	if r.async != nil {
		defer r.release()
		token, result := suspend(replyWaitName, serializable.NewMap(
			serializable.ObjectProperty{Key: "handle", Value: serializable.VString(r.read.Handle)},
			serializable.ObjectProperty{Key: "offset", Value: serializable.VInt(r.read.Offset)},
			serializable.ObjectProperty{Key: "limit", Value: serializable.VInt(r.read.Limit)},
		))
		key := resumeTokenFor(r.prepared.request.conversationID, r.prepared.id, token)
		if err := r.async.readResourceAsync(ctx, r.uri, key); err != nil {
			return nil, fmt.Errorf("resource %s could not be queued: %w", r.read.Handle, err)
		}
		return result, nil
	}

	output, err := r.gateway.readOutput(ctx, r.read.Handle, r.result, r.read.Offset, r.read.Limit)
	if err != nil {
		return nil, err
	}
	return externaltool.ToolCallResultOf(&externaltool.CallResponse{Output: output}), nil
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
