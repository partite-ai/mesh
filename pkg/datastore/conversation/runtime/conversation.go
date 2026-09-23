package runtime

import (
	"context"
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
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type Conversation struct {
	InternalID       convdb.ConversationID
	MeshID           mesh.ID
	MeshVersionID    mesh.VersionID
	ConversationTags []*common.Tag

	NotificationChannelID optional.Optional[convdb.NotificationChannelID]

	conversationStore *ConversationStore
}

var _ conversation.Conversation = (*Conversation)(nil)

func (c *Conversation) ID() string {
	return c.InternalID.ExternalRepresentation()
}

func (c *Conversation) GetRequests(ctx context.Context) ([]*convdb.ConversationRequest, error) {
	return c.conversationStore.GetConversationRequests(ctx, c.InternalID)
}

func (c *Conversation) AddRequest(ctx context.Context, inputName string, value serializable.Value, opts ...conversation.RequestOption) (conversation.RequestID, error) {
	tags := conversation.ApplyRequestOptions(opts...).Tags
	req, err := c.conversationStore.AddRequest(ctx, c.InternalID, value, storedTags(tags))
	if err != nil {
		return "", err
	}

	// The request is what the participant said, so it is recorded as a turn of
	// theirs.
	if err := c.recordTurn(ctx, conversation.Turn{
		ExternalID: conversation.RequestTurnExternalID(
			conversation.RequestID(req.ID.ExternalRepresentation())),
		Role:    conversation.SpeakerRoleUser,
		Tags:    mergeTags(runtimeTags(c.ConversationTags), tags),
		Content: value,
		At:      req.CreatedAt,
	}); err != nil {
		return "", err
	}

	return conversation.RequestID(req.ID.ExternalRepresentation()), nil
}

// recordTurn passes one turn to the store's recorder. If the store has no
// recorder, nothing happens and the sequence counter is not incremented.
//
// The conversation, mesh and sequence are filled in here, so a caller sets only
// the fields specific to its turn. The sequence comes from a counter on the
// conversation, so turns are numbered from one with no gaps. The counter is
// incremented in the transaction that writes the turn, which stops two writers
// on one conversation from taking the same number.
func (c *Conversation) recordTurn(ctx context.Context, turn conversation.Turn) error {
	if c.conversationStore.recorder == nil {
		return nil
	}
	sequence, err := c.conversationStore.conversationQueries.IncrementConversationLastTurnSequence(ctx, c.InternalID)
	if err != nil {
		return err
	}
	turn.ConversationID = c.ID()
	turn.MeshID = string(c.MeshID)
	turn.Sequence = sequence
	return c.conversationStore.recorder.RecordTurn(ctx, turn)
}

// mergeTags returns the tags of a conversation and of a request together, in
// that order.
//
// Tags are a list of pairs, not a map, so one key can have several values: a
// request tagged team:ui on a conversation tagged team:platform has both.
// Only an exact duplicate is dropped, which is a pair whose key and value both
// appeared before.
func mergeTags(conversationTags, requestTags []*conversation.Tag) []*conversation.Tag {
	out := make([]*conversation.Tag, 0, len(conversationTags)+len(requestTags))
	held := make(map[conversation.Tag]bool, len(conversationTags)+len(requestTags))
	for _, tag := range append(append([]*conversation.Tag{}, conversationTags...), requestTags...) {
		if tag == nil || held[*tag] {
			continue
		}
		held[*tag] = true
		out = append(out, tag)
	}
	return out
}

// storedTags and RequestTags convert between the tags of a request as the
// runtime names them and as the database stores them. They are one pair of
// strings under two names: the runtime holds its own, so that nothing in it
// depends on the database.
func storedTags(held []*conversation.Tag) []*common.Tag {
	if held == nil {
		return nil
	}
	out := make([]*common.Tag, 0, len(held))
	for _, tag := range held {
		if tag == nil {
			continue
		}
		out = append(out, &common.Tag{Name: tag.Name, Value: tag.Value})
	}
	return out
}

func runtimeTags(held []*common.Tag) []*conversation.Tag {
	if held == nil {
		return nil
	}
	out := make([]*conversation.Tag, 0, len(held))
	for _, tag := range held {
		if tag == nil {
			continue
		}
		out = append(out, &conversation.Tag{Name: tag.Name, Value: tag.Value})
	}
	return out
}

// RequestTags reads the tags of one request. It needs no lock: the tags of a
// request are written one time, when the request is written.
// Tags are the tags of this conversation, as the runtime reads them.
func (c *Conversation) Tags() []*conversation.Tag {
	return runtimeTags(c.ConversationTags)
}

func (c *Conversation) RequestTags(ctx context.Context, requestID conversation.RequestID) ([]*conversation.Tag, error) {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return nil, err
	}
	held, err := c.conversationStore.conversationRequestQueries.GetConversationRequest(
		ctx, c.InternalID, parsedReqID, convdb.LockModeNone)
	if err != nil {
		return nil, err
	}
	return runtimeTags(held.Tags), nil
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
		id:                    parsedReqID,
		externalID:            requestID,
		convID:                c.InternalID,
		conv:                  c,
		tags:                  runtimeTags(cr.Tags),
		notificationChannelID: c.NotificationChannelID,
		store:                 c.conversationStore,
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
	conv       *Conversation
	tags       []*conversation.Tag

	notificationChannelID optional.Optional[convdb.NotificationChannelID]
	store                 *ConversationStore
}

