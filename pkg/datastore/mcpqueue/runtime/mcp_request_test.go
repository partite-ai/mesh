package runtime_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	mcpqdb "github.com/partite-ai/mesh/pkg/datastore/mcpqueue"
	mcpqmigrations "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/migrations"
	mcpqruntime "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	_ "modernc.org/sqlite"
)

var registerStdlibOnce sync.Once

func setup(t *testing.T) (*mcpqruntime.McpRequestStore, changenotifier.ChangeNotifier) {
	t.Helper()
	store, notifier, _ := setupWithDB(t)
	return store, notifier
}

func setupWithDB(t *testing.T) (*mcpqruntime.McpRequestStore, changenotifier.ChangeNotifier, *tx.DB) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/queue.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := mcpqmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 4,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	db := tx.NewDB(txp)
	return mcpqruntime.NewMcpRequestStore(db, txp.ChangeNotifier(), mcpqdb.NewMcpQueueRequestQueries(db)), txp.ChangeNotifier(), db
}

func queueRequest(t *testing.T, store *mcpqruntime.McpRequestStore, requestID string, tags []mcp.Tag) {
	t.Helper()
	err := store.CreateRequest(context.Background(), "conn-1", requestID, nil, &mcp.QueueRequest{
		ConversationID: "convo-1",
		Message:        json.RawMessage(`{"jsonrpc":"2.0","id":"` + requestID + `","method":"tools/list"}`),
		Tags:           tags,
	})
	if err != nil {
		t.Fatalf("CreateRequest(%s): %v", requestID, err)
	}
}

func take(t *testing.T, store *mcpqruntime.McpRequestStore, subscription *mcp.Subscription, toolHashes []string, lease time.Duration) *mcp.DeliveredRequest {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	delivered, err := store.TakeOutboundRequest(ctx, "conn-1", subscription, toolHashes, nil, optional.Of(lease))
	if err != nil {
		t.Fatalf("TakeOutboundRequest: %v", err)
	}
	if delivered == nil {
		t.Fatal("expected a delivery")
	}
	return delivered
}

// Delivery is oldest first, and each one mints its own receipt.
func TestDeliveryIsInOrderWithDistinctReceipts(t *testing.T) {
	store, _ := setup(t)

	queueRequest(t, store, "req-1", nil)
	queueRequest(t, store, "req-2", nil)

	first := take(t, store, nil, nil, time.Minute)
	if err := store.CompleteRequest(context.Background(), first.Receipt, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{}}`),
	}); err != nil {
		t.Fatalf("CompleteRequest: %v", err)
	}

	second := take(t, store, nil, nil, time.Minute)
	if first.Receipt == second.Receipt {
		t.Fatal("each delivery must mint its own receipt")
	}
	if first.Receipt == "" || second.Receipt == "" {
		t.Fatal("a delivery must carry a receipt")
	}
}

// A receipt is retired by completion, so a second submission cannot overwrite a
// result that already landed.
func TestCompletingTwiceIsRefused(t *testing.T) {
	store, _ := setup(t)
	queueRequest(t, store, "req-1", nil)

	delivered := take(t, store, nil, nil, time.Minute)
	reply := &mcp.QueueRequest{Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{}}`)}

	if err := store.CompleteRequest(context.Background(), delivered.Receipt, reply); err != nil {
		t.Fatalf("CompleteRequest: %v", err)
	}
	if err := store.CompleteRequest(context.Background(), delivered.Receipt, reply); !errors.Is(err, mcp.ErrUnknownReceipt) {
		t.Fatalf("expected ErrUnknownReceipt on the second completion, got %v", err)
	}
}

