package runtime_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	conversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
)

// fakeRecorder keeps the turns it was told about.
type fakeRecorder struct {
	turns []conversation.Turn
	fail  error
}

func (f *fakeRecorder) RecordTurn(ctx context.Context, turn conversation.Turn) error {
	if f.fail != nil {
		return f.fail
	}
	f.turns = append(f.turns, turn)
	return nil
}

// setupRecordingStore opens a conversation store that records its turns.
func setupRecordingStore(t *testing.T, recorder conversation.Recorder) (*runtime.ConversationStore, *tx.DB) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/conv.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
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
	txDB := tx.NewDB(txp)
	return runtime.NewConversationStore(txDB, txp.ChangeNotifier(), nil, runtime.WithRecorder(recorder)), txDB
}

// converse runs one request with the outputs given, through the runtime
// conversation, and returns the turns the recorder was told about.
func converse(t *testing.T, recorder *fakeRecorder, cs *runtime.ConversationStore, txDB *tx.DB,
	outputs func(ctx context.Context, req conversation.Request) error,
) []conversation.Turn {
	t.Helper()
	ctx := t.Context()

	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "cmsh_one", "cmsv_one",
			runtime.WithTags([]*common.Tag{
				{Name: "tenant", Value: "acme"},
				{Name: "team", Value: "platform"},
			}))
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}

	requestID, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (conversation.RequestID, error) {
		return conv.AddRequest(ctx, "ask", jsonValue(t, `{"q":"where is my order"}`),
			conversation.WithRequestTags([]*conversation.Tag{
				{Name: "team", Value: "ui"},     // a second value for a key the conversation holds
				{Name: "tenant", Value: "acme"}, // the same pair the conversation holds
				{Name: "user", Value: "Ada"},
			}))
	})
	if err != nil {
		t.Fatalf("add request: %v", err)
	}

	if outputs != nil {
		if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, conv.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
				return outputs(ctx, req)
			})
		}); err != nil {
			t.Fatalf("add outputs: %v", err)
		}
	}
	return recorder.turns
}

func TestConversationRecordsWhatWasSaid(t *testing.T) {
	recorder := &fakeRecorder{}
	cs, txDB := setupRecordingStore(t, recorder)

	turns := converse(t, recorder, cs, txDB, func(ctx context.Context, req conversation.Request) error {
		if err := req.AddThinking(ctx, jsonValue(t, `{"thought":"checking"}`)); err != nil {
			return err
		}
		if err := req.AddMessage(ctx, jsonValue(t, `{"text":"one moment"}`)); err != nil {
			return err
		}
		if err := req.AddTask(ctx, jsonValue(t, `{"question":"what is your order number"}`), jsonValue(t, `{"token":1}`)); err != nil {
			return err
		}
		return req.AddResponse(ctx, jsonValue(t, `{"answer":"it shipped"}`))
	})

	// The request, the message, the task and the response are recorded. The
	// thinking is not.
	if len(turns) != 4 {
		t.Fatalf("%d turns recorded, want 4: %+v", len(turns), turns)
	}

	roles := make([]conversation.SpeakerRole, len(turns))
	for i, turn := range turns {
		roles[i] = turn.Role
	}
	want := []conversation.SpeakerRole{
		conversation.SpeakerRoleUser,  // the request
		conversation.SpeakerRoleAgent, // the message
		conversation.SpeakerRoleAgent, // the task
		conversation.SpeakerRoleAgent, // the response
	}
	for i := range want {
		if roles[i] != want[i] {
			t.Errorf("turn %d is %q, want %q", i, roles[i], want[i])
		}
	}

	for i, turn := range turns {
		if turn.MeshID != "cmsh_one" {
			t.Errorf("turn %d has mesh %q, want the mesh of the conversation", i, turn.MeshID)
		}
		if !strings.HasPrefix(turn.ConversationID, "rcnv_") {
			t.Errorf("turn %d has conversation %q, want the identity of the conversation", i, turn.ConversationID)
		}
		if turn.At.IsZero() {
			t.Errorf("turn %d has no time", i)
		}
		// The turns of a conversation are numbered from one, and each one
		// follows the one before it directly.
		if turn.Sequence != int64(i+1) {
			t.Errorf("turn %d is at sequence %d, want %d", i, turn.Sequence, i+1)
		}
	}

	// A turn names itself, so a write that runs again writes one record.
	if !strings.HasPrefix(turns[0].ExternalID, "request:") {
		t.Errorf("the request is named %q, want it named as a request", turns[0].ExternalID)
	}
	for _, turn := range turns[1:] {
		if !strings.HasPrefix(turn.ExternalID, "output:") {
			t.Errorf("an output is named %q, want it named as an output", turn.ExternalID)
		}
	}

	// The tags of the conversation and of the request reach every turn. The
	// request adds to the conversation rather than replacing it, so a key holds
	// both values, and the pair the two share is kept one time.
	wantTags := []conversation.Tag{
		{Name: "tenant", Value: "acme"},
		{Name: "team", Value: "platform"},
		{Name: "team", Value: "ui"},
		{Name: "user", Value: "Ada"},
	}
	for i, turn := range turns {
		got := make([]conversation.Tag, 0, len(turn.Tags))
		for _, tag := range turn.Tags {
			got = append(got, *tag)
		}
		if len(got) != len(wantTags) {
			t.Errorf("turn %d holds %d tags, want %d: %+v", i, len(got), len(wantTags), got)
			continue
		}
		for j := range wantTags {
			if got[j] != wantTags[j] {
				t.Errorf("turn %d tag %d is %+v, want %+v", i, j, got[j], wantTags[j])
			}
		}
	}
}