var _ conversation.Request = (*conversationRequest)(nil)

func (r *conversationRequest) ID() conversation.RequestID {
	return r.externalID
}

func (r *conversationRequest) Tags() []*conversation.Tag {
	return r.tags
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
	output, err := r.store.AddRequestOutput(ctx, r.convID, r.id, r.notificationChannelID, itemType, data, resumeToken, parsedInReplyTo)
	if err != nil {
		return err
	}

	role, recorded := recordedOutput(itemType)
	if !recorded || r.conv == nil {
		return nil
	}
	return r.conv.recordTurn(ctx, conversation.Turn{
		ExternalID: "output:" + output.ID.ExternalRepresentation(),
		Role:       role,
		Tags:       mergeTags(runtimeTags(r.conv.ConversationTags), r.tags),
		Content:    data,
		At:         output.CreatedAt,
	})
}

// recordedOutput reports whether one kind of output is part of the conversation
// that is recorded outside it, and who produced it.
//
// What is recorded is what the agent and the participant said to each other: a
// response, a message, a task the agent sent, and the answer the participant
// gave it. Thinking is the reasoning of the agent rather than something it
// said, and an error or a cancellation is what became of a turn rather than a
// turn, so neither is recorded.
func recordedOutput(itemType conversation.RequestOutputType) (conversation.SpeakerRole, bool) {
	switch itemType {
	case conversation.RequestOutputTypeResponse,
		conversation.RequestOutputTypeMessage,
		conversation.RequestOutputTypeTask:
		return conversation.SpeakerRoleAgent, true
	case conversation.RequestOutputTypeTaskResponse:
		return conversation.SpeakerRoleUser, true
	default:
		return "", false
	}
}

type ConversationStore struct {
	db                                   *tx.DB
	changeNotifier                       changenotifier.ChangeNotifier
	conversationQueries                  convdb.ConversationQueries
	conversationRequestQueries           convdb.ConversationRequestQueries
	conversationRequestOutputQueries     convdb.ConversationRequestOutputQueries
	conversationArtifactQueries          convdb.ConversationArtifactQueries
	checkpointQueries                    convdb.CheckpointQueries
	checkpointActionQueries              convdb.CheckpointActionQueries
	assetQueries                         convdb.AssetQueries
	conversationAttachmentQueries        convdb.ConversationAttachmentQueries
	conversationRequestAttachmentQueries convdb.ConversationRequestAttachmentQueries
	notificationChannelQueries           convdb.NotificationChannelQueries
	notificationChannelQueueQueries      convdb.NotificationChannelQueueQueries

	// recorder is told about each turn of a conversation as it is written. It
	// is nil for a store that records nothing outside the conversation.
	recorder conversation.Recorder
}

// A ConversationStoreOption sets an optional attribute of a conversation store.
type ConversationStoreOption func(*ConversationStore)

// WithRecorder gives a store a recorder, which is told about each turn of a
// conversation as it is written. A store with no recorder records nothing
// outside the conversation.
func WithRecorder(recorder conversation.Recorder) ConversationStoreOption {
	return func(cs *ConversationStore) { cs.recorder = recorder }
}

