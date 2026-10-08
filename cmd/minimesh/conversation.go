package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"iter"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type memConversationStore struct {
	conversations map[string]*memConversation
}

func (s *memConversationStore) New(ctx context.Context) (conversation.Conversation, error) {
	id := fmt.Sprintf("convo-%d", len(s.conversations)+1)
	c := &memConversation{
		id:          id,
		requests:    make(map[conversation.RequestID]chan conversation.RequestOutput),
		checkpoints: make(map[string]*memCheckpoint),
	}
	s.conversations[id] = c
	return c, nil
}

func (s *memConversationStore) Get(ctx context.Context, convoID string) (conversation.Conversation, error) {
	if convo, ok := s.conversations[convoID]; ok {
		return convo, nil
	}
	return nil, fmt.Errorf("conversation not found")
}

type memConversation struct {
	id          string
	requests    map[conversation.RequestID]chan conversation.RequestOutput
	requestTags map[conversation.RequestID][]*conversation.Tag
	resources   []*resource.Resource
	checkpoints map[string]*memCheckpoint
}

func (c *memConversation) ID() string {
	return c.id
}

func (c *memConversation) AddRequest(ctx context.Context, inputName string, value serializable.Value, opts ...conversation.RequestOption) (conversation.RequestID, error) {
	id := len(c.requests) + 1
	rid := conversation.RequestID(fmt.Sprintf("%s-%d", c.id, id))
	c.requests[rid] = make(chan conversation.RequestOutput, 10)
	if c.requestTags == nil {
		c.requestTags = make(map[conversation.RequestID][]*conversation.Tag)
	}
	c.requestTags[rid] = conversation.ApplyRequestOptions(opts...).Tags
	return rid, nil
}

// Tags are the tags of this conversation. A conversation held in memory carries
// none of its own, so every tag a request reads is one of that request.
func (c *memConversation) Tags() []*conversation.Tag { return nil }
func (c *memConversation) TracingEnabled() bool      { return true }

func (c *memConversation) RequestTags(ctx context.Context, requestID conversation.RequestID) ([]*conversation.Tag, error) {
	return c.requestTags[requestID], nil
}

func (c *memConversation) UpdateRequest(ctx context.Context, requestID conversation.RequestID, updater conversation.RequestUpdater) error {
	return updater(ctx, &memConversationRequest{
		conv:      c,
		requestID: requestID,
		tags:      c.requestTags[requestID],
	})
}

func (c *memConversation) CancelRequest(ctx context.Context, requestID conversation.RequestID) error {
	req := &memConversationRequest{conv: c, requestID: requestID}
	return req.addOutput(ctx, conversation.RequestOutputTypeCancelled, serializable.VString("request was cancelled"), nil, optional.Optional[conversation.RequestOutputID]{})
}

func (c *memConversation) GetRequestOutputs(ctx context.Context, requestID conversation.RequestID, opts ...conversation.GetRequestOutputsOption) iter.Seq2[conversation.RequestOutput, error] {
	ch, exists := c.requests[requestID]
	if !exists {
		return func(yield func(conversation.RequestOutput, error) bool) {
			yield(conversation.RequestOutput{}, fmt.Errorf("request not found: %s", requestID))
		}
	}
	return func(yield func(conversation.RequestOutput, error) bool) {
		for output := range ch {
			if !yield(output, nil) {
				break
			}
		}
	}
}

func (c *memConversation) GetRequestOutput(ctx context.Context, requestID conversation.RequestID, outputID conversation.RequestOutputID) (conversation.RequestOutput, error) {
	return conversation.RequestOutput{}, fmt.Errorf("not implemented")
}

// AddResource adds a resource, or returns the one already added from the same
// source and URI.
func (c *memConversation) AddResource(ctx context.Context, descriptor *resource.Descriptor) (*resource.Resource, error) {
	for _, r := range c.resources {
		if r.Source == descriptor.Source && r.URI == descriptor.URI {
			return r, nil
		}
	}
	r := &resource.Resource{Handle: fmt.Sprintf("r%d", len(c.resources)+1), Descriptor: *descriptor}
	c.resources = append(c.resources, r)
	return r, nil
}