func TestEachConversationIsNumberedFromOne(t *testing.T) {
	recorder := &fakeRecorder{}
	cs, txDB := setupRecordingStore(t, recorder)
	ctx := t.Context()

	for _, name := range []string{"first", "second"} {
		conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
			return cs.NewConversation(ctx, "cmsh_one", "cmsv_one")
		})
		if err != nil {
			t.Fatalf("new %s conversation: %v", name, err)
		}
		requestID, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (conversation.RequestID, error) {
			return conv.AddRequest(ctx, "ask", jsonValue(t, `{"q":"hi"}`))
		})
		if err != nil {
			t.Fatalf("add request to the %s conversation: %v", name, err)
		}
		if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, conv.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
				return req.AddResponse(ctx, jsonValue(t, `{"a":"there"}`))
			})
		}); err != nil {
			t.Fatalf("respond in the %s conversation: %v", name, err)
		}
	}

	if len(recorder.turns) != 4 {
		t.Fatalf("%d turns recorded, want 4", len(recorder.turns))
	}
	want := []int64{1, 2, 1, 2}
	for i, turn := range recorder.turns {
		if turn.Sequence != want[i] {
			t.Errorf("turn %d is at sequence %d, want %d: each conversation counts its own turns",
				i, turn.Sequence, want[i])
		}
	}
	if recorder.turns[0].ConversationID == recorder.turns[2].ConversationID {
		t.Error("both conversations have one identity, so the test proves nothing")
	}
}

func TestConversationRecordsATaskResponseAsTheParticipant(t *testing.T) {
	recorder := &fakeRecorder{}
	cs, txDB := setupRecordingStore(t, recorder)
	ctx := t.Context()

	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "cmsh_one", "cmsv_one")
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}
	requestID, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (conversation.RequestID, error) {
		return conv.AddRequest(ctx, "ask", jsonValue(t, `{"q":"where is my order"}`))
	})
	if err != nil {
		t.Fatalf("add request: %v", err)
	}

	// The agent asks the participant something.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, conv.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
			return req.AddTask(ctx, jsonValue(t, `{"question":"which order"}`), jsonValue(t, `{"token":1}`))
		})
	}); err != nil {
		t.Fatalf("add task: %v", err)
	}

	// The answer replies to that task.
	taskID, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (conversation.RequestOutputID, error) {
		var found conversation.RequestOutputID
		for output, err := range conv.GetRequestOutputs(ctx, requestID, conversation.GetRequestOutputsOptionNonBlocking{}) {
			if err != nil {
				return found, err
			}
			if output.OutputType == conversation.RequestOutputTypeTask {
				found = output.ID
			}
		}
		return found, nil
	})
	if err != nil {
		t.Fatalf("read the task: %v", err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, conv.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
			return req.AddTaskResponse(ctx, jsonValue(t, `{"order":"4417"}`), taskID)
		})
	}); err != nil {
		t.Fatalf("add task response: %v", err)
	}

	turns := recorder.turns
	if len(turns) != 3 {
		t.Fatalf("%d turns recorded, want 3: %+v", len(turns), turns)
	}
	if turns[1].Role != conversation.SpeakerRoleAgent {
		t.Errorf("a task is %q, want it to be the agent", turns[1].Role)
	}
	if turns[2].Role != conversation.SpeakerRoleUser {
		t.Errorf("the answer to a task is %q, want it to be the participant", turns[2].Role)
	}
}

func TestAFailingRecorderFailsTheWrite(t *testing.T) {
	recorder := &fakeRecorder{fail: fmt.Errorf("memory is unavailable")}
	cs, txDB := setupRecordingStore(t, recorder)
	ctx := t.Context()

	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "cmsh_one", "cmsv_one")
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}

	_, err = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (conversation.RequestID, error) {
		return conv.AddRequest(ctx, "ask", jsonValue(t, `{"q":"hi"}`))
	})
	if err == nil {
		t.Fatal("the request was written, want the failure of the recorder to fail it")
	}

	// Nothing of the request survives, because the write and the record are in
	// one transaction.
	requests, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (int, error) {
		held, err := cs.GetConversationRequests(ctx, conv.InternalID)
		return len(held), err
	})
	if err != nil {
		t.Fatalf("read the requests: %v", err)
	}
	if requests != 0 {
		t.Errorf("%d requests remain, want none", requests)
	}
}

var _ = optional.Of[int]
