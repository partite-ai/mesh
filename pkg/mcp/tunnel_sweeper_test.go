package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// sweepQueueStore records what the sweeper failed.
type sweepQueueStore struct {
	mu      sync.Mutex
	stalled []*StalledToolCall
	failed  map[string]*QueueRequest
}

func (s *sweepQueueStore) FindStalledToolCalls(context.Context, time.Time) ([]*StalledToolCall, error) {
	return s.stalled, nil
}

func (s *sweepQueueStore) FailRequest(_ context.Context, id string, content *QueueRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed == nil {
		s.failed = make(map[string]*QueueRequest)
	}
	s.failed[id] = content
	return nil
}

// attachedStore reports which relays are attached to each subscription.
type attachedStore struct {
	bySubID map[string][]*RelaySession
}

func (s *attachedStore) LiveSessions(_ context.Context, _, subscriptionID string) ([]*RelaySession, error) {
	return s.bySubID[subscriptionID], nil
}

func (s *attachedStore) Declaration(context.Context, string, string) (*RelaySession, error) {
	return nil, nil
}

func (s *attachedStore) PeekDeclaration(context.Context, string, string) (*RelaySession, error) {
	return nil, nil
}

func (s *attachedStore) CreateSession(context.Context, *TunnelKey, *RelaySession) (string, error) {
	return "", errors.New("not used")
}

func (s *attachedStore) ResolveSession(context.Context, string, string) (*RelaySession, error) {
	return nil, ErrRelaySessionGone
}

func (s *attachedStore) TouchSession(context.Context, string) error { return nil }
func (s *attachedStore) EndSession(context.Context, string) error   { return nil }

func newSweeper(queue *sweepQueueStore, subs []*Subscription, attached map[string][]*RelaySession) *TunnelSweeper {
	return &TunnelSweeper{
		store:             queue,
		subscriptionStore: &fakeSubscriptionStore{subscriptions: subs},
		sessionStore:      &attachedStore{bySubID: attached},
	}
}

func stalledCall(hash string, tags ...Tag) *StalledToolCall {
	return &StalledToolCall{
		ID:               "qreq_1",
		ConnectionID:     "conn-1",
		RequestID:        "req-1",
		Tags:             tags,
		RequiredTool:     "search",
		RequiredToolHash: hash,
	}
}

// Nothing attached means the relay is offline, which is the good path: the call
// waits and the run stays suspended until it comes back.
func TestSweeperLeavesCallsWaitingWhenNothingIsAttached(t *testing.T) {
	queue := &sweepQueueStore{stalled: []*StalledToolCall{stalledCall("hash-a")}}
	sweeper := newSweeper(queue, []*Subscription{{ID: "sub-1", Name: "default"}}, nil)

	if err := sweeper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(queue.failed) != 0 {
		t.Fatal("a call waiting for an offline relay must not be failed")
	}
}

// A relay is attached and declares the definition, so the call is simply waiting
// its turn.
func TestSweeperLeavesCallsAnAttachedRelayCanServe(t *testing.T) {
	queue := &sweepQueueStore{stalled: []*StalledToolCall{stalledCall("hash-a")}}
	sweeper := newSweeper(queue,
		[]*Subscription{{ID: "sub-1", Name: "default"}},
		map[string][]*RelaySession{"sub-1": {{ToolHashes: []string{"hash-a"}}}})

	if err := sweeper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(queue.failed) != 0 {
		t.Fatal("a call a relay can serve must not be failed")
	}
}

// Relays are attached and none offers that definition, which is what a finished
// rolling deploy looks like. The call would wait forever, so the model hears now.
func TestSweeperFailsCallsNoAttachedRelayOffers(t *testing.T) {
	queue := &sweepQueueStore{stalled: []*StalledToolCall{stalledCall("hash-old")}}
	sweeper := newSweeper(queue,
		[]*Subscription{{ID: "sub-1", Name: "default"}},
		map[string][]*RelaySession{"sub-1": {{ToolHashes: []string{"hash-new"}}}})

	if err := sweeper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	failed, ok := queue.failed["qreq_1"]
	if !ok {
		t.Fatal("a call no attached relay can serve should have been failed")
	}

	var answer struct {
		ID    string `json:"id"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(failed.Message, &answer); err != nil {
		t.Fatalf("decoding the failure: %v", err)
	}
	if answer.ID != "req-1" {
		t.Fatalf("the answer must carry the id the call was queued under, got %q", answer.ID)
	}
	if !strings.Contains(answer.Error.Message, "search") {
		t.Fatalf("expected the tool named in the error, got %q", answer.Error.Message)
	}
}

// One matching subscription with nothing attached is enough to keep waiting on,
// even when another has relays that cannot serve the call.
func TestSweeperWaitsWhenAnyMatchingSubscriptionIsOffline(t *testing.T) {
	queue := &sweepQueueStore{stalled: []*StalledToolCall{
		stalledCall("hash-a", Tag{Name: "env", Value: "dev"}),
	}}
	sweeper := newSweeper(queue,
		[]*Subscription{
			{ID: "sub-online", Name: "online"},
			{ID: "sub-offline", Name: "offline", Criteria: []Tag{{Name: "env", Value: "dev"}}},
		},
		map[string][]*RelaySession{"sub-online": {{ToolHashes: []string{"hash-other"}}}})

	if err := sweeper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(queue.failed) != 0 {
		t.Fatal("a call whose other subscription is merely offline must keep waiting")
	}
}
