package runtime

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"iter"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type Conversation struct {
	InternalID    convdb.ConversationID
	MeshID        mesh.ID
	MeshVersionID mesh.VersionID

	memoryValueQueries convdb.MemoryValueQueries
	conversationStore  *ConversationStore
}

var _ conversation.Conversation = (*Conversation)(nil)

func (c *Conversation) ID() string {
	return c.InternalID.ExternalRepresentation()
}

func (c *Conversation) Memory(requestID conversation.RequestID, nodeID string) memory.Store {
	return &memoryStore{
		db:        c.conversationStore.db,
		convID:    c.InternalID,
		requestID: requestID,
		nodeID:    nodeID,
		q:         c.memoryValueQueries,
	}
}

func (c *Conversation) GetRequests(ctx context.Context) ([]*convdb.ConversationRequest, error) {
	return c.conversationStore.GetConversationRequests(ctx, c.InternalID)
}

func (c *Conversation) AddRequest(ctx context.Context, inputName string, value serializable.Value, opts ...conversation.RequestOption) (conversation.RequestID, error) {
	req, err := c.conversationStore.AddRequest(ctx, c.InternalID, value, conversation.ApplyRequestOptions(opts...).Tags)
	if err != nil {
		return "", err
	}

	return conversation.RequestID(req.ID.ExternalRepresentation()), nil
}

func (c *Conversation) UpdateRequest(ctx context.Context, requestID conversation.RequestID, updater conversation.RequestUpdater) error {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return err
	}

	cr, err := c.conversationStore.conversationRequestQueries.GetConversationRequest(ctx, c.InternalID, parsedReqID, convdb.LockModeForShare)
	if err != nil {
		return err
	}
	if cr.Status != convdb.ConversationRequestStatusActive {
		return fmt.Errorf("request not active")
	}
	return updater(ctx, &conversationRequest{
		id:         parsedReqID,
		externalID: requestID,
		convID:     c.InternalID,
		store:      c.conversationStore,
	})
}

func (c *Conversation) GetRequestOutputs(ctx context.Context, requestID conversation.RequestID, opts ...conversation.GetRequestOutputsOption) iter.Seq2[conversation.RequestOutput, error] {
	parsedID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return func(yield func(conversation.RequestOutput, error) bool) {
			yield(conversation.RequestOutput{}, err)
		}
	}
	return c.conversationStore.GetRequestOutputs(ctx, c.InternalID, parsedID, opts...)
}

func (c *Conversation) GetRequestOutput(ctx context.Context, requestID conversation.RequestID, outputID conversation.RequestOutputID) (conversation.RequestOutput, error) {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return conversation.RequestOutput{}, err
	}
	return c.conversationStore.GetRequestOutput(ctx, c.InternalID, parsedReqID, convdb.ConversationRequestOutputID(outputID))
}

func (c *Conversation) AddArtifact(ctx context.Context, art artifact.Artifact) (artifact.Handle, error) {
	return c.conversationStore.AddArtifact(ctx, c.InternalID, art)
}

func (c *Conversation) RemoveArtifact(ctx context.Context, handle artifact.Handle) error {
	return c.conversationStore.RemoveArtifact(ctx, c.InternalID, handle)
}

func (c *Conversation) GetArtifacts(ctx context.Context) ([]artifact.Handle, error) {
	return c.conversationStore.GetArtifacts(ctx, c.InternalID)
}

func (c *Conversation) CreateCheckpoint(ctx context.Context, nodeID string, nodeState serializable.Value, responseLinks []*checkpoint.ResponseLink, actions []*checkpoint.Action) (checkpoint.Checkpoint, error) {
	return c.conversationStore.CreateCheckpoint(ctx, c.InternalID, nodeID, nodeState, responseLinks, actions)
}

func (c *Conversation) GetCheckpoint(ctx context.Context, id checkpoint.ID) (checkpoint.Checkpoint, error) {
	checkpointID, err := common.ParseID[convdb.Checkpoint](string(id))
	if err != nil {
		return nil, err
	}
	return c.conversationStore.GetCheckpoint(ctx, c.InternalID, checkpointID)
}

func (c *Conversation) GetAttachment(ctx context.Context, attachmentID string) (serializable.Value, error) {
	return c.conversationStore.GetAttachment(ctx, c.InternalID, attachmentID)
}

func (c *Conversation) UpdateAttachment(ctx context.Context, attachmentID string, updater conversation.AttachmentUpdater) error {
	return c.conversationStore.UpdateAttachment(ctx, c.InternalID, attachmentID, updater)
}