// An expired lease does not by itself retire a receipt. A relay that was merely
// slow, or briefly disconnected, still lands its result — which is better than
// running the tool a second time.
func TestLateSubmissionSucceedsWhenNothingReclaimed(t *testing.T) {
	store, _ := setup(t)
	queueRequest(t, store, "req-1", nil)

	// A lease that has already expired by the time the submission arrives.
	delivered := take(t, store, nil, nil, time.Nanosecond)
	time.Sleep(5 * time.Millisecond)

	err := store.CompleteRequest(context.Background(), delivered.Receipt, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{}}`),
	})
	if err != nil {
		t.Fatalf("a late submission should be accepted when nothing reclaimed the request: %v", err)
	}
}

// Once another relay has taken the request, the previous holder is fenced out:
// claiming writes a fresh receipt, so the old one matches nothing.
func TestReclaimFencesOutThePreviousHolder(t *testing.T) {
	store, _ := setup(t)
	queueRequest(t, store, "req-1", nil)

	first := take(t, store, nil, nil, time.Nanosecond)
	time.Sleep(5 * time.Millisecond)

	// The lease has expired, so the request is available again.
	second := take(t, store, nil, nil, time.Minute)
	if second.Receipt == first.Receipt {
		t.Fatal("reclaiming must mint a new receipt")
	}

	err := store.CompleteRequest(context.Background(), first.Receipt, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{"stale":true}}`),
	})
	if !errors.Is(err, mcp.ErrUnknownReceipt) {
		t.Fatalf("expected the stale receipt to be refused, got %v", err)
	}

	// The current holder still can.
	if err := store.CompleteRequest(context.Background(), second.Receipt, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{}}`),
	}); err != nil {
		t.Fatalf("the current holder should be able to complete: %v", err)
	}
}

// Releasing hands the request straight back, so another relay takes it now rather
// than when the lease would have expired.
func TestReleaseMakesTheRequestAvailableAgain(t *testing.T) {
	store, _ := setup(t)
	queueRequest(t, store, "req-1", nil)

	first := take(t, store, nil, nil, time.Hour)
	if err := store.ReleaseRequest(context.Background(), first.Receipt); err != nil {
		t.Fatalf("ReleaseRequest: %v", err)
	}

	// Available immediately, despite the hour-long lease it was taken under.
	second := take(t, store, nil, nil, time.Minute)
	if second.Receipt == first.Receipt {
		t.Fatal("re-delivery must mint a new receipt")
	}

	// And the released receipt is retired.
	if err := store.CompleteRequest(context.Background(), first.Receipt, &mcp.QueueRequest{}); !errors.Is(err, mcp.ErrUnknownReceipt) {
		t.Fatalf("expected the released receipt to be refused, got %v", err)
	}
}

// Extending keeps a request from being offered elsewhere while it is still being
// served.
func TestExtendKeepsTheRequestHeld(t *testing.T) {
	store, _ := setup(t)
	queueRequest(t, store, "req-1", nil)

	delivered := take(t, store, nil, nil, time.Nanosecond)
	if err := store.ExtendRequestLease(context.Background(), delivered.Receipt, optional.Of(time.Hour)); err != nil {
		t.Fatalf("ExtendRequestLease: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := store.TakeOutboundRequest(ctx, "conn-1", nil, nil, nil, optional.Of(time.Minute)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected no delivery while the lease is held, got %v", err)
	}
}

// Matching happens at poll time, against the tags the message carries.
func TestSubscriptionCriteriaSelectWhichMessageIsTaken(t *testing.T) {
	store, _ := setup(t)

	queueRequest(t, store, "req-prod", []mcp.Tag{{Name: "env", Value: "prod"}})
	queueRequest(t, store, "req-dev", []mcp.Tag{{Name: "env", Value: "dev"}})

	dev := &mcp.Subscription{ID: "sub-dev", Name: "dev", Criteria: []mcp.Tag{{Name: "env", Value: "dev"}}}

	// The dev subscription skips the older prod message.
	delivered := take(t, store, dev, nil, time.Minute)
	if !bytesContain(delivered.Request.Message, "req-dev") {
		t.Fatalf("expected the dev message, got %s", delivered.Request.Message)
	}

	// And with the dev message taken, there is nothing else for it.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := store.TakeOutboundRequest(ctx, "conn-1", dev, nil, nil, optional.Of(time.Minute)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected no further delivery for the dev subscription, got %v", err)
	}

	// An unconstrained subscription still takes the prod message.
	remaining := take(t, store, &mcp.Subscription{ID: "sub-all", Name: "all"}, nil, time.Minute)
	if !bytesContain(remaining.Request.Message, "req-prod") {
		t.Fatalf("expected the prod message, got %s", remaining.Request.Message)
	}
}

// A synchronous request queues and waits as one operation, and the reply it waits for
// is keyed by its request id rather than by the receipt.
func TestSynchronousRequestSeesACompletedReply(t *testing.T) {
	store, _ := setup(t)

	done := make(chan *mcp.QueueRequest, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		reply, err := store.SendSynchronousRequest(ctx, "conn-1", "req-1", &mcp.QueueRequest{
			ConversationID: "convo-1",
			Message:        json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"tools/list"}`),
		})
		if err != nil {
			close(done)
			return
		}
		done <- reply
	}()

	// The request has to be visible to this side, which is what makes queueing and
	// waiting one operation rather than two.
	delivered := take(t, store, nil, nil, time.Minute)

	if err := store.CompleteRequest(context.Background(), delivered.Receipt, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{"ok":true}}`),
	}); err != nil {
		t.Fatalf("CompleteRequest: %v", err)
	}

	select {
	case reply := <-done:
		if reply == nil || !bytesContain(reply.Message, `"ok":true`) {
			t.Fatalf("expected the completed reply, got %v", reply)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("AwaitResponse never saw the reply")
	}
}

func bytesContain(haystack json.RawMessage, needle string) bool {
	return strings.Contains(string(haystack), needle)
}

// A backlog of messages a subscription does not accept must not hide the one
// behind them.
//
// This is why matching belongs in the claim. A scan that read a bounded batch and
// filtered it in memory would stop before reaching the matching message and report
// that there was no work, starving the subscription for as long as the backlog
// stood.
func TestABacklogDoesNotStarveASubscription(t *testing.T) {
	store, _ := setup(t)

	for i := range 500 {
		queueRequest(t, store, fmt.Sprintf("req-prod-%d", i), []mcp.Tag{{Name: "env", Value: "prod"}})
	}
	queueRequest(t, store, "req-dev", []mcp.Tag{{Name: "env", Value: "dev"}})

	dev := &mcp.Subscription{ID: "sub-dev", Name: "dev", Criteria: []mcp.Tag{{Name: "env", Value: "dev"}}}
	delivered := take(t, store, dev, nil, time.Minute)

	if !bytesContain(delivered.Request.Message, "req-dev") {
		t.Fatalf("expected the dev message from behind the backlog, got %s", delivered.Request.Message)
	}
}

// Several criteria all have to be satisfied.
func TestEveryCriterionMustMatch(t *testing.T) {
	store, _ := setup(t)

	queueRequest(t, store, "req-partial", []mcp.Tag{{Name: "env", Value: "dev"}})
	queueRequest(t, store, "req-full", []mcp.Tag{
		{Name: "env", Value: "dev"},
		{Name: "developer", Value: "bob"},
	})

	bob := &mcp.Subscription{ID: "sub-bob", Name: "bob", Criteria: []mcp.Tag{
		{Name: "env", Value: "dev"},
		{Name: "developer", Value: "bob"},
	}}

	delivered := take(t, store, bob, nil, time.Minute)
	if !bytesContain(delivered.Request.Message, "req-full") {
		t.Fatalf("expected only the fully matching message, got %s", delivered.Request.Message)
	}
}

// Containment, not equality: a conversation carrying more tags than the criteria
// ask for still matches, including a tag name that holds several values.
func TestExtraTagsStillMatch(t *testing.T) {
	store, _ := setup(t)

	queueRequest(t, store, "req-1", []mcp.Tag{
		{Name: "env", Value: "dev"},
		{Name: "env", Value: "staging"},
		{Name: "channel", Value: "slack"},
	})

	dev := &mcp.Subscription{ID: "sub-dev", Name: "dev", Criteria: []mcp.Tag{{Name: "env", Value: "dev"}}}
	delivered := take(t, store, dev, nil, time.Minute)
	if !bytesContain(delivered.Request.Message, "req-1") {
		t.Fatalf("expected the message to match, got %s", delivered.Request.Message)
	}
}

// Two relays polling the same subscription each get their own message rather than
// both claiming one.
func TestConcurrentClaimsDoNotCollide(t *testing.T) {
	store, _ := setup(t)

	queueRequest(t, store, "req-1", nil)
	queueRequest(t, store, "req-2", nil)

	type result struct {
		delivered *mcp.DeliveredRequest
		err       error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			delivered, err := store.TakeOutboundRequest(ctx, "conn-1", nil, nil, nil, optional.Of(time.Minute))
			results <- result{delivered, err}
		}()
	}

	seen := map[string]bool{}
	for range 2 {
		got := <-results
		if got.err != nil {
			t.Fatalf("TakeOutboundRequest: %v", got.err)
		}
		if seen[got.delivered.Receipt] {
			t.Fatal("two claims returned the same receipt")
		}
		seen[got.delivered.Receipt] = true
	}
	if len(seen) != 2 {
		t.Fatalf("expected two distinct deliveries, got %d", len(seen))
	}
}

// A tool call carries the hash of the definition it was built from, and only a
// relay declaring that exact definition may claim it. That is what stops a relay
// running an older schema taking arguments shaped for a newer one.
func TestClaimMatchesTheRequiredToolHash(t *testing.T) {
	store, _ := setup(t)

	err := store.CreateRequest(context.Background(), "conn-1", "req-1", nil, &mcp.QueueRequest{
		ConversationID:   "convo-1",
		Message:          json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"tools/call"}`),
		RequiredTool:     "search",
		RequiredToolHash: "hash-new",
	})
	if err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}

	// A relay on the old definition sees nothing, however long it waits.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := store.TakeOutboundRequest(ctx, "conn-1", nil, []string{"hash-old"}, nil, optional.Of(time.Minute)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a relay without the definition must not claim the call, got %v", err)
	}

	// A relay declaring it takes it.
	delivered := take(t, store, nil, []string{"hash-old", "hash-new"}, time.Minute)
	if delivered.Receipt == "" {
		t.Fatal("expected the matching relay to claim the call")
	}
}

