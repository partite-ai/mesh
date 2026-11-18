package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"slices"
	"time"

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
	"github.com/partite-ai/optional"
)

// ResourceReadTool serves read_resource: it reads a resource of a
// conversation by its handle. A resource whose content mesh has is read from
// that content; any other is read from the server that knows it. Each read
// adds what it read to the conversation as a read result, which the tool
// result refers to, so no checkpoint holds a copy of it. For text, a read
// holds the part asked for with offset and limit.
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
	held, err := convo.HasResources(ctx)
	if err != nil || !held {
		return agentcontext.Static{}, err
	}
	return agentcontext.Static{Tools: []*externaltool.Definition{readResourceDefinition}}, nil
}

// ResumeToolRequest makes a queued read's reply its result, with the part of
// the resource the read saved when it was queued.
func (t *ResourceReadTool) ResumeToolRequest(_ context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	handle, _ := serializable.GetMapValue[string](resume.State, "handle")
	connectionID, _ := serializable.GetMapValue[string](resume.State, "connection_id")
	uri, _ := serializable.GetMapValue[string](resume.State, "uri")
	offset, _ := serializable.GetMapValue[int](resume.State, "offset")
	limit, _ := serializable.GetMapValue[int](resume.State, "limit")
	return &queuedReplyRequest{gateway: t.gateway, connectionID: connectionID, read: &queuedRead{Handle: handle, URI: uri, Offset: offset, Limit: limit}, reply: resume.Response}, nil
}

func (t *ResourceReadTool) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	handle, _ := serializable.GetMapValue[string](req.Input, "handle")
	offset, _ := serializable.GetMapValue[int](req.Input, "offset")
	limit, _ := serializable.GetMapValue[int](req.Input, "limit")

	found, err := req.Conversation.ResourcesByHandle(ctx, handle)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 || found[0].Resource().UserOnly() || !found[0].Resource().ReferableByModel() {
		return readError(fmt.Errorf("%q is not a resource of this conversation", handle)), nil
	}
	requested := found[0]

	switch r := requested.Resource().(type) {
	case resource.Opener:
		return &openedReadRequest{gateway: t.gateway, opener: r, read: &queuedRead{Handle: handle, Offset: offset, Limit: limit}}, nil
	case resource.Fetchable:
		request := r.ServerReadRequest()
		prepared, err := t.gateway.prepareConnection(ctx, request.ConnectionID, req.Conversation)
		if err != nil {
			return readError(err), nil
		}
		return &resourceReadRequest{
			gateway:  t.gateway,
			prepared: prepared,
			read:     &queuedRead{Handle: handle, URI: request.URI, Offset: offset, Limit: limit},
		}, nil
	}
	return readError(fmt.Errorf("resource %s cannot be read", handle)), nil
}

func readError(err error) externaltool.ToolRequest {
	return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{
		Output:  []any{serializable.VString(err.Error())},
		IsError: true,
	})
}

// openedReadRequest reads a resource whose content mesh has. It reads and
// stores when the call is committed, since that is when it may write.
type openedReadRequest struct {
	gateway *Gateway
	opener  resource.Opener
	read    *queuedRead
}

func (r *openedReadRequest) Perform(context.Context) error {
	return nil
}

func (r *openedReadRequest) Commit(ctx context.Context, _ conversation.Request, _ externaltool.Suspend) (externaltool.ToolCallResult, error) {
	rc, err := r.opener.Open(ctx)
	if errors.Is(err, resource.ErrContentNotFound) {
		return externaltool.ToolCallResultOf(&externaltool.CallResponse{
			Output:  []any{serializable.VString(fmt.Sprintf("the content of resource %s is no longer available", r.read.Handle))},
			IsError: true,
		}), nil
	}
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return nil, err
	}

	mediaType := r.opener.Summary().MediaType
	// The whole of a resource is the same bytes, so the read is held in the
	// asset that already holds them.
	var stored asset.Asset
	if assetOpener, ok := r.opener.(interface{ Asset() asset.Asset }); ok && r.read.wholeOf(mediaType, data) {
		stored = assetOpener.Asset()
	} else if stored, err = r.gateway.storeAsset(ctx, r.read.partOf(mediaType, data), mediaType); err != nil {
		return nil, err
	}
	return externaltool.ToolCallResultOf(&externaltool.CallResponse{
		Output: []any{resource.NewReadResult(stored, r.read.Handle, time.Now(), r.read.offset(), r.read.limit())},
	}), nil
}