func (c *Conversation) GetRequestAttachment(ctx context.Context, requestID conversation.RequestID, attachmentID string) (serializable.Value, error) {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return nil, err
	}

	return c.conversationStore.GetRequestAttachment(ctx, c.InternalID, parsedReqID, attachmentID)
}

func (c *Conversation) UpdateRequestAttachment(ctx context.Context, requestID conversation.RequestID, attachmentID string, updater conversation.AttachmentUpdater) error {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return err
	}
	return c.conversationStore.UpdateRequestAttachment(ctx, c.InternalID, parsedReqID, attachmentID, updater)
}

type conversationRequest struct {
	id         convdb.ConversationRequestID
	externalID conversation.RequestID
	convID     convdb.ConversationID
	store      *ConversationStore
}

var _ conversation.Request = (*conversationRequest)(nil)

func (r *conversationRequest) ID() conversation.RequestID {
	return r.externalID
}

func (r *conversationRequest) AddTask(ctx context.Context, data serializable.Value, resumeToken serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeTask, data, resumeToken, optional.Optional[conversation.RequestOutputID]{})
}
func (r *conversationRequest) AddTaskResponse(ctx context.Context, data serializable.Value, inReplyTo conversation.RequestOutputID) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeTaskResponse, data, nil, optional.Of(inReplyTo))
}
func (r *conversationRequest) AddMessage(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeMessage, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *conversationRequest) AddThinking(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeThinking, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *conversationRequest) AddResponse(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeResponse, data, nil, optional.Optional[conversation.RequestOutputID]{})
}
func (r *conversationRequest) AddError(ctx context.Context, data serializable.Value) error {
	return r.addOutput(ctx, conversation.RequestOutputTypeError, data, nil, optional.Optional[conversation.RequestOutputID]{})
}

func (r *conversationRequest) Cancel(ctx context.Context) error {
	return r.store.CancelRequest(ctx, r.convID, r.id)
}

func (r *conversationRequest) addOutput(ctx context.Context, itemType conversation.RequestOutputType, data serializable.Value, resumeToken serializable.Value, inReplyTo optional.Optional[conversation.RequestOutputID]) error {
	var parsedInReplyTo optional.Optional[convdb.ConversationRequestOutputID]
	if inReplyTo.HasValue() {
		parsedInReplyTo = optional.Of(convdb.ConversationRequestOutputID(inReplyTo.Value()))
	}
	return r.store.AddRequestOutput(ctx, r.convID, r.id, itemType, data, resumeToken, parsedInReplyTo)
}

type ConversationStore struct {
	db                                   *tx.DB
	changeNotifier                       changenotifier.ChangeNotifier
	conversationQueries                  convdb.ConversationQueries
	conversationRequestQueries           convdb.ConversationRequestQueries
	conversationRequestOutputQueries     convdb.ConversationRequestOutputQueries
	conversationArtifactQueries          convdb.ConversationArtifactQueries
	memoryValueQueries                   convdb.MemoryValueQueries
	checkpointQueries                    convdb.CheckpointQueries
	checkpointActionQueries              convdb.CheckpointActionQueries
	assetQueries                         convdb.AssetQueries
	conversationAttachmentQueries        convdb.ConversationAttachmentQueries
	conversationRequestAttachmentQueries convdb.ConversationRequestAttachmentQueries
}

func NewConversationStore(db *tx.DB, changeNotifier changenotifier.ChangeNotifier) *ConversationStore {
	return &ConversationStore{
		db:                                   db,
		changeNotifier:                       changeNotifier,
		conversationQueries:                  convdb.NewConversationQueries(db),
		conversationRequestQueries:           convdb.NewConversationRequestQueries(db),
		conversationRequestOutputQueries:     convdb.NewConversationRequestOutputQueries(db),
		conversationArtifactQueries:          convdb.NewConversationArtifactQueries(db),
		memoryValueQueries:                   convdb.NewMemoryValueQueries(db),
		checkpointQueries:                    convdb.NewCheckpointQueries(db),
		checkpointActionQueries:              convdb.NewCheckpointActionQueries(db),
		assetQueries:                         convdb.NewAssetQueries(db),
		conversationAttachmentQueries:        convdb.NewConversationAttachmentQueries(db),
		conversationRequestAttachmentQueries: convdb.NewConversationRequestAttachmentQueries(db),
	}
}

// ConversationOption sets optional fields on a new conversation.
type ConversationOption func(*convdb.ConversationCreateParams)

