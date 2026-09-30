package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
)

// StalledToolCall is a queued tool call nothing has claimed.
type StalledToolCall struct {
	ID           string
	ConnectionID string

	// RequestID is the JSON-RPC id the call was queued under, which the error
	// answering it has to carry so the waiting caller recognises it.
	RequestID string

	Tags []Tag

	// RequiredTool and RequiredToolHash are the tool the call names and the
	// definition its arguments were built from.
	RequiredTool     string
	RequiredToolHash string
}

// StalledToolCallStore is the queue, as the sweeper uses it.
type StalledToolCallStore interface {
	FindStalledToolCalls(ctx context.Context, stalledBefore time.Time) ([]*StalledToolCall, error)
	FailRequest(ctx context.Context, id string, content *QueueRequest) error
}

// stalledAfter is how long a call waits before it is a candidate. A call a few
// seconds old is usually waiting for the next poll, and the delay also keeps a
// relay that is part way through attaching from looking like an absence.
const stalledAfter = time.Minute

// TunnelSweeper fails queued tool calls no attached relay can serve.
//
// A call is pinned to the definition its arguments were built from, so one whose
// hash nothing declares will never be claimed. That is correct while the relay
// holding it is merely offline — the run suspends and resumes when it returns,
// which is what the transport exists for. It is wrong once relays are attached
// and none of them offers that definition, which is what a completed rolling
// deploy looks like: the call would wait forever for a version that is gone.
//
// Telling those apart is the whole job. When to run it is not part of it: the
// caller decides that, and hands it a context that can already read what it
// needs to.
type TunnelSweeper struct {
	store             StalledToolCallStore
	subscriptionStore SubscriptionStore
	sessionStore      RelaySessionStore
}

func NewTunnelSweeper(
	store StalledToolCallStore,
	subscriptionStore SubscriptionStore,
	sessionStore RelaySessionStore,
) *TunnelSweeper {
	return &TunnelSweeper{
		store:             store,
		subscriptionStore: subscriptionStore,
		sessionStore:      sessionStore,
	}
}

// Sweep fails every stalled call that no attached relay can serve.
//
// It is run periodically rather than triggered because there is no event to
// trigger on: a relay that crashes never detaches, its lease lapses.
func (s *TunnelSweeper) Sweep(ctx context.Context) error {
	stalled, err := s.store.FindStalledToolCalls(ctx, time.Now().Add(-stalledAfter))
	if err != nil {
		return fmt.Errorf("failed to read stalled tool calls: %w", err)
	}

	// One connection's subscriptions and declarations are read once, however many
	// of its calls are stalled.
	live := make(map[string]*liveConnection, 4)
	for _, call := range stalled {
		connection, ok := live[call.ConnectionID]
		if !ok {
			connection, err = s.readConnection(ctx, call.ConnectionID)
			if err != nil {
				log.Info(ctx, "could not read a connection while sweeping",
					"connectionID", call.ConnectionID, "error", err)
				continue
			}
			live[call.ConnectionID] = connection
		}

		if connection.canServe(call) {
			continue
		}

		log.Info(ctx, "failing a tool call no attached relay can serve",
			"connectionID", call.ConnectionID, "tool", call.RequiredTool)
		if err := s.fail(ctx, call); err != nil {
			log.Error(ctx, "failed to answer a stalled tool call",
				"connectionID", call.ConnectionID, "tool", call.RequiredTool, "error", err)
		}
	}
	return nil
}

// liveConnection is what one connection currently offers, per subscription.
type liveConnection struct {
	subscriptions []*Subscription
	// hashes holds the declared tool hashes of the relays serving each
	// subscription. A subscription with nothing serving it is absent, which is
	// what distinguishes "offline" from "here and cannot serve this".
	hashes map[string][]string
}

func (s *TunnelSweeper) readConnection(ctx context.Context, connectionID string) (*liveConnection, error) {
	subscriptions, err := s.subscriptionStore.GetSubscriptions(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	live := &liveConnection{subscriptions: subscriptions, hashes: make(map[string][]string, len(subscriptions))}
	for _, subscription := range subscriptions {
		sessions, err := s.sessionStore.LiveSessions(ctx, connectionID, subscription.ID)
		if err != nil {
			return nil, err
		}
		if len(sessions) == 0 {
			continue
		}
		var hashes []string
		for _, session := range sessions {
			hashes = append(hashes, session.ToolHashes...)
		}
		live.hashes[subscription.ID] = hashes
	}
	return live, nil
}

// canServe reports whether this call should keep waiting.
//
// It keeps waiting unless every subscription it matches has a relay attached and
// none of them declares its definition. One matching subscription with nothing
// attached is enough to wait on, because that relay may still come back.
func (c *liveConnection) canServe(call *StalledToolCall) bool {
	matched := false
	for _, subscription := range c.subscriptions {
		if !subscription.Matches(call.Tags) {
			continue
		}
		matched = true

		hashes, attached := c.hashes[subscription.ID]
		if !attached {
			// Nothing is attached here, so the call is waiting rather than stranded.
			return true
		}
		if slices.Contains(hashes, call.RequiredToolHash) {
			return true
		}
	}
	// A call matching nothing is not this sweep's to judge: opening a transport
	// refuses a conversation with no matching subscription, so the configuration
	// changed underneath it and the run should hear about that from the next call.
	return !matched
}

func (s *TunnelSweeper) fail(ctx context.Context, call *StalledToolCall) error {
	message, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      call.RequestID,
		"error": map[string]any{
			// -32601 is JSON-RPC's method-not-found, which is what this is: the
			// tool exists under a definition nothing currently serves.
			"code": -32601,
			"message": fmt.Sprintf(
				"no provider currently offers the definition of tool %s that this call was built from; call it again with the one now listed",
				call.RequiredTool),
		},
	})
	if err != nil {
		return err
	}
	return s.store.FailRequest(ctx, call.ID, &QueueRequest{Message: message})
}