// Anything that is not a tool call carries no hash, and any relay may take it.
func TestClaimTakesUnhashedMessages(t *testing.T) {
	store, _ := setup(t)
	queueRequest(t, store, "req-1", nil)

	delivered := take(t, store, nil, []string{"hash-unrelated"}, time.Minute)
	if delivered.Receipt == "" {
		t.Fatal("a message with no required tool should be claimable by anyone")
	}
}

// Tags are compared in their flattened form, so a name carrying the separator
// must not be able to look like a different tag. Without escaping, a message
// tagged {"a=b": "c"} and a subscription selecting {"a": "b=c"} would both render
// as "a=b=c" and the message would be delivered to a subscription it does not
// belong to.
func TestTagsWithSeparatorsDoNotCollide(t *testing.T) {
	store, _ := setup(t)

	err := store.CreateRequest(context.Background(), "conn-1", "req-1", nil, &mcp.QueueRequest{
		ConversationID: "convo-1",
		Message:        json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"tools/list"}`),
		Tags:           []mcp.Tag{{Name: "a=b", Value: "c"}},
	})
	if err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}

	lookalike := &mcp.Subscription{ID: "sub-1", Name: "lookalike", Criteria: []mcp.Tag{{Name: "a", Value: "b=c"}}}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := store.TakeOutboundRequest(ctx, "conn-1", lookalike, nil, nil, optional.Of(time.Minute)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a differently named tag must not match, got %v", err)
	}

	// The subscription that really does select it takes it.
	exact := &mcp.Subscription{ID: "sub-2", Name: "exact", Criteria: []mcp.Tag{{Name: "a=b", Value: "c"}}}
	if delivered := take(t, store, exact, nil, time.Minute); delivered.Receipt == "" {
		t.Fatal("the matching subscription should have taken it")
	}
}

// A resources/read is claimed only by a relay whose server declared the resources
// capability. A relay without it passes over the read to the next message.
func TestClaimMatchesTheRequiredCapability(t *testing.T) {
	store, _ := setup(t)

	err := store.CreateRequest(context.Background(), "conn-1", "req-1", nil, &mcp.QueueRequest{
		ConversationID:     "convo-1",
		Message:            json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"resources/read","params":{"uri":"doc://1"}}`),
		RequiredCapability: "resources",
	})
	if err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
	queueRequest(t, store, "req-2", nil)

	takeWith := func(capabilities []string) *mcp.DeliveredRequest {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		delivered, err := store.TakeOutboundRequest(ctx, "conn-1", nil, nil, capabilities, optional.Of(time.Minute))
		if err != nil {
			t.Fatalf("TakeOutboundRequest: %v", err)
		}
		return delivered
	}

	if got := takeWith([]string{"tools"}); !strings.Contains(string(got.Request.Message), `"req-2"`) {
		t.Fatalf("a relay without resources took %s, want req-2", got.Request.Message)
	}
	if got := takeWith([]string{"resources", "tools"}); !strings.Contains(string(got.Request.Message), `"resources/read"`) {
		t.Fatalf("a relay with resources took %s, want the read", got.Request.Message)
	}
}