// WithExternalID sets the client-supplied external ID of a new conversation.
func WithExternalID(externalID string) ConversationOption {
	return func(params *convdb.ConversationCreateParams) {
		params.ExternalID = optional.Of(externalID)
	}
}

// WithTags sets the tags of a new conversation.
func WithTags(tags []*common.Tag) ConversationOption {
	return func(params *convdb.ConversationCreateParams) {
		params.Tags = tags
	}
}

func (cs *ConversationStore) NewConversation(ctx context.Context, meshID mesh.ID, meshVersionID mesh.VersionID, opts ...ConversationOption) (*Conversation, error) {
	params := &convdb.ConversationCreateParams{
		MeshID:        string(meshID),
		MeshVersionID: string(meshVersionID),
	}
	for _, opt := range opts {
		opt(params)
	}

	c, err := cs.conversationQueries.CreateConversation(ctx, params)
	if err != nil {
		return nil, err
	}

	return &Conversation{
		InternalID:         c.ID,
		MeshID:             mesh.ID(c.MeshID),
		MeshVersionID:      mesh.VersionID(c.MeshVersionID),
		memoryValueQueries: cs.memoryValueQueries,
		conversationStore:  cs,
	}, nil
}

func (cs *ConversationStore) Get(ctx context.Context, id string) (*Conversation, error) {
	convoID, err := common.ParseID[convdb.Conversation](id)
	if err != nil {
		return nil, err
	}
	c, err := cs.conversationQueries.GetConversation(ctx, convoID)
	if err != nil {
		return nil, err
	}
	return &Conversation{
		InternalID:         c.ID,
		MeshID:             mesh.ID(c.MeshID),
		MeshVersionID:      mesh.VersionID(c.MeshVersionID),
		memoryValueQueries: cs.memoryValueQueries,
		conversationStore:  cs,
	}, nil
}

func (cs *ConversationStore) GetByExternalID(ctx context.Context, externalID string) (*convdb.Conversation, error) {
	return cs.conversationQueries.GetConversationByExternalID(ctx, externalID)
}

func (cs *ConversationStore) GetConversationRow(ctx context.Context, id string) (*convdb.Conversation, error) {
	convoID, err := common.ParseID[convdb.Conversation](id)
	if err != nil {
		return nil, err
	}
	return cs.conversationQueries.GetConversation(ctx, convoID)
}

func (cs *ConversationStore) GetConversationRequests(ctx context.Context, conversationID convdb.ConversationID) ([]*convdb.ConversationRequest, error) {
	return cs.conversationRequestQueries.FindConversationRequestsByConversationID(ctx, conversationID)
}