func (c *memConversation) Resources(ctx context.Context) ([]*resource.Resource, error) {
	return c.resources, nil
}

// GetAsset fails: a conversation held in memory has nowhere to keep assets.
func (c *memConversation) GetAsset(ctx context.Context, id string) (asset.Asset, error) {
	return nil, fmt.Errorf("assets are not supported")
}

func (c *memConversation) CreateCheckpoint(ctx context.Context, nodeID string, nodeState serializable.Value, responseLinks []*checkpoint.ResponseLink, actions []*checkpoint.Action) (checkpoint.Checkpoint, error) {
	cp := &memCheckpoint{
		id:        checkpoint.ID(fmt.Sprintf("%d", len(c.checkpoints)+1)),
		nodeID:    nodeID,
		responses: responseLinks,
		nodeState: nodeState,
		actions:   actions,
	}
	c.checkpoints[string(cp.id)] = cp
	return cp, nil
}

func (c *memConversation) GetCheckpoint(ctx context.Context, id checkpoint.ID) (checkpoint.Checkpoint, error) {
	if cp, ok := c.checkpoints[string(id)]; ok {
		return cp, nil
	}
	return nil, fmt.Errorf("checkpoint not found")
}

func (c *memConversation) GetAttachment(ctx context.Context, attachmentID string) (serializable.Value, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *memConversation) UpdateAttachment(ctx context.Context, attachmentID string, updater conversation.AttachmentUpdater) error {
	return fmt.Errorf("not implemented")
}

func (c *memConversation) GetRequestAttachment(ctx context.Context, requestID conversation.RequestID, attachmentID string) (serializable.Value, error) {
	return nil, fmt.Errorf("not implemented")
}

func (c *memConversation) UpdateRequestAttachment(ctx context.Context, requestID conversation.RequestID, attachmentID string, updater conversation.AttachmentUpdater) error {
	return fmt.Errorf("not implemented")
}

type memConversationRequest struct {
	conv      *memConversation
	requestID conversation.RequestID
	tags      []*conversation.Tag
}

func (r *memConversationRequest) ID() conversation.RequestID {
	return r.requestID
}

func (r *memConversationRequest) Tags() []*conversation.Tag {
	return r.tags
}

func (r *memConversationRequest) AddTask(ctx context.Context, data serializable.Value, resumeToken serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeTask, data, resumeToken, optional.Optional[conversation.RequestOutputID]{})
}
func (r *memConversationRequest) AddTaskResponse(ctx context.Context, data serializable.Value, inReplyTo conversation.RequestOutputID) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeTaskResponse, data, nil, optional.Of(inReplyTo))
}
func (r *memConversationRequest) AddMessage(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeMessage, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *memConversationRequest) AddThinking(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeThinking, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *memConversationRequest) AddResponse(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeResponse, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *memConversationRequest) AddError(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeError, data, nil, optional.Optional[conversation.RequestOutputID]{})
}

func (r *memConversationRequest) addOutput(ctx context.Context, itemType conversation.RequestOutputType, data serializable.Value, resumeToken serializable.Value, inReplyTo optional.Optional[conversation.RequestOutputID]) error {
	ch, exists := r.conv.requests[r.requestID]
	if !exists {
		return fmt.Errorf("request not found: %s", r.requestID)
	}
	ch <- conversation.RequestOutput{
		ID:          conversation.RequestOutputID(len(ch)),
		OutputType:  itemType,
		Data:        data,
		ResumeToken: resumeToken,
		InReplyTo:   inReplyTo,
	}
	return nil
}

func newID[T ~string]() T {
	// Generate a random ID
	idBytes := make([]byte, 16)
	_, _ = rand.Read(idBytes)
	id := hex.EncodeToString(idBytes)
	return T(id)
}