// resourceReadRequest reads a resource from the server that knows it.
type resourceReadRequest struct {
	gateway  *Gateway
	prepared *preparedConnection
	read     *queuedRead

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

	result, err := transport.readResource(ctx, r.read.URI)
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
			serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString(r.prepared.id)},
			serializable.ObjectProperty{Key: "uri", Value: serializable.VString(r.read.URI)},
			serializable.ObjectProperty{Key: "offset", Value: serializable.VInt(r.read.Offset)},
			serializable.ObjectProperty{Key: "limit", Value: serializable.VInt(r.read.Limit)},
		))
		key := resumeTokenFor(r.prepared.request.conversationID, r.prepared.id, token)
		if err := r.async.readResourceAsync(ctx, r.read.URI, key); err != nil {
			return nil, fmt.Errorf("resource %s could not be queued: %w", r.read.Handle, err)
		}
		return result, nil
	}

	output, err := r.gateway.readOutput(ctx, r.prepared.id, r.read, r.result)
	if err != nil {
		return nil, err
	}
	return externaltool.ToolCallResultOf(&externaltool.CallResponse{Output: output}), nil
}

// queuedRead is what a read has to remember to build its output, also when a
// queued read's reply arrives: which resource, the URI it was read by, and
// which part of its text.
type queuedRead struct {
	Handle string
	URI    string
	Offset int
	Limit  int
}

func (q *queuedRead) offset() optional.Optional[int] {
	if q.Offset > 0 {
		return optional.Of(q.Offset)
	}
	return optional.Uninitialized[int]()
}

func (q *queuedRead) limit() optional.Optional[int] {
	if q.Limit > 0 {
		return optional.Of(q.Limit)
	}
	return optional.Uninitialized[int]()
}

// partOf returns the part of content the read asked for: of text, the
// characters from offset, at most limit of them; of bytes, all of them.
func (q *queuedRead) partOf(mediaType string, data []byte) []byte {
	if !resource.IsText(mediaType) {
		return data
	}
	return []byte(textPart(string(data), q.Offset, q.Limit))
}

// wholeOf reports whether the part the read asked for is all of content.
func (q *queuedRead) wholeOf(mediaType string, data []byte) bool {
	return len(q.partOf(mediaType, data)) == len(data)
}

// readOutput is a server's read as the tool result holds it. The contents
// under the URI read are the read result. Contents under other URIs, such as
// the files of a directory, are resources of their own that came with their
// content. A read that returned only those is of a directory, and says so.
func (g *Gateway) readOutput(ctx context.Context, connectionID string, read *queuedRead, result *sdk.ReadResourceResult) ([]any, error) {
	// A server that breaks the protocol can send null entries. They hold
	// nothing.
	allContents := slices.DeleteFunc(slices.Clone(result.Contents), func(contents *sdk.ResourceContents) bool { return contents == nil })
	matching := -1
	for i, contents := range allContents {
		if contents.URI == read.URI || len(allContents) == 1 {
			matching = i
			break
		}
	}

	var output []any
	if matching < 0 {
		output = append(output, serializable.VString(fmt.Sprintf("%s holds these:", read.Handle)))
	}
	for i, contents := range allContents {
		if i != matching {
			embedded, err := g.embeddedResource(ctx, connectionID, contents, nil)
			if err != nil {
				return nil, err
			}
			output = append(output, embedded)
			continue
		}
		data, mediaType := contents.Blob, contents.MIMEType
		if data == nil {
			data = []byte(contents.Text)
			if mediaType == "" {
				mediaType = "text/plain"
			}
		}
		stored, err := g.storeAsset(ctx, read.partOf(mediaType, data), mediaType)
		if err != nil {
			return nil, err
		}
		output = append(output, resource.NewReadResult(stored, read.Handle, time.Now(), read.offset(), read.limit()))
	}
	return output, nil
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
	// offset+limit can overflow, so the limit is compared with what is left.
	if limit > 0 && limit < end-offset {
		end = offset + limit
	}
	return string(runes[offset:end])
}