func (cs *ConversationStore) GetRequestOutputs(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID, opts ...conversation.GetRequestOutputsOption) iter.Seq2[conversation.RequestOutput, error] {
	return func(yield func(conversation.RequestOutput, error) bool) {
		nonblocking := false
		for _, opt := range opts {
			if _, ok := opt.(conversation.GetRequestOutputsOptionNonBlocking); ok {
				nonblocking = true
				break
			}
		}

		req, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeNone)
		if err != nil {
			yield(conversation.RequestOutput{}, err)
			return
		}
		var sub changenotifier.Subscription
		if !nonblocking {
			sub = cs.changeNotifier.Subscribe(changenotifier.EventTypeInsert, "conversation_request_output", changenotifier.RelatedIdEq("request_id", req.ID))
			defer sub.Close()
		}

		outputs, err := cs.conversationRequestOutputQueries.FindConversationRequestOutputsForRequestID(ctx, conversationID, req.ID)
		if err != nil {
			yield(conversation.RequestOutput{}, err)
			return
		}

		hasTerminalEvent := false
		if len(outputs) > 0 {
			last := outputs[len(outputs)-1]
			hasTerminalEvent = last.ItemType == conversation.RequestOutputTypeError || last.ItemType == conversation.RequestOutputTypeResponse || last.ItemType == conversation.RequestOutputTypeCancelled
		}

		var after optional.Optional[convdb.ConversationRequestOutputID]
		for _, opt := range opts {
			switch o := opt.(type) {
			case conversation.GetRequestOutputsOptionAfter:
				after = optional.Of(convdb.ConversationRequestOutputID(o.After))
			}
		}

		lastDeliveredSequence := int64(0)
		for _, output := range outputs {
			lastDeliveredSequence = int64(output.ID)

			if after.HasValue() && output.ID <= after.Value() {
				// Skip outputs that are before or equal to the "after" cursor
				// Note that this is done after updating lastDeliveredSequence to ensure we don't re-deliver these events later
				continue
			}

			var inReplyTo optional.Optional[conversation.RequestOutputID]
			if output.InReplyTo.HasValue() {
				inReplyTo = optional.Of(conversation.RequestOutputID(output.InReplyTo.Value()))
			}
			if !yield(conversation.RequestOutput{
				ID:          conversation.RequestOutputID(output.ID),
				OutputType:  output.ItemType,
				Data:        output.Data,
				ResumeToken: output.ResumeToken,
				InReplyTo:   inReplyTo,
			}, nil) {
				return
			}
		}

		if hasTerminalEvent {
			return
		}

		if nonblocking {
			return
		}

		for {
			event, err := sub.WaitForEvent(ctx)
			if err != nil {
				yield(conversation.RequestOutput{}, err)
				return
			}

			var eventID int64
			err = event.ScanColumn("id", &eventID)
			if err != nil {
				yield(conversation.RequestOutput{}, err)
				return
			}

			var eventData string
			err = event.ScanColumn("data", &eventData)
			if err != nil {
				yield(conversation.RequestOutput{}, fmt.Errorf("failed to scan data: %w", err))
				return
			}

			var eventType conversation.RequestOutputType
			err = event.ScanColumn("item_type", &eventType)
			if err != nil {
				yield(conversation.RequestOutput{}, fmt.Errorf("failed to scan item_type: %w", err))
				return
			}

			var resumeToken sql.NullString
			if err := event.ScanColumn("resume_token", &resumeToken); err != nil {
				yield(conversation.RequestOutput{}, fmt.Errorf("failed to scan resume_token: %w", err))
				return
			}

			var inReplyTo sql.NullInt64
			if err := event.ScanColumn("in_reply_to", &inReplyTo); err != nil {
				yield(conversation.RequestOutput{}, fmt.Errorf("failed to scan in_reply_to: %w", err))
				return
			}

			if eventID <= lastDeliveredSequence {
				// Ignore events that are not newer than the last delivered sequence
				continue
			}

			lastDeliveredSequence = eventID
			seriData, err := serializable.ReadJSON(bytes.NewReader([]byte(eventData)))
			if err != nil {
				yield(conversation.RequestOutput{}, fmt.Errorf("failed to read request output data: %w", err))
				return
			}

			var seriResumeToken serializable.Value
			if resumeToken.Valid {
				seriResumeToken, err = serializable.ReadJSON(bytes.NewReader([]byte(resumeToken.String)))
				if err != nil {
					yield(conversation.RequestOutput{}, fmt.Errorf("failed to read resume token: %w", err))
					return
				}
			}

			var inReplyToOpt optional.Optional[conversation.RequestOutputID]
			if inReplyTo.Valid {
				inReplyToOpt = optional.Of(conversation.RequestOutputID(inReplyTo.Int64))
			}

			if !yield(conversation.RequestOutput{
				ID:          conversation.RequestOutputID(eventID),
				OutputType:  eventType,
				Data:        seriData,
				ResumeToken: seriResumeToken,
				InReplyTo:   inReplyToOpt,
			}, nil) {
				return
			}

			if eventType == conversation.RequestOutputTypeError || eventType == conversation.RequestOutputTypeResponse || eventType == conversation.RequestOutputTypeCancelled {
				// If we received a terminal event, we can stop listening for further events
				return
			}
		}
	}
}

func (cs *ConversationStore) GetRequestOutput(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID, outputID convdb.ConversationRequestOutputID) (conversation.RequestOutput, error) {
	ro, err := cs.conversationRequestOutputQueries.FindConversationRequestOutput(ctx, conversationID, requestID, outputID)
	if err != nil {
		return conversation.RequestOutput{}, err
	}

	var inReplyTo optional.Optional[conversation.RequestOutputID]
	if ro.InReplyTo.HasValue() {
		inReplyTo = optional.Of(conversation.RequestOutputID(ro.InReplyTo.Value()))
	}
	return conversation.RequestOutput{
		ID:          conversation.RequestOutputID(ro.ID),
		OutputType:  ro.ItemType,
		Data:        ro.Data,
		ResumeToken: ro.ResumeToken,
		InReplyTo:   inReplyTo,
	}, nil
}

func (cs *ConversationStore) AddRequest(ctx context.Context, conversationID convdb.ConversationID, request serializable.Value, tags []*common.Tag) (*convdb.ConversationRequest, error) {
	return cs.conversationRequestQueries.CreateConversationRequest(ctx, &convdb.ConversationRequestCreateParams{
		ConversationID: conversationID,
		Request:        request,
		Status:         convdb.ConversationRequestStatusActive,
		Tags:           tags,
	})
}

