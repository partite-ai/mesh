// Package inmemory holds checkpoints and scheduled work in memory. It keeps
// the mesh honest about holding no state of its own: everything the mesh
// stores goes through the interfaces this package implements. It is not a
// production store: nothing is durable, and nothing rolls back.
package inmemory

import (
	"context"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type storedCheckpoint struct {
	conversationID string
	cp             *checkpoint.Checkpoint
	parts          []serializable.Value
	results        map[string]*checkpoint.Result
	// suspensions are each action's suspensions, in order, and responses the
	// responses they were resumed with, in the same order.
	suspensions map[string][]suspension
	responses   map[string][]externaltool.ResumeResponse
	child       checkpoint.ID
}

// Checkpointer holds checkpoints in memory, with the same rules as the
// database: a checkpoint has at most one child, an action at most one
// result, and a suspension at most one response.
type Checkpointer struct {
	mu          sync.Mutex
	next        int
	checkpoints map[checkpoint.ID]*storedCheckpoint
}

var _ mesh.Checkpointer = (*Checkpointer)(nil)

func NewCheckpointer() *Checkpointer {
	return &Checkpointer{checkpoints: make(map[checkpoint.ID]*storedCheckpoint)}
}

func (c *Checkpointer) find(convo conversation.Conversation, id checkpoint.ID) (*storedCheckpoint, error) {
	stored, ok := c.checkpoints[id]
	if !ok || stored.conversationID != convo.ID() {
		return nil, fmt.Errorf("checkpoint %s not found", id)
	}
	return stored, nil
}

func (c *Checkpointer) AddCheckpoint(_ context.Context, convo conversation.Conversation, n *checkpoint.New) (checkpoint.ID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.next++
	id := checkpoint.ID("cp-" + strconv.Itoa(c.next))
	cp := &checkpoint.Checkpoint{
		ID:            id,
		RequestID:     n.RequestID,
		NodeID:        n.NodeID,
		ResponseLinks: n.ResponseLinks,
		Entry:         id,
		Final:         n.Final,
		Failure:       n.Failure,
		Actions:       slices.Clone(n.Actions),
	}
	if n.Parent != "" {
		parent, err := c.find(convo, n.Parent)
		if err != nil {
			return "", err
		}
		if parent.child != "" {
			return "", checkpoint.ErrNotDue
		}
		parent.child = id
		cp.Parent = n.Parent
		cp.Entry = parent.cp.Entry
		cp.Depth = parent.cp.Depth + 1
	}
	c.checkpoints[id] = &storedCheckpoint{
		conversationID: convo.ID(),
		cp:             cp,
		parts:          slices.Clone(n.Parts),
		results:        make(map[string]*checkpoint.Result),
		suspensions:    make(map[string][]suspension),
		responses:      make(map[string][]externaltool.ResumeResponse),
	}
	return id, nil
}

func checkpointHasAction(cp *checkpoint.Checkpoint, actionID string) bool {
	for _, a := range cp.Actions {
		if a.ActionID == actionID {
			return true
		}
	}
	return false
}

func (c *Checkpointer) AddResult(_ context.Context, convo conversation.Conversation, id checkpoint.ID, result *checkpoint.Result) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, err := c.find(convo, id)
	if err != nil {
		return err
	}
	if !checkpointHasAction(stored.cp, result.ActionID) {
		return fmt.Errorf("checkpoint %s has no action %s", id, result.ActionID)
	}
	if _, ok := stored.results[result.ActionID]; ok {
		return checkpoint.ErrNotDue
	}
	stored.results[result.ActionID] = result
	return nil
}

// suspension is what a suspension waits for and the state it resumes with.
type suspension struct {
	waitName string
	state    serializable.Value
}

func (c *Checkpointer) AddSuspension(_ context.Context, convo conversation.Conversation, id checkpoint.ID, actionID string, waitName string, state serializable.Value) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, err := c.find(convo, id)
	if err != nil {
		return err
	}
	if !checkpointHasAction(stored.cp, actionID) {
		return fmt.Errorf("checkpoint %s has no action %s", id, actionID)
	}
	if len(stored.suspensions[actionID]) > len(stored.responses[actionID]) {
		return checkpoint.ErrNotDue
	}
	stored.suspensions[actionID] = append(stored.suspensions[actionID], suspension{waitName: waitName, state: state})
	return nil
}

func (c *Checkpointer) AddResumeResponse(_ context.Context, convo conversation.Conversation, id checkpoint.ID, actionID string, response externaltool.ResumeResponse) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, err := c.find(convo, id)
	if err != nil {
		return err
	}
	if len(stored.suspensions[actionID]) != len(stored.responses[actionID])+1 {
		return checkpoint.ErrNotDue
	}
	stored.responses[actionID] = append(stored.responses[actionID], response)
	return nil
}