// A read nobody has claimed is found by the sweep, with the capability it needs.
func TestStalledReadsAreFound(t *testing.T) {
	store, _ := setup(t)
	err := store.CreateRequest(context.Background(), "conn-1", "req-1", nil, &mcp.QueueRequest{
		Message:            json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"resources/read"}`),
		RequiredCapability: "resources",
	})
	if err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
	queueRequest(t, store, "req-2", nil)

	stalled, err := store.FindStalledRequests(context.Background(), time.Now().Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stalled) != 1 || stalled[0].RequestID != "req-1" || stalled[0].RequiredCapability != "resources" {
		t.Fatalf("stalled = %+v, want only the read", stalled)
	}
}

// The sweep reads the stalled calls a page at a time, each page starting after
// the last call of the one before, and learns when each call was queued.
func TestStalledCallsArePagedByID(t *testing.T) {
	store, _ := setup(t)
	before := time.Now().Add(-time.Second)
	for _, requestID := range []string{"req-1", "req-2"} {
		if err := store.CreateRequest(context.Background(), "conn-1", requestID, nil, &mcp.QueueRequest{
			Message:          json.RawMessage(`{"jsonrpc":"2.0","id":"` + requestID + `","method":"tools/call"}`),
			RequiredTool:     "search",
			RequiredToolHash: "hash-a",
		}); err != nil {
			t.Fatalf("CreateRequest: %v", err)
		}
	}

	all, err := store.FindStalledRequests(context.Background(), time.Now().Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].RequestID != "req-1" || all[0].CreatedAt.Before(before) {
		t.Fatalf("stalled = %+v, want both calls in order with when they were queued", all)
	}
	rest, err := store.FindStalledRequests(context.Background(), time.Now().Add(time.Hour), all[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || rest[0].RequestID != "req-2" {
		t.Fatalf("after the first call: %+v, want only req-2", rest)
	}
}

// A wait that has already ended still claims what is queued, and reports a
// queue with nothing for it as a wait that ended, not as a failed query.
func TestAnEndedWaitStillClaims(t *testing.T) {
	store, _ := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()

	if _, err := store.TakeOutboundRequest(ctx, "conn-1", nil, nil, nil, optional.Of(time.Minute)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("an empty queue: err = %v, want the wait to end", err)
	}

	queueRequest(t, store, "req-1", nil)
	delivered, err := store.TakeOutboundRequest(ctx, "conn-1", nil, nil, nil, optional.Of(time.Minute))
	if err != nil || delivered == nil {
		t.Fatalf("a queued request: delivered %v, err %v", delivered, err)
	}
}

// A stalled call that is failed answers the caller waiting on it.
func TestAFailedStalledCallAnswersItsCaller(t *testing.T) {
	store, _ := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	done := make(chan *mcp.QueueRequest, 1)
	go func() {
		reply, _ := store.SendSynchronousRequest(ctx, "conn-1", "req-1", &mcp.QueueRequest{
			ConversationID:   "convo-1",
			Message:          json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"tools/call"}`),
			RequiredTool:     "search",
			RequiredToolHash: "hash-old",
		})
		done <- reply
	}()

	var stalled []*mcp.StalledRequest
	for len(stalled) == 0 {
		var err error
		if stalled, err = store.FindStalledRequests(ctx, time.Now().Add(time.Hour), ""); err != nil {
			t.Fatalf("FindStalledRequests: %v", err)
		}
	}
	if err := store.FailRequest(ctx, stalled[0].ID, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","error":{"code":-32601,"message":"gone"}}`),
	}); err != nil {
		t.Fatalf("FailRequest: %v", err)
	}

	if reply := <-done; reply == nil || !bytesContain(reply.Message, `"message":"gone"`) {
		t.Fatalf("reply = %v, want the failure", reply)
	}
}