func NewConversationStore(db *tx.DB, changeNotifier changenotifier.ChangeNotifier, opts ...ConversationStoreOption) *ConversationStore {
	cs := &ConversationStore{
		db:                                   db,
		changeNotifier:                       changeNotifier,
		conversationQueries:                  convdb.NewConversationQueries(db),
		conversationRequestQueries:           convdb.NewConversationRequestQueries(db),
		conversationRequestOutputQueries:     convdb.NewConversationRequestOutputQueries(db),
		conversationArtifactQueries:          convdb.NewConversationArtifactQueries(db),
		checkpointQueries:                    convdb.NewCheckpointQueries(db),
		checkpointActionQueries:              convdb.NewCheckpointActionQueries(db),
		assetQueries:                         convdb.NewAssetQueries(db),
		conversationAttachmentQueries:        convdb.NewConversationAttachmentQueries(db),
		conversationRequestAttachmentQueries: convdb.NewConversationRequestAttachmentQueries(db),
		notificationChannelQueries:           convdb.NewNotificationChannelQueries(db),
		notificationChannelQueueQueries:      convdb.NewNotificationChannelQueueQueries(db),
	}
	for _, opt := range opts {
		opt(cs)
	}
	return cs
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

// WithNotificationChannel sets the notification channel of a new conversation.
func WithNotificationChannel(id convdb.NotificationChannelID) ConversationOption {
	return func(params *convdb.ConversationCreateParams) {
		params.NotificationChannelID = optional.Of(id)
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
		InternalID:            c.ID,
		MeshID:                mesh.ID(c.MeshID),
		MeshVersionID:         mesh.VersionID(c.MeshVersionID),
		ConversationTags:      c.Tags,
		NotificationChannelID: c.NotificationChannelID,
		conversationStore:     cs,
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
		InternalID:            c.ID,
		MeshID:                mesh.ID(c.MeshID),
		MeshVersionID:         mesh.VersionID(c.MeshVersionID),
		ConversationTags:      c.Tags,
		NotificationChannelID: c.NotificationChannelID,
		conversationStore:     cs,
	}, nil
}

func (cs *ConversationStore) GetConversationRequests(ctx context.Context, conversationID convdb.ConversationID) ([]*convdb.ConversationRequest, error) {
	return cs.conversationRequestQueries.FindConversationRequestsByConversationID(ctx, conversationID)
}

// LoadInNewTx makes GetRequestOutputs run each load in its own read transaction.
func LoadInNewTx(db *tx.DB) conversation.GetRequestOutputsOption {
	return conversation.GetRequestOutputsOptionWrapLoad(func(ctx context.Context, fn func(context.Context) error) error {
		_, err := tx.DoTx(ctx, db, &tx.Opts{ReadOnly: true, ForceNewTransaction: true},
			func(ctx context.Context) (struct{}, error) { return struct{}{}, fn(ctx) })
		return err
	})
}

// GetRequestOutputs streams outputs for a request. It reads in the caller's transaction unless
// GetRequestOutputsOptionWrapLoad says otherwise. If you're making a blocking call with a sqlite db, you most likely
// want to use LoadInNewTx.
func (cs *ConversationStore) GetRequestOutputs(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID, opts ...conversation.GetRequestOutputsOption) iter.Seq2[conversation.RequestOutput, error] {
	return func(yield func(conversation.RequestOutput, error) bool) {
		nonblocking := false
		var after optional.Optional[convdb.ConversationRequestOutputID]
		var wrapLoad conversation.GetRequestOutputsOptionWrapLoad
		for _, opt := range opts {
			switch o := opt.(type) {
			case conversation.GetRequestOutputsOptionNonBlocking:
				nonblocking = true
			case conversation.GetRequestOutputsOptionAfter:
				after = optional.Of(convdb.ConversationRequestOutputID(o.After))
			case conversation.GetRequestOutputsOptionWrapLoad:
				wrapLoad = o
			}
		}
		if wrapLoad == nil {
			wrapLoad = func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
		}

		var req *convdb.ConversationRequest
		err := wrapLoad(ctx, func(ctx context.Context) error {
			var err error
			req, err = cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeNone)
			return err
		})
		if err != nil {
			yield(conversation.RequestOutput{}, err)
			return
		}
		var w changenotifier.Watcher
		if !nonblocking {
			w = cs.changeNotifier.Watch(changenotifier.EventTypeInsert, "conversation_request_output", changenotifier.RelatedIdEq("request_id", req.ID))
			defer w.Close()
		}

		// Fetch the full history (afterID: 0)- the terminal-event check must see every output, or a resumed stream
		// could miss that the request is already done.
		var outputs []*convdb.ConversationRequestOutput
		err = wrapLoad(ctx, func(ctx context.Context) error {
			var err error
			outputs, err = cs.conversationRequestOutputQueries.FindConversationRequestOutputsForRequestID(ctx, conversationID, req.ID, 0)
			return err
		})
		if err != nil {
			yield(conversation.RequestOutput{}, err)
			return
		}

		hasTerminalEvent := false
		if len(outputs) > 0 {
			last := outputs[len(outputs)-1]
			hasTerminalEvent = last.ItemType == conversation.RequestOutputTypeError || last.ItemType == conversation.RequestOutputTypeResponse || last.ItemType == conversation.RequestOutputTypeCancelled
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
			if err := w.Wait(ctx); err != nil {
				yield(conversation.RequestOutput{}, err)
				return
			}

			var outputs []*convdb.ConversationRequestOutput
			err := wrapLoad(ctx, func(ctx context.Context) error {
				var err error
				outputs, err = cs.conversationRequestOutputQueries.FindConversationRequestOutputsForRequestID(ctx, conversationID, req.ID, convdb.ConversationRequestOutputID(lastDeliveredSequence))
				return err
			})
			if err != nil {
				yield(conversation.RequestOutput{}, err)
				return
			}

			for _, output := range outputs {
				if int64(output.ID) <= lastDeliveredSequence {
					// Skip outputs the stream already delivered
					continue
				}
				lastDeliveredSequence = int64(output.ID)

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

				if output.ItemType == conversation.RequestOutputTypeError || output.ItemType == conversation.RequestOutputTypeResponse || output.ItemType == conversation.RequestOutputTypeCancelled {
					// A terminal output ends the stream
					return
				}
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

func (cs *ConversationStore) AddRequestOutput(ctx context.Context, conversationID convdb.ConversationID, requestID convdb.ConversationRequestID, notificationChannelID optional.Optional[convdb.NotificationChannelID], itemType conversation.RequestOutputType, data serializable.Value, resumeToken serializable.Value, inReplyTo optional.Optional[convdb.ConversationRequestOutputID]) (*convdb.ConversationRequestOutput, error) {
	output, err := cs.conversationRequestOutputQueries.CreateConversationRequestOutput(ctx, conversationID, requestID, itemType, data, resumeToken, inReplyTo)
	if err != nil {
		return nil, err
	}

	if notificationChannelID.HasValue() {
		if err := cs.queueNotification(ctx, notificationChannelID.Value(), output.ID); err != nil {
			return nil, err
		}
	}

	switch itemType {
	case conversation.RequestOutputTypeCancelled, conversation.RequestOutputTypeError:
		_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeForUpdate)
		if err != nil {
			return nil, err
		}
		if err := cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestStatusCancelled); err != nil {
			return nil, err
		}
	case conversation.RequestOutputTypeResponse:
		_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeForUpdate)
		if err != nil {
			return nil, err
		}
		if err := cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestComplete); err != nil {
			return nil, err
		}
	default:
		// No status change
	}
	return output, nil
}

// queueNotification allocates the next channel offset and inserts the queue entry, in the caller's transaction.
// The counter update locks the counter row until the transaction ends, so writers on one channel serialize.
func (cs *ConversationStore) queueNotification(ctx context.Context, channelID convdb.NotificationChannelID, outputID convdb.ConversationRequestOutputID) error {
	offset, err := cs.notificationChannelQueries.IncrementNotificationChannelLastOffset(ctx, channelID)
	if err != nil {
		return err
	}
	return cs.notificationChannelQueueQueries.CreateNotificationChannelQueueEntry(ctx, channelID, offset, outputID)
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
