package runtime

import (
	"context"
	"fmt"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// Checkpointer stores checkpoints in the conversation database. Its writes run
// in the caller's transaction.
type Checkpointer struct {
	store *ConversationStore
}

var _ mesh.Checkpointer = (*Checkpointer)(nil)

func (cs *ConversationStore) Checkpointer() *Checkpointer {
	return &Checkpointer{store: cs}
}

// storedConversation is the conversation as this store holds it. A conversation of another
// store holds no checkpoints here.
func storedConversation(convo conversation.Conversation) (*Conversation, error) {
	c, ok := convo.(*Conversation)
	if !ok {
		return nil, fmt.Errorf("conversation %s is not stored here", convo.ID())
	}
	return c, nil
}

func (s *Checkpointer) find(ctx context.Context, convo conversation.Conversation, id checkpoint.ID) (*Conversation, *convdb.Checkpoint, error) {
	c, err := storedConversation(convo)
	if err != nil {
		return nil, nil, err
	}
	cpID, err := common.ParseID[convdb.Checkpoint](string(id))
	if err != nil {
		return nil, nil, err
	}
	cp, err := s.store.checkpointQueries.FindCheckpoint(ctx, c.InternalID, cpID)
	if err != nil {
		return nil, nil, fmt.Errorf("checkpoint %s: %w", id, err)
	}
	return c, cp, nil
}

func (s *Checkpointer) AddCheckpoint(ctx context.Context, convo conversation.Conversation, n *checkpoint.New) (checkpoint.ID, error) {
	c, err := storedConversation(convo)
	if err != nil {
		return "", err
	}
	requestID, err := common.ParseID[convdb.ConversationRequest](string(n.RequestID))
	if err != nil {
		return "", err
	}

	params := &convdb.CheckpointCreateParams{
		ConversationID: c.InternalID,
		RequestID:      requestID,
		NodeID:         n.NodeID,
		ResponseLinks:  n.ResponseLinks,
		Final:          n.Final,
	}
	if n.Parent != "" {
		_, parent, err := s.find(ctx, convo, n.Parent)
		if err != nil {
			return "", err
		}
		params.ParentID = optional.Of(parent.ID)
		params.EntryID = optional.Of(entryCheckpointID(parent))
		params.Depth = parent.Depth + 1
	}
	if n.Failure != nil {
		params.FailureError = optional.Of(n.Failure.Error)
		params.FailureRetryAt = optional.Of(n.Failure.RetryAt.UTC())
		params.FailureAttempt = optional.Of(n.Failure.Attempt)
	}

	cp, added, err := s.store.checkpointQueries.AddCheckpoint(ctx, params)
	if err != nil {
		return "", err
	}
	if !added {
		return "", checkpoint.ErrNotDue
	}
	if err := s.store.checkpointPartQueries.AddParts(ctx, cp.ID, n.Parts); err != nil {
		return "", err
	}
	for i, a := range n.Actions {
		_, err := s.store.checkpointActionQueries.CreateCheckpointAction(ctx, &convdb.CheckpointActionCreateParams{
			CheckpointID: cp.ID,
			ActionID:     a.ActionID,
			Idx:          i,
			ActionType:   a.ActionType,
			Target:       a.Target,
			Input:        a.Input,
		})
		if err != nil {
			return "", err
		}
	}
	return checkpoint.ID(cp.ID.ExternalRepresentation()), nil
}

func entryCheckpointID(cp *convdb.Checkpoint) convdb.CheckpointID {
	if cp.EntryID.HasValue() {
		return cp.EntryID.Value()
	}
	return cp.ID
}

func (s *Checkpointer) AddResult(ctx context.Context, convo conversation.Conversation, id checkpoint.ID, result *checkpoint.Result) error {
	_, cp, err := s.find(ctx, convo, id)
	if err != nil {
		return err
	}
	added, err := s.store.checkpointActionResultQueries.AddResult(ctx, cp.ID, result.ActionID, serializable.NewList(result.Results...), result.IsError)
	if err != nil {
		return err
	}
	if !added {
		return checkpoint.ErrNotDue
	}
	return nil
}

func (s *Checkpointer) AddSuspension(ctx context.Context, convo conversation.Conversation, id checkpoint.ID, actionID string, waitName string, state serializable.Value) error {
	_, cp, err := s.find(ctx, convo, id)
	if err != nil {
		return err
	}
	// The suspension is numbered by the responses the action has had, so a
	// resumed action can suspend again, and one that waits can't.
	responses, err := s.store.checkpointActionResumeResponseQueries.FindResumeResponses(ctx, cp.ID)
	if err != nil {
		return err
	}
	seq := 0
	for _, r := range responses {
		if r.ActionID == actionID {
			seq++
		}
	}
	added, err := s.store.checkpointActionSuspensionQueries.AddSuspension(ctx, cp.ID, actionID, seq, waitName, state)
	if err != nil {
		return err
	}
	if !added {
		return checkpoint.ErrNotDue
	}
	return nil
}

func (s *Checkpointer) AddResumeResponse(ctx context.Context, convo conversation.Conversation, id checkpoint.ID, actionID string, response externaltool.ResumeResponse) error {
	_, cp, err := s.find(ctx, convo, id)
	if err != nil {
		return err
	}
	suspensions, err := s.store.checkpointActionSuspensionQueries.FindSuspensions(ctx, cp.ID)
	if err != nil {
		return err
	}
	// The response is to the action's latest suspension; one that already
	// has a response isn't waiting.
	seq := -1
	for _, sp := range suspensions {
		if sp.ActionID == actionID {
			seq = max(seq, sp.Seq)
		}
	}
	if seq < 0 {
		return checkpoint.ErrNotDue
	}
	added, err := s.store.checkpointActionResumeResponseQueries.AddResumeResponse(ctx, cp.ID, actionID, seq, response.Value, response.IsError)
	if err != nil {
		return err
	}
	if !added {
		return checkpoint.ErrNotDue
	}
	return nil
}

func (s *Checkpointer) Load(ctx context.Context, convo conversation.Conversation, id checkpoint.ID) (*checkpoint.State, error) {
	_, cp, err := s.find(ctx, convo, id)
	if err != nil {
		return nil, err
	}
	actions, err := s.store.checkpointActionQueries.FindCheckpointActionsByCheckpoint(ctx, cp.ID)
	if err != nil {
		return nil, err
	}
	results, err := s.store.checkpointActionResultQueries.FindResults(ctx, cp.ID)
	if err != nil {
		return nil, err
	}
	suspensions, err := s.store.checkpointActionSuspensionQueries.FindSuspensions(ctx, cp.ID)
	if err != nil {
		return nil, err
	}
	storedResponses, err := s.store.checkpointActionResumeResponseQueries.FindResumeResponses(ctx, cp.ID)
	if err != nil {
		return nil, err
	}
	hasChild, err := s.store.checkpointQueries.HasChild(ctx, cp.ID)
	if err != nil {
		return nil, err
	}

	st := &checkpoint.State{
		Checkpoint: &checkpoint.Checkpoint{
			ID:            id,
			RequestID:     conversation.RequestID(cp.RequestID.ExternalRepresentation()),
			NodeID:        cp.NodeID,
			ResponseLinks: cp.ResponseLinks,
			Entry:         checkpoint.ID(entryCheckpointID(cp).ExternalRepresentation()),
			Depth:         cp.Depth,
			Final:         cp.Final,
		},
		Results:     make(map[string]*checkpoint.Result, len(results)),
		Suspended:   make(map[string]bool, len(suspensions)),
		Resumptions: make(map[string]*checkpoint.Resumption, len(storedResponses)),
		HasChild:    hasChild,
	}
	if cp.ParentID.HasValue() {
		st.Parent = checkpoint.ID(cp.ParentID.Value().ExternalRepresentation())
	}
	if cp.FailureError.HasValue() {
		st.Failure = &checkpoint.Failure{
			Error:   cp.FailureError.Value(),
			RetryAt: cp.FailureRetryAt.Value(),
			Attempt: cp.FailureAttempt.Value(),
		}
	}
	for _, a := range actions {
		st.Actions = append(st.Actions, &checkpoint.Action{
			ActionID:   a.ActionID,
			ActionType: a.ActionType,
			Target:     a.Target,
			Input:      a.Input,
		})
	}
	for _, r := range results {
		values := make([]serializable.Value, 0, r.Results.LengthHint())
		var iterErr error
		for _, v := range r.Results.Items(&iterErr) {
			values = append(values, v)
		}
		if iterErr != nil {
			return nil, iterErr
		}
		st.Results[r.ActionID] = &checkpoint.Result{ActionID: r.ActionID, Results: values, IsError: r.IsError}
	}
	type suspensionKey struct {
		actionID string
		seq      int
	}
	responses := make(map[suspensionKey]*convdb.CheckpointActionResumeResponse, len(storedResponses))
	for _, r := range storedResponses {
		responses[suspensionKey{r.ActionID, r.Seq}] = r
	}
	// Suspensions are ordered by action and seq, so the latest of each
	// action comes last.
	latest := make(map[string]*convdb.CheckpointActionSuspension)
	for _, sp := range suspensions {
		latest[sp.ActionID] = sp
	}
	for actionID, sp := range latest {
		response, ok := responses[suspensionKey{actionID, sp.Seq}]
		if !ok {
			st.Suspended[actionID] = true
			continue
		}
		st.Resumptions[actionID] = &checkpoint.Resumption{
			WaitName: sp.WaitName,
			State:    sp.State,
			Response: externaltool.ResumeResponse{Value: response.Response, IsError: response.IsError},
		}
	}
	return st, nil
}

func (s *Checkpointer) History(ctx context.Context, convo conversation.Conversation, id checkpoint.ID) ([]serializable.Value, error) {
	_, cp, err := s.find(ctx, convo, id)
	if err != nil {
		return nil, err
	}
	return s.store.checkpointQueries.History(ctx, entryCheckpointID(cp), cp.Depth)
}

func (s *Checkpointer) CountSteps(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) (int, error) {
	if _, err := storedConversation(convo); err != nil {
		return 0, err
	}
	parsed, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return 0, err
	}
	return s.store.checkpointQueries.CountSteps(ctx, parsed)
}

// WorkItemDispatcher schedules work in the conversation database's work_item
// table, in the caller's transaction, for a worker of this mesh to take.
type WorkItemDispatcher struct {
	store *ConversationStore
}

var _ mesh.Dispatcher = (*WorkItemDispatcher)(nil)

func (cs *ConversationStore) WorkItemDispatcher() *WorkItemDispatcher {
	return &WorkItemDispatcher{store: cs}
}

func (d *WorkItemDispatcher) Dispatch(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, token checkpoint.ResumeToken, notBefore time.Time) error {
	c, err := storedConversation(convo)
	if err != nil {
		return err
	}
	parsed, err := common.ParseID[convdb.ConversationRequest](string(requestID))
	if err != nil {
		return err
	}
	if notBefore.IsZero() {
		notBefore = time.Now()
	}
	return d.store.workItemQueries.InsertWorkItem(ctx, c.InternalID, parsed, token.Value(), notBefore.UTC())
}

// WorkItems are the queries of the work_item table, for the worker that takes
// the items.
func (cs *ConversationStore) WorkItems() convdb.WorkItemQueries {
	return cs.workItemQueries
}