// queueCall queues a tool call pinned to hash, with nobody waiting on it.
func queueCall(t *testing.T, store *mcpqruntime.McpRequestStore, requestID, hash string) {
	t.Helper()
	if err := store.CreateRequest(context.Background(), "conn-1", requestID, nil, &mcp.QueueRequest{
		Message:          json.RawMessage(`{"jsonrpc":"2.0","id":"` + requestID + `","method":"tools/call"}`),
		RequiredTool:     "search",
		RequiredToolHash: hash,
	}); err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
}

// A call a relay claimed and then stopped serving is found by the sweep once its
// lease expires, and failing it retires the relay's receipt.
func TestACallWhoseLeaseExpiredIsFoundAndFailed(t *testing.T) {
	store, _ := setup(t)
	ctx := context.Background()
	queueCall(t, store, "req-1", "hash-a")
	delivered := take(t, store, nil, []string{"hash-a"}, time.Millisecond)
	time.Sleep(5 * time.Millisecond)

	stalled, err := store.FindStalledRequests(ctx, time.Now().Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stalled) != 1 || stalled[0].RequestID != "req-1" {
		t.Fatalf("stalled = %+v, want the call whose lease expired", stalled)
	}
	if err := store.FailRequest(ctx, stalled[0].ID, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","error":{"code":-32601,"message":"gone"}}`),
	}); err != nil {
		t.Fatalf("FailRequest: %v", err)
	}
	err = store.CompleteRequest(ctx, delivered.Receipt, &mcp.QueueRequest{Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{}}`)})
	if !errors.Is(err, mcp.ErrUnknownReceipt) {
		t.Fatalf("the relay answered a failed call: %v", err)
	}
}

// A call a relay holds a lease on is not the sweep's to fail.
func TestACallUnderLeaseIsNotFound(t *testing.T) {
	store, _ := setup(t)
	queueCall(t, store, "req-1", "hash-a")
	take(t, store, nil, []string{"hash-a"}, time.Hour)

	stalled, err := store.FindStalledRequests(context.Background(), time.Now().Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(stalled) != 0 {
		t.Fatalf("stalled = %+v, want none while the lease is held", stalled)
	}
}

// A synchronous request whose caller stops waiting is deleted: a relay can no
// longer claim it, and one already serving it cannot answer it.
func TestARequestNobodyWaitsForIsDeleted(t *testing.T) {
	for _, claimed := range []bool{false, true} {
		t.Run(fmt.Sprintf("claimed=%v", claimed), func(t *testing.T) {
			store, notifier := setup(t)
			queued := notifier.Watch(changenotifier.EventTypeInsert, "mcp_queue_request")
			defer queued.Close()
			ctx, cancel := context.WithCancel(context.Background())
			sent := make(chan error, 1)
			go func() {
				_, err := store.SendSynchronousRequest(ctx, "conn-1", "req-1", &mcp.QueueRequest{
					Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"tools/list"}`),
				})
				sent <- err
			}()

			var delivered *mcp.DeliveredRequest
			if claimed {
				delivered = take(t, store, nil, nil, time.Hour)
			} else if err := queued.Wait(context.Background()); err != nil {
				t.Fatal(err)
			}
			cancel()
			if err := <-sent; err == nil {
				t.Fatal("SendSynchronousRequest answered a request nobody served")
			}

			waitCtx, waitCancel := context.WithTimeout(context.Background(), 0)
			defer waitCancel()
			if got, err := store.TakeOutboundRequest(waitCtx, "conn-1", nil, nil, nil, optional.Of(time.Minute)); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("a relay took %v, %v, want nothing to take", got, err)
			}
			if claimed {
				err := store.CompleteRequest(context.Background(), delivered.Receipt, &mcp.QueueRequest{Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{}}`)})
				if !errors.Is(err, mcp.ErrUnknownReceipt) {
					t.Fatalf("the relay answered a request nobody waits for: %v", err)
				}
			}
		})
	}
}

// answerRequest queues a request and answers it as a relay does. One with a
// correlation key waits to resume a run; one without waits for its caller.
func answerRequest(t *testing.T, store *mcpqruntime.McpRequestStore, requestID string, correlationKey serializable.Value) {
	t.Helper()
	if err := store.CreateRequest(context.Background(), "conn-1", requestID, correlationKey, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"` + requestID + `","method":"tools/list"}`),
	}); err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
	delivered := take(t, store, nil, nil, time.Minute)
	if err := store.CompleteRequest(context.Background(), delivered.Receipt, &mcp.QueueRequest{
		Message: json.RawMessage(`{"jsonrpc":"2.0","id":"` + requestID + `","result":{}}`),
	}); err != nil {
		t.Fatalf("CompleteRequest: %v", err)
	}
}