func (cs *ConversationStore) CancelRequest(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID) error {
	return cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestStatusCancelled)
}

func (cs *ConversationStore) AddRequestOutput(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID, itemType conversation.RequestOutputType, data serializable.Value, resumeToken serializable.Value, inReplyTo optional.Optional[convdb.ConversationRequestOutputID]) error {
	_, err := cs.conversationRequestOutputQueries.CreateConversationRequestOutput(ctx, conversationID, requestID, itemType, data, resumeToken, inReplyTo)
	if err != nil {
		return err
	}

	switch itemType {
	case conversation.RequestOutputTypeCancelled, conversation.RequestOutputTypeError:
		_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeForUpdate)
		if err != nil {
			return err
		}
		return cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestStatusCancelled)
	case conversation.RequestOutputTypeResponse:
		_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeForUpdate)
		if err != nil {
			return err
		}
		return cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestComplete)
	default:
		// No status change
	}
	return nil
}

func (cs *ConversationStore) AddArtifact(ctx context.Context, conversationID convdb.ConversationID, rsc artifact.Artifact) (artifact.Handle, error) {
	ops := rsc.Operations()
	dbOps := make([]*convdb.ConversationArtifactOperation, 0, len(ops))
	for _, o := range rsc.Operations() {
		dbOps = append(dbOps, &convdb.ConversationArtifactOperation{
			URL:         o.URL.String(),
			Name:        o.Name,
			Description: o.Description,
			InputSchema: o.InputSchema.EncodeJSONSchema(),
		})
	}

	r, err := cs.conversationArtifactQueries.CreateConversationArtifact(ctx, &convdb.ConversationArtifactCreateParams{
		ConversationID:     conversationID,
		URL:                rsc.URL().String(),
		MimeType:           rsc.MimeType(),
		PromptInstructions: rsc.PromptInstructions(),
		Metadata:           rsc.Metadata(),
		Operations:         dbOps,
	})
	if err != nil {
		return nil, err
	}

	return artifact.NewArtifactHandle(r.HandleID, rsc), nil
}
func (cs *ConversationStore) RemoveArtifact(ctx context.Context, conversationID convdb.ConversationID, handle artifact.Handle) error {
	return cs.conversationArtifactQueries.DeleteConversationArtifactByHandleID(ctx, conversationID, handle.HandleID())
}

func (cs *ConversationStore) GetArtifacts(ctx context.Context, conversationID convdb.ConversationID) ([]artifact.Handle, error) {
	artifacts, err := cs.conversationArtifactQueries.FindConversationArtifactsByConversationID(ctx, conversationID)
	if err != nil {
		return nil, err
	}

	var res []artifact.Handle
	for _, art := range artifacts {
		u, err := url.Parse(art.URL)
		if err != nil {
			return nil, fmt.Errorf("failed to parse artifact URL %q: %w", art.URL, err)
		}
		var ops []*artifact.Operation
		for _, o := range art.Operations {
			u, err := url.Parse(o.URL)
			if err != nil {
				return nil, fmt.Errorf("failed to parse operation URL %q: %w", o.URL, err)
			}
			schema, err := messagetype.MessageTypeFromJSONSchema(o.InputSchema)
			if err != nil {
				return nil, fmt.Errorf("failed to parse operation input schema %q: %w", o.InputSchema, err)
			}
			ops = append(ops, &artifact.Operation{
				URL:         u,
				Name:        o.Name,
				Description: o.Description,
				InputSchema: schema,
			})
		}
		adapter := &conversationArtifactAdapter{
			r:            art,
			url:          u,
			assetQueries: cs.assetQueries,
			operations:   ops,
		}
		res = append(res, artifact.NewArtifactHandle(art.HandleID, adapter))
	}
	return res, nil
}

