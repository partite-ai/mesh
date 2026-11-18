package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// sweepPageSize is how many stalled calls sweepQueueStore returns at a time.
const sweepPageSize = 2

// sweepQueueStore returns its stalled calls a page at a time, and records what
// the sweeper failed.
type sweepQueueStore struct {
	mu      sync.Mutex
	stalled []*StalledRequest
	failed  map[string]*QueueRequest
	// answeredBefore is the time the sweeper deleted unread answers before.
	answeredBefore time.Time
}

func (s *sweepQueueStore) FindStalledRequests(_ context.Context, _ time.Time, after string) ([]*StalledRequest, error) {
	start := 0
	if after != "" {
		start = slices.IndexFunc(s.stalled, func(call *StalledRequest) bool { return call.ID == after }) + 1
	}
	return s.stalled[start:min(start+sweepPageSize, len(s.stalled))], nil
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

func (s *sweepQueueStore) DeleteUnreadResponses(_ context.Context, answeredBefore time.Time) (int, error) {
	s.answeredBefore = answeredBefore
	return 0, nil
}

// attachedStore reports which relays are attached to each subscription.
type attachedStore struct {
	bySubID map[string][]*RelaySession
}

func (s *attachedStore) LiveSessions(_ context.Context, _, subscriptionID string) ([]*RelaySession, error) {
	return s.bySubID[subscriptionID], nil
}

func (s *attachedStore) PeekDeclaration(context.Context, string, string) (*RelaySession, error) {
	return nil, nil
}

func (s *attachedStore) CreateSession(context.Context, *TunnelKey, *RelaySession, string) (string, error) {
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

func stalledCall(hash string, tags ...Tag) *StalledRequest {
	return &StalledRequest{
		ID:               "qreq_1",
		ConnectionID:     "conn-1",
		RequestID:        "req-1",
		Tags:             tags,
		RequiredTool:     "search",
		RequiredToolHash: hash,
		CreatedAt:        time.Now().Add(-2 * stalledAfter),
	}
}

// A sweep deletes the answers nobody read in the week since they came.
func TestSweeperDeletesAnswersUnreadForAWeek(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		queue := &sweepQueueStore{}
		if err := newSweeper(queue, nil, nil).Sweep(t.Context()); err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		if want := time.Now().Add(-7 * 24 * time.Hour); !queue.answeredBefore.Equal(want) {
			t.Errorf("deleted answers from before %v, want %v", queue.answeredBefore, want)
		}
	})
}

