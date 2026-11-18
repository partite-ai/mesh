package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
)

// StalledRequest is a queued tool call or resource read no relay holds: one
// never claimed, or one whose relay's lease expired.
type StalledRequest struct {
	ID           string
	ConnectionID string

	// RequestID is the JSON-RPC id the call was queued under, which the error
	// answering it has to carry so the waiting caller recognises it.
	RequestID string

	Tags []Tag

	// RequiredTool and RequiredToolHash are the tool a call names and the
	// definition its arguments were built from. RequiredCapability is the
	// capability a read needs. A request has one or the other.
	RequiredTool       string
	RequiredToolHash   string
	RequiredCapability string

	CreatedAt time.Time
}

// StalledRequestStore is the queue, as the sweeper uses it.
type StalledRequestStore interface {
	// FindStalledRequests returns a page of the requests queued before
	// stalledBefore that no relay holds, in ID order after the request with ID
	// after, or from the first when after is empty. An empty page is the end.
	FindStalledRequests(ctx context.Context, stalledBefore time.Time, after string) ([]*StalledRequest, error)
	// FailRequest answers a request no relay holds with content. A relay
	// whose lease on it expired can no longer answer it.
	FailRequest(ctx context.Context, id string, content *QueueRequest) error
	// DeleteUnreadResponses deletes the answers to requests answered before
	// answeredBefore, and returns how many it deleted.
	DeleteUnreadResponses(ctx context.Context, answeredBefore time.Time) (int, error)
}

// unreadResponseAge is how old an answer nobody read is before it is
// deleted. A caller reads its answer as soon as it is told of it, and reading
// deletes it. A caller can be told late: after an outage of the change stream,
// every waiting caller checks again. A week outlasts any outage, and leaves
// time to look into an answer that was never read.
const unreadResponseAge = 7 * 24 * time.Hour

// stalledAfter is how long a call waits before it is a candidate. A call a few
// seconds old is usually waiting for the next poll, and the delay also keeps a
// relay that is part way through attaching from looking like an absence.
const stalledAfter = time.Minute

// offlineWaitLimit is how long a call waits for an offline relay to come back
// before it is failed.
const offlineWaitLimit = 24 * time.Hour

// TunnelSweeper fails queued tool calls and resource reads nothing will serve.
//
// A call is pinned to the definition its arguments were built from, so one whose
// hash nothing declares will never be claimed. That is correct while the relay
// holding it is merely offline — the run suspends and resumes when it returns,
// which is what the transport exists for — up to offlineWaitLimit. It is wrong
// once relays are attached and none of them offers that definition, which is
// what a completed rolling deploy looks like: the call would wait forever for a
// version no relay offers any more. It is also wrong when no subscription of the connection
// accepts the call, because the connection was deleted or its subscriptions
// changed: nothing will ever claim it.
//
// Telling those apart is the whole job. When to run it is not part of it: the
// caller decides that, and hands it a context that can already read what it
// needs to.
type TunnelSweeper struct {
	store             StalledRequestStore
	subscriptionStore SubscriptionStore
	sessionStore      RelaySessionStore
}

func NewTunnelSweeper(
	store StalledRequestStore,
	subscriptionStore SubscriptionStore,
	sessionStore RelaySessionStore,
) *TunnelSweeper {
	return &TunnelSweeper{
		store:             store,
		subscriptionStore: subscriptionStore,
		sessionStore:      sessionStore,
	}
}

// Sweep fails every stalled call that nothing will serve, including one a relay
// claimed and then stopped serving, whose lease expired. It also deletes
// answers nobody read, such as one whose caller's process ended while it
// waited.
//
// It is run periodically rather than triggered because there is no event to
// trigger on: a relay that crashes never detaches, its lease lapses.
func (s *TunnelSweeper) Sweep(ctx context.Context) error {
	now := time.Now()
	deleted, err := s.store.DeleteUnreadResponses(ctx, now.Add(-unreadResponseAge))
	if deleted > 0 {
		log.Info(ctx, "deleted answers nobody read", "count", deleted)
	}
	if err != nil {
		return fmt.Errorf("failed to delete answers nobody read: %w", err)
	}

	// One connection's subscriptions and declarations are read once, however many
	// of its calls are stalled.
	live := make(map[string]*liveConnection, 4)
	after := ""
	for {
		stalled, err := s.store.FindStalledRequests(ctx, now.Add(-stalledAfter), after)
		if err != nil {
			return fmt.Errorf("failed to read stalled requests: %w", err)
		}
		if len(stalled) == 0 {
			return nil
		}
		after = stalled[len(stalled)-1].ID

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

			text := connection.failureMessage(call, now)
			if text == "" {
				continue
			}

			log.Info(ctx, "failing a request nothing will serve",
				"connectionID", call.ConnectionID, "tool", call.RequiredTool, "capability", call.RequiredCapability, "reason", text)
			if err := s.fail(ctx, call, text); err != nil {
				log.Error(ctx, "failed to answer a stalled request",
					"connectionID", call.ConnectionID, "tool", call.RequiredTool, "capability", call.RequiredCapability, "error", err)
			}
		}
	}
}

