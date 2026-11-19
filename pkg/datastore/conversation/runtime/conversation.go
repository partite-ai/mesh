package runtime

import (
	"context"
	"database/sql"
	"fmt"
	"iter"
	"net/url"
	"strconv"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	tracedb "github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

type Conversation struct {
	InternalID       convdb.ConversationID
	MeshID           mesh.ID
	MeshVersionID    mesh.VersionID
	ConversationTags []*common.Tag

	NotificationChannelID      optional.Optional[convdb.NotificationChannelID]
	ConversationTracingEnabled bool

	ExternalID optional.Optional[string]
	// RouteID is the route the conversation was started through, if any.
	RouteID optional.Optional[string]

	// AccessPointID is the access point the conversation was created
	// through, or empty. Its boundaries apply to everything done in the
	// conversation, whoever does it.
	AccessPointID string

	conversationStore *ConversationStore
}

var _ conversation.Conversation = (*Conversation)(nil)

func (c *Conversation) ID() string {
	return c.InternalID.ExternalRepresentation()
}

// ActiveRequestIDs returns the IDs of the conversation's active requests, in
// the order they were made. It reads nothing else of them, so a conversation
// of many requests with large inputs costs no more than one of a few.
func (c *Conversation) ActiveRequestIDs(ctx context.Context) ([]conversation.RequestID, error) {
	active, err := c.conversationStore.conversationRequestQueries.FindRequestsOfConversationsWithStatus(ctx, []convdb.ConversationID{c.InternalID}, convdb.ConversationRequestStatusActive, convdb.LockModeNone)
	if err != nil {
		return nil, err
	}
	ids := make([]conversation.RequestID, len(active))
	for i, request := range active {
		ids[i] = conversation.RequestID(request.ID.ExternalRepresentation())
	}
	return ids, nil
}

func (c *Conversation) GetRequests(ctx context.Context) ([]*convdb.ConversationRequest, error) {
	return c.conversationStore.GetConversationRequests(ctx, c.InternalID)
}

// RequestsAfter returns up to limit requests of the conversation that come
// after the request afterID, oldest first. An afterID of 0 starts at the first
// request.
func (c *Conversation) RequestsAfter(ctx context.Context, afterID convdb.ConversationRequestID, limit int) ([]*convdb.ConversationRequest, error) {
	return c.conversationStore.conversationRequestQueries.FindConversationRequestsAfter(ctx, c.InternalID, afterID, limit)
}

// RequestStatusOutputs returns the outputs that give each of these requests
// its status: the outputs that end it, and its first openTaskLimit tasks that
// have no response, in the order they were written.
func (c *Conversation) RequestStatusOutputs(ctx context.Context, requestIDs []convdb.ConversationRequestID, openTaskLimit int) (map[convdb.ConversationRequestID][]conversation.RequestOutput, error) {
	rows, err := c.conversationStore.conversationRequestOutputQueries.FindRequestStatusOutputs(ctx, requestIDs, openTaskLimit)
	if err != nil {
		return nil, err
	}
	outputs := make(map[convdb.ConversationRequestID][]conversation.RequestOutput, len(requestIDs))
	for _, row := range rows {
		var inReplyTo optional.Optional[conversation.RequestOutputID]
		if row.InReplyTo.HasValue() {
			inReplyTo = optional.Of(conversation.RequestOutputID(row.InReplyTo.Value()))
		}
		outputs[row.RequestID] = append(outputs[row.RequestID], conversation.RequestOutput{
			ID:          conversation.RequestOutputID(row.ID),
			OutputType:  row.ItemType,
			Data:        row.Data,
			ResumeToken: row.ResumeToken,
			InReplyTo:   inReplyTo,
		})
	}
	return outputs, nil
}

// GetRequest returns one request of this conversation.
func (c *Conversation) GetRequest(ctx context.Context, requestID conversation.RequestID) (*convdb.ConversationRequest, error) {
	parsedID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return nil, sql.ErrNoRows
	}
	return c.conversationStore.conversationRequestQueries.GetConversationRequest(ctx, c.InternalID, parsedID, convdb.LockModeNone)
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
	seen := make(map[conversation.Tag]bool, len(conversationTags)+len(requestTags))
	for _, tag := range append(append([]*conversation.Tag{}, conversationTags...), requestTags...) {
		if tag == nil || seen[*tag] {
			continue
		}
		seen[*tag] = true
		out = append(out, tag)
	}
	return out
}