// claimAsyncResponse claims a reply in a transaction, and commits the claim
// when commit is set. It reports whether there was a reply.
func claimAsyncResponse(t *testing.T, store *mcpqruntime.McpRequestStore, db *tx.DB, commit bool) bool {
	t.Helper()
	ctx, commitClaim, done, err := db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	_, ok, err := store.ClaimAsyncResponse(ctx, time.Now())
	if err != nil {
		t.Fatalf("ClaimAsyncResponse: %v", err)
	}
	if commit {
		if err := commitClaim(); err != nil {
			t.Fatal(err)
		}
	}
	return ok
}

// A request's answer is deleted when it is read: by the caller waiting for a
// synchronous request, or by the claim that resumes a run with a reply. A
// claim that is rolled back keeps the reply for the next one.
func TestAnAnswerIsDeletedWhenRead(t *testing.T) {
	t.Run("synchronous", func(t *testing.T) {
		store, _ := setup(t)
		sent := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := store.SendSynchronousRequest(ctx, "conn-1", "req-1", &mcp.QueueRequest{
				Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"tools/list"}`),
			})
			sent <- err
		}()
		delivered := take(t, store, nil, nil, time.Minute)
		if err := store.CompleteRequest(context.Background(), delivered.Receipt, &mcp.QueueRequest{
			Message: json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","result":{}}`),
		}); err != nil {
			t.Fatalf("CompleteRequest: %v", err)
		}
		if err := <-sent; err != nil {
			t.Fatalf("SendSynchronousRequest: %v", err)
		}
		if deleted, err := store.DeleteUnreadResponses(context.Background(), time.Now().Add(time.Hour)); err != nil || deleted != 0 {
			t.Errorf("%d answers were left after the caller read its own, %v; want none", deleted, err)
		}
	})

	t.Run("async", func(t *testing.T) {
		store, _, db := setupWithDB(t)
		answerRequest(t, store, "req-1", serializable.NewMap(serializable.ObjectProperty{Key: "conversation_id", Value: serializable.VString("convo-1")}))
		if !claimAsyncResponse(t, store, db, false) {
			t.Fatal("no reply to claim")
		}
		if !claimAsyncResponse(t, store, db, true) {
			t.Fatal("a claim that was rolled back took the reply")
		}
		if claimAsyncResponse(t, store, db, true) {
			t.Error("a delivered reply was claimed again")
		}
		if deleted, err := store.DeleteUnreadResponses(context.Background(), time.Now().Add(time.Hour)); err != nil || deleted != 0 {
			t.Errorf("%d answers were left after the reply was delivered, %v; want none", deleted, err)
		}
	})
}