func (c *Checkpointer) Load(_ context.Context, convo conversation.Conversation, id checkpoint.ID) (*checkpoint.State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, err := c.find(convo, id)
	if err != nil {
		return nil, err
	}
	cp := *stored.cp
	st := &checkpoint.State{
		Checkpoint:  &cp,
		Results:     make(map[string]*checkpoint.Result, len(stored.results)),
		Suspended:   make(map[string]bool, len(stored.suspensions)),
		Resumptions: make(map[string]*checkpoint.Resumption, len(stored.responses)),
		HasChild:    stored.child != "",
	}
	for k, v := range stored.results {
		st.Results[k] = v
	}
	for actionID, suspensions := range stored.suspensions {
		latest := suspensions[len(suspensions)-1]
		responses := stored.responses[actionID]
		if len(responses) < len(suspensions) {
			st.Suspended[actionID] = true
			continue
		}
		st.Resumptions[actionID] = &checkpoint.Resumption{
			WaitName: latest.waitName,
			State:    latest.state,
			Response: responses[len(responses)-1],
		}
	}
	return st, nil
}

func (c *Checkpointer) History(_ context.Context, convo conversation.Conversation, id checkpoint.ID) ([]serializable.Value, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, err := c.find(convo, id)
	if err != nil {
		return nil, err
	}
	var chain []*storedCheckpoint
	for at := stored; ; {
		chain = append(chain, at)
		if at.cp.Parent == "" {
			break
		}
		at = c.checkpoints[at.cp.Parent]
	}
	var parts []serializable.Value
	for i := len(chain) - 1; i >= 0; i-- {
		parts = append(parts, chain[i].parts...)
	}
	return parts, nil
}

func (c *Checkpointer) CountSteps(_ context.Context, convo conversation.Conversation, requestID conversation.RequestID) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, stored := range c.checkpoints {
		cp := stored.cp
		if stored.conversationID == convo.ID() && cp.RequestID == requestID && cp.Parent != "" && cp.Failure == nil {
			n++
		}
	}
	return n, nil
}

type scheduled struct {
	conversationID string
	token          checkpoint.ResumeToken
	notBefore      time.Time
}

// Dispatcher queues work in memory. A Runner takes it.
type Dispatcher struct {
	mu      sync.Mutex
	queue   []scheduled
	changed chan struct{}
}

var _ mesh.Dispatcher = (*Dispatcher)(nil)

func NewDispatcher() *Dispatcher {
	return &Dispatcher{changed: make(chan struct{}, 1)}
}

func (d *Dispatcher) Dispatch(_ context.Context, convo conversation.Conversation, _ conversation.RequestID, token checkpoint.ResumeToken, notBefore time.Time) error {
	d.mu.Lock()
	d.queue = append(d.queue, scheduled{conversationID: convo.ID(), token: token, notBefore: notBefore})
	d.mu.Unlock()
	select {
	case d.changed <- struct{}{}:
	default:
	}
	return nil
}

// take removes the next item that is due. When none is due, it returns how
// long until one is, or false when the queue is empty.
func (d *Dispatcher) take(now time.Time) (*scheduled, time.Duration, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.queue) == 0 {
		return nil, 0, false
	}
	soonest := -1
	for i, item := range d.queue {
		if !item.notBefore.After(now) {
			d.queue = slices.Delete(d.queue, i, i+1)
			return &item, 0, true
		}
		if soonest < 0 || item.notBefore.Before(d.queue[soonest].notBefore) {
			soonest = i
		}
	}
	return nil, d.queue[soonest].notBefore.Sub(now), true
}

// ConversationMesh finds the conversation an item belongs to, and the mesh it
// runs on.
type ConversationMesh func(ctx context.Context, conversationID string) (conversation.Conversation, *mesh.Mesh, error)

// Runner takes the work a Dispatcher queues and runs it: resolve, perform,
// commit.
type Runner struct {
	dispatcher *Dispatcher
	lookup     ConversationMesh
}

func NewRunner(dispatcher *Dispatcher, lookup ConversationMesh) *Runner {
	return &Runner{dispatcher: dispatcher, lookup: lookup}
}

// Run runs work until ctx is done.
func (r *Runner) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if !r.step(ctx, true) {
			return
		}
	}
}

// Drain runs work until none is queued, waiting for work that is not yet due.
func (r *Runner) Drain(ctx context.Context) {
	for ctx.Err() == nil {
		if !r.step(ctx, false) {
			return
		}
	}
}

// step runs one item, waiting for it to come due. It reports false when it
// should stop: ctx is done, or the queue is empty and wait is false.
func (r *Runner) step(ctx context.Context, wait bool) bool {
	item, delay, ok := r.dispatcher.take(time.Now())
	if item != nil {
		r.run(ctx, item)
		return true
	}
	if !ok && !wait {
		return false
	}
	var timer <-chan time.Time
	if ok {
		t := time.NewTimer(delay)
		defer t.Stop()
		timer = t.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-r.dispatcher.changed:
	case <-timer:
	}
	return true
}

func (r *Runner) run(ctx context.Context, item *scheduled) {
	convo, m, err := r.lookup(ctx, item.conversationID)
	if err != nil {
		log.Error(ctx, "failed to find the conversation of scheduled work", "error", err)
		return
	}
	work, err := m.ResolveWork(ctx, convo, item.token)
	if errors.Is(err, checkpoint.ErrNotDue) {
		return
	}
	if err != nil {
		log.Error(ctx, "failed to resolve scheduled work", "error", err)
		return
	}
	if err := work.Perform(ctx); err != nil {
		log.Info(ctx, "scheduled work performed with an error", "error", err)
	}
	if err := work.Commit(ctx); err != nil && !errors.Is(err, checkpoint.ErrNotDue) {
		log.Error(ctx, "failed to commit scheduled work", "error", err)
	}
}