// storedTags and RequestTags convert between the tags of a request as the
// runtime names them and as the database stores them. They are one pair of
// strings under two names: the runtime holds its own, so that nothing in it
// depends on the database.
func storedTags(tags []*conversation.Tag) []*common.Tag {
	if tags == nil {
		return nil
	}
	out := make([]*common.Tag, 0, len(tags))
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		out = append(out, &common.Tag{Name: tag.Name, Value: tag.Value})
	}
	return out
}

func runtimeTags(tags []*common.Tag) []*conversation.Tag {
	if tags == nil {
		return nil
	}
	out := make([]*conversation.Tag, 0, len(tags))
	for _, tag := range tags {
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

// TracingEnabled is whether the runtime traces this conversation.
func (c *Conversation) TracingEnabled() bool {
	return c.ConversationTracingEnabled
}

func (c *Conversation) RequestTags(ctx context.Context, requestID conversation.RequestID) ([]*conversation.Tag, error) {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return nil, err
	}
	request, err := c.conversationStore.conversationRequestQueries.GetConversationRequest(
		ctx, c.InternalID, parsedReqID, convdb.LockModeNone)
	if err != nil {
		return nil, err
	}
	return runtimeTags(request.Tags), nil
}

func (c *Conversation) UpdateRequest(ctx context.Context, requestID conversation.RequestID, updater conversation.RequestUpdater) error {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return err
	}

	cr, err := c.conversationStore.conversationRequestQueries.GetConversationRequest(ctx, c.InternalID, parsedReqID, convdb.LockModeForUpdate)
	if err != nil {
		return err
	}
	if cr.Status != convdb.ConversationRequestStatusActive {
		return conversation.ErrRequestNotActive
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

func (c *Conversation) RequestActive(ctx context.Context, requestID conversation.RequestID) (bool, error) {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return false, err
	}
	cr, err := c.conversationStore.conversationRequestQueries.GetConversationRequest(ctx, c.InternalID, parsedReqID, convdb.LockModeNone)
	if err != nil {
		return false, err
	}
	return cr.Status == convdb.ConversationRequestStatusActive, nil
}

// CancelRequest cancels an active request by adding a cancelled output, which
// ends its output stream.
//
// It locks the request for update before it reads the status, so it waits for
// an update of the request to commit.
func (c *Conversation) CancelRequest(ctx context.Context, requestID conversation.RequestID) error {
	parsedReqID, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return err
	}

	cr, err := c.conversationStore.conversationRequestQueries.GetConversationRequest(ctx, c.InternalID, parsedReqID, convdb.LockModeForUpdate)
	if err != nil {
		return err
	}
	if cr.Status != convdb.ConversationRequestStatusActive {
		return errors.Enhanced(conversation.ErrRequestNotActive).WithCategory(errors.ErrorCategoryConflict).WithUserMessage("request is not active")
	}

	_, err = c.conversationStore.AddRequestOutput(ctx, c.InternalID, parsedReqID, c.NotificationChannelID, conversation.RequestOutputTypeCancelled, serializable.VString("request was cancelled"), nil, optional.Optional[convdb.ConversationRequestOutputID]{})
	if err != nil {
		return err
	}
	return eventhooks.OnRequestCancelled(eventhooks.WithHooks(ctx, c, requestID, c.conversationStore.eventHooks...))
}