// Answers nobody read are deleted once older than the time given, in batches
// until none is left. Requests waiting for a relay, and replies waiting to
// resume a run, are kept.
func TestUnreadAnswersAreDeleted(t *testing.T) {
	store, _, db := setupWithDB(t)
	ctx := context.Background()
	queries := mcpqdb.NewMcpQueueRequestQueries(db)
	const unread = 1001
	if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		for i := range unread {
			if _, err := queries.CreateMcpQueueRequest(ctx, &mcpqdb.McpQueueRequestCreateParams{
				RequestType:  mcpqdb.McpRequestTypeRequest,
				ConnectionID: "conn-old",
				RequestID:    optional.Of(fmt.Sprintf("old-%d", i)),
				Status:       mcpqdb.McpRequestStatusResponseDelivered,
				Message:      &mcp.QueueRequest{Message: json.RawMessage(`{}`)},
			}); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	answerRequest(t, store, "req-reply", serializable.NewMap(serializable.ObjectProperty{Key: "conversation_id", Value: serializable.VString("convo-1")}))
	queueRequest(t, store, "req-waiting", nil)

	if deleted, err := store.DeleteUnreadResponses(ctx, time.Now().Add(-time.Hour)); err != nil || deleted != 0 {
		t.Fatalf("deleted %d answers newer than the time given, %v; want none", deleted, err)
	}
	if deleted, err := store.DeleteUnreadResponses(ctx, time.Now().Add(time.Hour)); err != nil || deleted != unread {
		t.Fatalf("deleted %d answers, %v; want %d", deleted, err, unread)
	}
	if delivered := take(t, store, nil, nil, time.Minute); !bytesContain(delivered.Request.Message, "req-waiting") {
		t.Errorf("took %s, want the request still waiting", delivered.Request.Message)
	}
	if !claimAsyncResponse(t, store, db, true) {
		t.Error("the reply waiting to resume a run was deleted")
	}
}