func (cs *ConversationStore) CreateCheckpoint(ctx context.Context, conversationID convdb.ConversationID, nodeID string, nodeState serializable.Value, responseLinks []*checkpoint.ResponseLink, actions []*checkpoint.Action) (checkpoint.Checkpoint, error) {
	cp, err := cs.checkpointQueries.CreateCheckpoint(ctx, &convdb.CheckpointCreateParams{
		ConversationID: conversationID,
		NodeID:         nodeID,
		NodeState:      nodeState,
		ResponseLinks:  responseLinks,
	})
	if err != nil {
		return nil, err
	}

	for _, a := range actions {
		_, err := cs.checkpointActionQueries.CreateCheckpointAction(ctx, &convdb.CheckpointActionCreateParams{
			CheckpointID: cp.ID,
			ActionID:     a.ActionID,
			ActionType:   a.ActionType,
			Target:       a.Target,
			Input:        a.Input,
			Status:       a.Status,
			Results:      serializable.NewList(a.Results...),
			IsError:      a.IsError,
		})
		if err != nil {
			return nil, err
		}
	}

	return &checkpointAdapter{
		cp:            cp,
		actionQueries: cs.checkpointActionQueries,
	}, nil
}

func (cs *ConversationStore) GetCheckpoint(ctx context.Context, conversationID convdb.ConversationID, checkpointID convdb.CheckpointID) (checkpoint.Checkpoint, error) {
	cp, err := cs.checkpointQueries.FindCheckpoint(ctx, conversationID, checkpointID)
	if err != nil {
		return nil, err
	}

	return &checkpointAdapter{
		cp:            cp,
		actionQueries: cs.checkpointActionQueries,
	}, nil
}

func (cs *ConversationStore) GetAttachment(ctx context.Context, conversationID convdb.ConversationID, attachmentID string) (serializable.Value, error) {
	attachment, err := cs.conversationAttachmentQueries.GetConversationAttachment(ctx, conversationID, attachmentID)
	if err != nil {
		return nil, err
	}
	if attachment == nil {
		return nil, nil
	}
	return attachment.Data, nil
}

func (cs *ConversationStore) UpdateAttachment(ctx context.Context, conversationID convdb.ConversationID, attachmentID string, updater conversation.AttachmentUpdater) error {
	attachment, err := cs.conversationAttachmentQueries.GetConversationAttachmentForUpdate(ctx, conversationID, attachmentID)
	if err != nil {
		return err
	}

	var data serializable.Value
	if attachment != nil {
		data = attachment.Data
	}

	newAttachment, err := updater(ctx, data)
	if err != nil {
		return err
	}
	return cs.conversationAttachmentQueries.CreateOrUpdateConversationAttachment(
		ctx,
		conversationID,
		attachmentID,
		newAttachment,
	)
}

func (cs *ConversationStore) GetRequestAttachment(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID, attachmentID string) (serializable.Value, error) {
	attachment, err := cs.conversationRequestAttachmentQueries.GetConversationRequestAttachment(ctx, requestID, attachmentID)
	if err != nil {
		return nil, err
	}
	if attachment == nil {
		return nil, nil
	}
	return attachment.Data, nil
}

func (cs *ConversationStore) UpdateRequestAttachment(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID, attachmentID string, updater conversation.AttachmentUpdater) error {
	attachment, err := cs.conversationRequestAttachmentQueries.GetConversationRequestAttachmentForUpdate(ctx, requestID, attachmentID)
	if err != nil {
		return err
	}

	var data serializable.Value
	if attachment != nil {
		data = attachment.Data
	}

	newAttachment, err := updater(ctx, data)
	if err != nil {
		return err
	}
	return cs.conversationAttachmentQueries.CreateOrUpdateConversationAttachment(
		ctx,
		conversationID,
		attachmentID,
		newAttachment,
	)
}

type conversationArtifactAdapter struct {
	r            *convdb.ConversationArtifact
	url          *url.URL
	operations   []*artifact.Operation
	assetQueries convdb.AssetQueries
}

func (c *conversationArtifactAdapter) URL() *url.URL {
	return c.url
}

func (c *conversationArtifactAdapter) MimeType() string {
	return c.r.MimeType
}

func (c *conversationArtifactAdapter) PromptInstructions() string {
	return c.r.PromptInstructions
}

func (c *conversationArtifactAdapter) Metadata() serializable.VMap {
	return c.r.Metadata
}

func (c *conversationArtifactAdapter) Operations() []*artifact.Operation {
	return c.operations
}

func (c *conversationArtifactAdapter) HasContent() bool {
	return c.url.Scheme == "asset"
}

func (c *conversationArtifactAdapter) ReadContent(ctx context.Context) ([]byte, error) {
	if c.url.Scheme != "asset" {
		return nil, fmt.Errorf("artifact %q does not have content", c.r.HandleID)
	}

	assetID, err := common.ParseID[convdb.Asset](c.url.Host)
	if err != nil {
		return nil, err
	}

	return c.assetQueries.GetAssetData(ctx, assetID)
}