// liveConnection is what one connection currently offers, per subscription.
type liveConnection struct {
	subscriptions []*Subscription
	// hashes holds the declared tool hashes of the relays serving each
	// subscription. A subscription with nothing serving it is absent, which is
	// what distinguishes "offline" from "here and cannot serve this".
	hashes map[string][]string
	// capabilities holds the declared capabilities of the relays serving each
	// subscription, absent the same way.
	capabilities map[string][]string
}

func (s *TunnelSweeper) readConnection(ctx context.Context, connectionID string) (*liveConnection, error) {
	subscriptions, err := s.subscriptionStore.GetSubscriptions(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	live := &liveConnection{
		subscriptions: subscriptions,
		hashes:        make(map[string][]string, len(subscriptions)),
		capabilities:  make(map[string][]string, len(subscriptions)),
	}
	for _, subscription := range subscriptions {
		sessions, err := s.sessionStore.LiveSessions(ctx, connectionID, subscription.ID)
		if err != nil {
			return nil, err
		}
		if len(sessions) == 0 {
			continue
		}
		var hashes, capabilities []string
		for _, session := range sessions {
			hashes = append(hashes, session.ToolHashes...)
			capabilities = append(capabilities, session.Capabilities...)
		}
		live.hashes[subscription.ID] = hashes
		live.capabilities[subscription.ID] = capabilities
	}
	return live, nil
}

// failureMessage returns the error a stalled call is answered with, or "" while
// it should keep waiting.
//
// A call keeps waiting while an attached relay of a subscription it matches can
// serve it, or, for up to offlineWaitLimit, while a subscription it matches has
// nothing attached, because that relay may still come back. It fails when no
// subscription matches it, and when every matching subscription has relays
// attached and none of them declares its definition, or the capability a read
// needs.
func (c *liveConnection) failureMessage(call *StalledRequest, now time.Time) string {
	matched, offline := false, false
	for _, subscription := range c.subscriptions {
		if !subscription.Matches(call.Tags) {
			continue
		}
		matched = true

		hashes, attached := c.hashes[subscription.ID]
		if !attached {
			offline = true
			continue
		}
		if call.RequiredCapability != "" {
			if slices.Contains(c.capabilities[subscription.ID], call.RequiredCapability) {
				return ""
			}
			continue
		}
		if slices.Contains(hashes, call.RequiredToolHash) {
			return ""
		}
	}

	switch {
	case !matched:
		return "no subscription of this connection accepts this call"
	case offline && now.Sub(call.CreatedAt) < offlineWaitLimit:
		return ""
	case offline:
		return "no relay that can serve this call attached within 24 hours"
	case call.RequiredCapability == capabilityResources:
		return "no attached relay can read resources"
	case call.RequiredCapability != "":
		return fmt.Sprintf("no attached relay declares the %s capability", call.RequiredCapability)
	}
	return fmt.Sprintf(
		"no provider currently offers the definition of tool %s that this call was built from; call it again with the one now listed",
		call.RequiredTool)
}

func (s *TunnelSweeper) fail(ctx context.Context, call *StalledRequest, text string) error {
	message, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      call.RequestID,
		"error": map[string]any{
			// -32601 is JSON-RPC's method-not-found, which is what this is:
			// nothing currently serves the definition or the method.
			"code":    -32601,
			"message": text,
		},
	})
	if err != nil {
		return err
	}
	return s.store.FailRequest(ctx, call.ID, &QueueRequest{Message: message})
}