// Nothing attached means the relay is offline, which is the good path: the call
// waits and the run stays suspended until it comes back.
func TestSweeperLeavesCallsWaitingWhenNothingIsAttached(t *testing.T) {
	queue := &sweepQueueStore{stalled: []*StalledRequest{stalledCall("hash-a")}}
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
	queue := &sweepQueueStore{stalled: []*StalledRequest{stalledCall("hash-a")}}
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
	queue := &sweepQueueStore{stalled: []*StalledRequest{stalledCall("hash-old")}}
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
	queue := &sweepQueueStore{stalled: []*StalledRequest{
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

func stalledRead() *StalledRequest {
	return &StalledRequest{ID: "qreq_2", ConnectionID: "conn-1", RequestID: "req-2", RequiredCapability: capabilityResources, CreatedAt: time.Now().Add(-2 * stalledAfter)}
}

// A read waits while a relay that reads resources is attached, and also while
// nothing is attached, since such a relay may come back.
func TestSweeperKeepsReadsSomeRelayCanServe(t *testing.T) {
	subs := []*Subscription{{ID: "sub-1", Name: "main"}}
	for name, attached := range map[string]map[string][]*RelaySession{
		"reading relay attached": {"sub-1": {{Capabilities: []string{"resources", "tools"}}}},
		"nothing attached":       {},
	} {
		queue := &sweepQueueStore{stalled: []*StalledRequest{stalledRead()}}
		if err := newSweeper(queue, subs, attached).Sweep(context.Background()); err != nil {
			t.Fatalf("%s: Sweep: %v", name, err)
		}
		if len(queue.failed) != 0 {
			t.Errorf("%s: the read was failed", name)
		}
	}
}

// A read fails once relays are attached and none of them reads resources.
func TestSweeperFailsReadsNoAttachedRelayCanServe(t *testing.T) {
	queue := &sweepQueueStore{stalled: []*StalledRequest{stalledRead()}}
	sweeper := newSweeper(queue,
		[]*Subscription{{ID: "sub-1", Name: "main"}},
		map[string][]*RelaySession{"sub-1": {{ToolHashes: []string{"hash-a"}, Capabilities: []string{"tools"}}}})

	if err := sweeper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	failed, ok := queue.failed["qreq_2"]
	if !ok {
		t.Fatal("the read was not failed")
	}
	var answer struct {
		ID    string `json:"id"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(failed.Message, &answer); err != nil {
		t.Fatal(err)
	}
	if answer.ID != "req-2" || answer.Error.Message != "no attached relay can read resources" {
		t.Errorf("answer = %+v", answer)
	}
}

// failureText decodes the error a failed call was answered with.
func failureText(t *testing.T, failed *QueueRequest) string {
	t.Helper()
	var answer struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(failed.Message, &answer); err != nil {
		t.Fatal(err)
	}
	return answer.Error.Message
}

// A call no subscription accepts is never claimed, so it fails. That covers a
// deleted connection, which has no subscriptions, and subscriptions whose
// criteria changed.
func TestSweeperFailsCallsNoSubscriptionAccepts(t *testing.T) {
	for name, subs := range map[string][]*Subscription{
		"deleted connection":       {},
		"no matching subscription": {{ID: "sub-1", Name: "prod", Criteria: []Tag{{Name: "env", Value: "prod"}}}},
	} {
		queue := &sweepQueueStore{stalled: []*StalledRequest{stalledCall("hash-a", Tag{Name: "env", Value: "dev"})}}
		if err := newSweeper(queue, subs, nil).Sweep(context.Background()); err != nil {
			t.Fatalf("%s: Sweep: %v", name, err)
		}
		failed, ok := queue.failed["qreq_1"]
		if !ok {
			t.Errorf("%s: the call was not failed", name)
			continue
		}
		if got := failureText(t, failed); got != "no subscription of this connection accepts this call" {
			t.Errorf("%s: failed with %q", name, got)
		}
	}
}

// A call waits for an offline relay for up to a day, and then fails.
func TestSweeperFailsCallsAfterADayOffline(t *testing.T) {
	for name, tc := range map[string]struct {
		age    time.Duration
		failed bool
	}{
		"waited under a day": {offlineWaitLimit - time.Minute, false},
		"waited a day":       {offlineWaitLimit + time.Minute, true},
	} {
		call := stalledCall("hash-a")
		call.CreatedAt = time.Now().Add(-tc.age)
		queue := &sweepQueueStore{stalled: []*StalledRequest{call}}
		if err := newSweeper(queue, []*Subscription{{ID: "sub-1", Name: "default"}}, nil).Sweep(context.Background()); err != nil {
			t.Fatalf("%s: Sweep: %v", name, err)
		}
		failed, ok := queue.failed["qreq_1"]
		if ok != tc.failed {
			t.Errorf("%s: failed = %v, want %v", name, ok, tc.failed)
			continue
		}
		if ok && failureText(t, failed) != "no relay that can serve this call attached within 24 hours" {
			t.Errorf("%s: failed with %q", name, failureText(t, failed))
		}
	}
}

// Calls waiting for an offline relay do not hide a stranded call queued after
// them, however many there are.
func TestSweeperReadsPastCallsThatKeepWaiting(t *testing.T) {
	queue := &sweepQueueStore{}
	for i := range 3 * sweepPageSize {
		call := stalledCall("hash-a", Tag{Name: "env", Value: "dev"})
		call.ID = fmt.Sprintf("qreq_waiting_%d", i)
		queue.stalled = append(queue.stalled, call)
	}
	stranded := stalledCall("hash-old")
	stranded.ID = "qreq_stranded"
	queue.stalled = append(queue.stalled, stranded)

	sweeper := newSweeper(queue,
		[]*Subscription{
			{ID: "sub-offline", Name: "offline", Criteria: []Tag{{Name: "env", Value: "dev"}}},
			{ID: "sub-online", Name: "online"},
		},
		map[string][]*RelaySession{"sub-online": {{ToolHashes: []string{"hash-new"}}}})
	if err := sweeper.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(queue.failed) != 1 || queue.failed["qreq_stranded"] == nil {
		t.Errorf("failed %v, want only the stranded call", slices.Collect(maps.Keys(queue.failed)))
	}
}