func (c *Conversation) FailRequest(ctx context.Context, requestID conversation.RequestID, cause error) error {
	return c.UpdateRequest(trace.ForConversation(ctx, c), requestID, func(ctx context.Context, req conversation.Request) error {
		message := cause.Error()
		if withMessage, ok := errors.AsT[errors.ErrorWithMessage](cause); ok {
			message = withMessage.ErrorMessage()
		}
		return req.AddError(ctx, serializable.VString(message))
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

func (c *Conversation) AddResource(ctx context.Context, r resource.Resource) (resource.Handle, error) {
	return c.conversationStore.AddResource(ctx, c.InternalID, r)
}

func (c *Conversation) Resources(ctx context.Context) ([]resource.Handle, error) {
	return c.conversationStore.Resources(ctx, c.InternalID, nil)
}

func (c *Conversation) ResourcesByHandle(ctx context.Context, handles ...string) ([]resource.Handle, error) {
	if len(handles) == 0 {
		return nil, nil
	}
	return c.conversationStore.Resources(ctx, c.InternalID, handles)
}

func (c *Conversation) HasResources(ctx context.Context) (bool, error) {
	return c.conversationStore.conversationResourceQueries.HasConversationResources(ctx, c.InternalID)
}

func (c *Conversation) ResourceArgumentMediaTypes(ctx context.Context) ([]string, error) {
	return c.conversationStore.conversationResourceQueries.FindConversationResourceArgumentMediaTypes(ctx, c.InternalID)
}

func (c *Conversation) GetAttachment(ctx context.Context, attachmentID string) (serializable.Value, error) {
	return c.conversationStore.GetAttachment(ctx, c.InternalID, attachmentID)
}

func (c *Conversation) UpdateAttachment(ctx context.Context, attachmentID string, updater conversation.AttachmentUpdater) error {
	return c.conversationStore.UpdateAttachment(ctx, c.InternalID, attachmentID, updater)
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
	if err := r.addOutput(ctx, conversation.RequestOutputTypeResponse, data, nil, optional.Optional[conversation.RequestOutputID]{}); err != nil {
		return err
	}
	return eventhooks.OnRequestComplete(eventhooks.WithHooks(ctx, r.conv, r.externalID, r.store.eventHooks...), data)
}
func (r *conversationRequest) AddError(ctx context.Context, data serializable.Value) error {
	if err := r.addOutput(ctx, conversation.RequestOutputTypeError, data, nil, optional.Optional[conversation.RequestOutputID]{}); err != nil {
		return err
	}
	// The request has failed already, so a hook's error can't stop it.
	if err := eventhooks.OnRequestFailed(eventhooks.WithHooks(ctx, r.conv, r.externalID, r.store.eventHooks...), data); err != nil {
		log.Error(ctx, "request failed hook returned an error", "error", err)
	}
	return nil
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
	db                                    *tx.DB
	changeNotifier                        changenotifier.ChangeNotifier
	conversationQueries                   convdb.ConversationQueries
	conversationRequestQueries            convdb.ConversationRequestQueries
	conversationRequestOutputQueries      convdb.ConversationRequestOutputQueries
	conversationResourceQueries           convdb.ConversationResourceQueries
	checkpointQueries                     convdb.CheckpointQueries
	checkpointPartQueries                 convdb.CheckpointPartQueries
	checkpointActionQueries               convdb.CheckpointActionQueries
	checkpointActionResultQueries         convdb.CheckpointActionResultQueries
	checkpointActionSuspensionQueries     convdb.CheckpointActionSuspensionQueries
	checkpointActionResumeResponseQueries convdb.CheckpointActionResumeResponseQueries
	workItemQueries                       convdb.WorkItemQueries
	conversationAttachmentQueries         convdb.ConversationAttachmentQueries
	notificationChannelQueries            convdb.NotificationChannelQueries
	notificationChannelQueueQueries       convdb.NotificationChannelQueueQueries

	// assets opens the assets the conversations' resources are held in.
	assets *AssetStore

	// recorder is told about each turn of a conversation as it is written. It
	// is nil for a store that records nothing outside the conversation.
	recorder conversation.Recorder

	// eventHooks hear of each request of the store's conversations that ends.
	eventHooks []eventhooks.EventHook
}

// A ConversationStoreOption sets an optional attribute of a conversation store.
type ConversationStoreOption func(*ConversationStore)

// WithRecorder gives a store a recorder, which is told about each turn of a
// conversation as it is written. A store with no recorder records nothing
// outside the conversation.
func WithRecorder(recorder conversation.Recorder) ConversationStoreOption {
	return func(cs *ConversationStore) { cs.recorder = recorder }
}

// WithEventHooks gives a store the hooks that hear of each request that ends:
// it completes, fails, or is cancelled.
func WithEventHooks(hooks ...eventhooks.EventHook) ConversationStoreOption {
	return func(cs *ConversationStore) { cs.eventHooks = hooks }
}

func NewConversationStore(db *tx.DB, changeNotifier changenotifier.ChangeNotifier, assets *AssetStore, opts ...ConversationStoreOption) *ConversationStore {
	cs := &ConversationStore{
		db:                                    db,
		changeNotifier:                        changeNotifier,
		assets:                                assets,
		conversationQueries:                   convdb.NewConversationQueries(db),
		conversationRequestQueries:            convdb.NewConversationRequestQueries(db),
		conversationRequestOutputQueries:      convdb.NewConversationRequestOutputQueries(db),
		conversationResourceQueries:           convdb.NewConversationResourceQueries(db),
		checkpointQueries:                     convdb.NewCheckpointQueries(db),
		checkpointPartQueries:                 convdb.NewCheckpointPartQueries(db),
		checkpointActionQueries:               convdb.NewCheckpointActionQueries(db),
		checkpointActionResultQueries:         convdb.NewCheckpointActionResultQueries(db),
		checkpointActionSuspensionQueries:     convdb.NewCheckpointActionSuspensionQueries(db),
		checkpointActionResumeResponseQueries: convdb.NewCheckpointActionResumeResponseQueries(db),
		workItemQueries:                       convdb.NewWorkItemQueries(db),
		conversationAttachmentQueries:         convdb.NewConversationAttachmentQueries(db),
		notificationChannelQueries:            convdb.NewNotificationChannelQueries(db),
		notificationChannelQueueQueries:       convdb.NewNotificationChannelQueueQueries(db),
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

// WithTracing sets whether the runtime traces a new conversation.
func WithTracing(enabled bool) ConversationOption {
	return func(params *convdb.ConversationCreateParams) {
		params.TracingEnabled = enabled
	}
}

// WithTracingDisabled stops the runtime from tracing a new conversation.
func WithTracingDisabled() ConversationOption {
	return func(params *convdb.ConversationCreateParams) {
		params.TracingEnabled = false
	}
}

// BoundaryConversation is the conversation as boundary rules see it.
func (c *Conversation) BoundaryConversation() boundary.Conversation {
	return boundary.Conversation{
		Tags:       boundary.TagMap(c.ConversationTags),
		ExternalID: c.ExternalID.Value(),
		Tracing:    c.ConversationTracingEnabled,
	}
}

// WithRoute records the route a new conversation is started through.
func WithRoute(routeID string) ConversationOption {
	return func(params *convdb.ConversationCreateParams) {
		params.RouteID = optional.Of(routeID)
	}
}

func (cs *ConversationStore) NewConversation(ctx context.Context, meshID mesh.ID, meshVersionID mesh.VersionID, opts ...ConversationOption) (*Conversation, error) {
	params := &convdb.ConversationCreateParams{
		MeshID:         string(meshID),
		MeshVersionID:  string(meshVersionID),
		TracingEnabled: true,
	}
	for _, opt := range opts {
		opt(params)
	}
	if owner, ok := OwnerFromContext(ctx); ok {
		params.OwnerAccessPointID = optional.Of(owner.AccessPointID)
		params.OwnerIssuer = optional.Of(owner.Issuer)
		params.OwnerSubject = optional.Of(owner.Subject)
	}

	c, err := cs.conversationQueries.CreateConversation(ctx, params)
	if err != nil {
		return nil, err
	}
	return cs.conversation(c), nil
}

func (cs *ConversationStore) Get(ctx context.Context, id string) (*Conversation, error) {
	c, err := cs.GetRecord(ctx, id)
	if err != nil {
		return nil, err
	}
	return cs.conversation(c), nil
}

// Delete deletes the conversations with these IDs, and returns the IDs of
// those there were. It runs in the caller's write transaction.
//
// An active request of a conversation ends as a cancelled request does: the
// hooks of its end run, which is how what it used is reported. The hooks are
// given a conversation with its ID alone. No cancelled output is written,
// since it would be deleted with the conversation before anyone could read
// it. The active requests are locked, so a request that ends at the same time
// runs the hooks of one end only.
func (cs *ConversationStore) Delete(ctx context.Context, ids []convdb.ConversationID) ([]convdb.ConversationID, error) {
	active, err := cs.conversationRequestQueries.FindRequestsOfConversationsWithStatus(ctx, ids, convdb.ConversationRequestStatusActive, convdb.LockModeForUpdate)
	if err != nil {
		return nil, err
	}
	for _, request := range active {
		convo := &Conversation{InternalID: request.ConversationID, conversationStore: cs}
		requestID := conversation.RequestID(request.ID.ExternalRepresentation())
		if err := eventhooks.OnRequestCancelled(eventhooks.WithHooks(ctx, convo, requestID, cs.eventHooks...)); err != nil {
			return nil, fmt.Errorf("end request %s of conversation %s: %w", requestID, convo.ID(), err)
		}
	}
	return cs.conversationQueries.DeleteConversations(ctx, ids)
}

// GetByExternalID returns the conversation with a client-supplied external ID.
func (cs *ConversationStore) GetByExternalID(ctx context.Context, externalID string) (*Conversation, error) {
	c, err := cs.GetRecordByExternalID(ctx, externalID)
	if err != nil {
		return nil, err
	}
	return cs.conversation(c), nil
}

// GetRecord returns the stored row of a conversation.
func (cs *ConversationStore) GetRecord(ctx context.Context, id string) (*convdb.Conversation, error) {
	convoID, err := common.ParseID[convdb.Conversation](id)
	if err != nil {
		return nil, err
	}
	c, err := cs.conversationQueries.GetConversation(ctx, convoID)
	if err != nil {
		return nil, err
	}
	if err := checkOwner(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// GetRecordByExternalID returns the stored row of the conversation with a
// client-supplied external ID.
func (cs *ConversationStore) GetRecordByExternalID(ctx context.Context, externalID string) (*convdb.Conversation, error) {
	c, err := cs.conversationQueries.GetConversationByExternalID(ctx, externalID)
	if err != nil {
		return nil, err
	}
	if err := checkOwner(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (cs *ConversationStore) conversation(c *convdb.Conversation) *Conversation {
	return &Conversation{
		InternalID:                 c.ID,
		MeshID:                     mesh.ID(c.MeshID),
		MeshVersionID:              mesh.VersionID(c.MeshVersionID),
		ConversationTags:           c.Tags,
		NotificationChannelID:      c.NotificationChannelID,
		ConversationTracingEnabled: c.TracingEnabled,
		ExternalID:                 c.ExternalID,
		RouteID:                    c.RouteID,
		AccessPointID:              c.OwnerAccessPointID.Value(),
		conversationStore:          cs,
	}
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

// errRequestDeleted ends the stream of a request that was deleted, such as by
// deleting its conversation. A caller reads it as a request that was not
// found.
var errRequestDeleted = fmt.Errorf("the request was deleted: %w", sql.ErrNoRows)

// GetRequestOutputs streams outputs for a request. It reads in the caller's transaction unless
// GetRequestOutputsOptionWrapLoad says otherwise. If you're making a blocking call with a sqlite db, you most likely
// want to use LoadInNewTx.

// waitForOutputOrDelete waits until outputs wakes, deleted wakes, or ctx
// ends. It reports whether deleted woke.
func waitForOutputOrDelete(ctx context.Context, outputs, deleted changenotifier.Watcher) (bool, error) {
	waitCtx, stopWaiting := context.WithCancel(ctx)
	deleteWoke := false
	waitedForDelete := make(chan struct{})
	go func() {
		defer close(waitedForDelete)
		if deleted.Wait(waitCtx) == nil {
			deleteWoke = true
			stopWaiting()
		}
	}()
	err := outputs.Wait(waitCtx)
	stopWaiting()
	<-waitedForDelete
	if deleteWoke || ctx.Err() == nil {
		return deleteWoke, nil
	}
	return false, err
}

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

		// The watchers are made before the request is read, so an output or a
		// delete that comes between the two still wakes the stream.
		// Deleting the conversation deletes the request and its outputs, and
		// nothing adds an output after that, so the stream also ends when the
		// request is deleted.
		var w, deleted changenotifier.Watcher
		if !nonblocking {
			w = cs.changeNotifier.Watch(changenotifier.EventTypeInsert, "conversation_request_output", changenotifier.RelatedIdEq("request_id", requestID))
			defer w.Close()
			deleted = cs.changeNotifier.Watch(changenotifier.EventTypeDelete, "conversation_request", changenotifier.IdEq(requestID))
			defer deleted.Close()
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
			deleteWoke, err := waitForOutputOrDelete(ctx, w, deleted)
			if err != nil {
				yield(conversation.RequestOutput{}, err)
				return
			}
			// A change notifier also wakes every watcher when it reconnects,
			// so a wake of the delete watcher ends the stream only once the
			// request is gone.
			if deleteWoke {
				err := wrapLoad(ctx, func(ctx context.Context) error {
					_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeNone)
					return err
				})
				if errors.Is(err, sql.ErrNoRows) {
					err = errRequestDeleted
				}
				if err != nil {
					yield(conversation.RequestOutput{}, err)
					return
				}
			}

			var outputs []*convdb.ConversationRequestOutput
			err = wrapLoad(ctx, func(ctx context.Context) error {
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
	case conversation.RequestOutputTypeCancelled:
		_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeForUpdate)
		if err != nil {
			return nil, err
		}
		if err := cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestStatusCancelled); err != nil {
			return nil, err
		}
		trace.EndRequest(ctx, conversation.RequestID(requestID.ExternalRepresentation()), tracedb.TraceRequestStatusCancelled, data)
	case conversation.RequestOutputTypeError:
		_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeForUpdate)
		if err != nil {
			return nil, err
		}
		if err := cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestStatusFailed); err != nil {
			return nil, err
		}
		trace.EndRequest(ctx, conversation.RequestID(requestID.ExternalRepresentation()), tracedb.TraceRequestStatusFailed, data)
	case conversation.RequestOutputTypeResponse:
		_, err := cs.conversationRequestQueries.GetConversationRequest(ctx, conversationID, requestID, convdb.LockModeForUpdate)
		if err != nil {
			return nil, err
		}
		if err := cs.conversationRequestQueries.SetRequestStatus(ctx, requestID, convdb.ConversationRequestComplete); err != nil {
			return nil, err
		}
		trace.EndRequest(ctx, conversation.RequestID(requestID.ExternalRepresentation()), tracedb.TraceRequestStatusComplete, nil)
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

// AddResource takes a resource into a conversation. A link already there is
// returned as it is. Otherwise the resource is written with the next handle,
// from the conversation's counter. Two writers adding the same link at once
// both take a number, and the one whose row is written second skips its
// number and gets the first one's row.
func (cs *ConversationStore) AddResource(ctx context.Context, conversationID convdb.ConversationID, r resource.Resource) (resource.Handle, error) {
	summary := r.Summary()
	params := &convdb.ConversationResourceCreateParams{
		ConversationID: conversationID,
		Kind:           string(r.Kind()),
		Name:           summary.Name,
		Description:    summary.Description,
		MimeType:       summary.MediaType,
		UserOnly:       r.UserOnly(),
	}
	var contentAsset asset.Asset
	var connectionID string
	switch k := r.(type) {
	case *resource.File:
		contentAsset = k.Asset()
	case *resource.ToolMedia:
		contentAsset, connectionID = k.Asset(), k.ConnectionID()
	case *resource.Embedded:
		contentAsset, connectionID = k.Asset(), k.ConnectionID()
		params.URI = k.URI()
		params.Meta = k.Meta()
		params.LastModified = k.LastModified()
	case *resource.Link:
		connectionID = k.ConnectionID()
		params.URI = k.URI()
		params.Meta = k.Meta()
		params.Size = summary.Size
	case *resource.ReadResult:
		contentAsset = k.Asset()
		params.ReadOfHandle = optional.Of(summary.Of)
		params.ReadOffset = summary.Offset
		params.ReadLimit = summary.Limit
	default:
		return nil, fmt.Errorf("a resource of kind %s cannot be stored", r.Kind())
	}
	if contentAsset != nil {
		id, err := common.ParseID[convdb.Asset](contentAsset.ID())
		if err != nil {
			return nil, fmt.Errorf("the asset of a resource: %w", err)
		}
		params.AssetID = optional.Of(id)
	}
	// The source of a resource an MCP connection returned is mcp://<connection id>.
	if connectionID != "" {
		params.Source = (&url.URL{Scheme: "mcp", Host: connectionID}).String()
	}

	if r.Kind() == resource.KindLink {
		existing, err := cs.conversationResourceQueries.FindConversationLinkBySourceAndURI(ctx, conversationID, params.Source, params.URI)
		if err != nil {
			return nil, err
		}
		if len(existing) > 0 {
			// A link holds no asset.
			first, err := cs.resourceFromRow(existing[0], nil)
			if err != nil {
				return nil, err
			}
			return resource.NewHandle(existing[0].Handle, first), nil
		}
	}

	number, err := cs.conversationQueries.IncrementConversationLastResourceNumber(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	params.Handle = "r" + strconv.FormatInt(number, 10)
	row, err := cs.conversationResourceQueries.CreateConversationResource(ctx, params)
	if err != nil {
		return nil, err
	}
	return resource.NewHandle(row.Handle, r), nil
}

// Resources returns the resources of a conversation in the order they entered
// it: all of them, or those with the handles given.
func (cs *ConversationStore) Resources(ctx context.Context, conversationID convdb.ConversationID, handles []string) ([]resource.Handle, error) {
	values := make(modelg.InValues, len(handles))
	for i, handle := range handles {
		values[i] = handle
	}
	rows, err := cs.conversationResourceQueries.FindConversationResourcesWithAssets(ctx, conversationID, values)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Handle, 0, len(rows))
	for _, row := range rows {
		var info *convdb.AssetInfo
		if row.Resource.AssetID.HasValue() && row.AssetSize.HasValue() {
			info = &convdb.AssetInfo{
				ID:            row.Resource.AssetID.Value(),
				ExposeToModel: row.AssetExposeToModel.Value(),
				Size:          row.AssetSize.Value(),
				Filename:      row.AssetFilename.Value(),
				ContentType:   row.AssetContentType.Value(),
				BlobID:        row.AssetBlobID.Value(),
			}
		}
		r, err := cs.resourceFromRow(&row.Resource, info)
		if err != nil {
			return nil, err
		}
		out = append(out, resource.NewHandle(row.Resource.Handle, r))
	}
	return out, nil
}

// resourceFromRow builds a resource of its kind from its row, with the asset
// it is held in, or nil when that is no longer stored. An asset that was
// deleted opens to asset.ErrNotFound.
func (cs *ConversationStore) resourceFromRow(row *convdb.ConversationResource, info *convdb.AssetInfo) (resource.Resource, error) {
	var contentAsset asset.Asset = &missingAsset{name: row.Name, contentType: row.MimeType}
	if info != nil {
		contentAsset = &Asset{ai: info, store: cs.assets}
	}
	var connectionID string
	if u, err := url.Parse(row.Source); err == nil && u.Scheme == "mcp" {
		connectionID = u.Host
	}
	switch resource.Kind(row.Kind) {
	case resource.KindFile:
		return resource.NewFile(contentAsset), nil
	case resource.KindToolMedia:
		return resource.NewToolMedia(contentAsset, connectionID, row.UserOnly), nil
	case resource.KindEmbedded:
		return resource.NewEmbedded(contentAsset, connectionID, row.URI, row.Name, row.Meta, row.LastModified, row.UserOnly), nil
	case resource.KindLink:
		return resource.NewLink(connectionID, row.URI, row.Name, row.Description, row.MimeType, row.Size, row.Meta, row.UserOnly), nil
	case resource.KindReadResult:
		return resource.NewReadResult(contentAsset, row.ReadOfHandle.Value(), row.CreatedAt, row.ReadOffset, row.ReadLimit), nil
	}
	return nil, fmt.Errorf("resource %s has unknown kind %q", row.Handle, row.Kind)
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
