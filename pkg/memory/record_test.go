package memory_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// recorded is a mesh with one memory store attached, ready to record turns.
type recorded struct {
	db      *tx.DB
	svc     *memory.Service
	meshID  configuration.MeshID
	storeID configuration.MemoryStoreID

	// modelProfileID is the profile the mesh was seeded with. A scope that runs
	// a layer names it.
	modelProfileID configuration.ModelProfileID
}

func setupRecorded(t *testing.T, store *configuration.MemoryStoreCreateParams) recorded {
	t.Helper()
	ctx := t.Context()
	db := setupConfigDB(t)
	svc := setupService(t, db)

	var meshID configuration.MeshID
	var storeID configuration.MemoryStoreID
	var modelProfileID configuration.ModelProfileID
	_, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		provider, err := configuration.NewModelProviderQueries(db).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           "anthropic",
			ProviderType:   configuration.ModelProviderTypeAnthropic,
			ProviderConfig: json.RawMessage(`{"apiKey":"sk-test"}`),
		})
		if err != nil {
			return struct{}{}, err
		}
		profile, err := configuration.NewModelProfileQueries(db).CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
			Name:          "chat",
			ProviderID:    provider.ID,
			ProfileConfig: json.RawMessage(`{"model":"claude-sonnet-5","maxTokens":4096}`),
		})
		if err != nil {
			return struct{}{}, err
		}
		modelProfileID = profile.ID
		set, err := configuration.NewModelSetQueries(db).CreateModelSet(ctx, &configuration.ModelSetCreateParams{
			Name:                  "default",
			DefaultModelProfileID: profile.ID,
		})
		if err != nil {
			return struct{}{}, err
		}
		mesh, err := configuration.NewMeshQueries(db).CreateMesh(ctx, &configuration.MeshCreateParams{
			Name:       "support mesh",
			ModelSetID: set.ID,
		})
		if err != nil {
			return struct{}{}, err
		}
		meshID = mesh.ID

		written, err := configuration.NewMemoryStoreQueries(db).CreateMemoryStore(ctx, store)
		if err != nil {
			return struct{}{}, err
		}
		storeID = written.ID

		_, err = configuration.NewMeshQueries(db).UpdateMesh(ctx, meshID,
			&configuration.MeshUpdateParams{MemoryStoreID: optional.Of(storeID)})
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return recorded{db: db, svc: svc, meshID: meshID, storeID: storeID, modelProfileID: modelProfileID}
}

// record writes one turn through the recorder, in a transaction of its own.
func (r recorded) record(t *testing.T, turn conversation.Turn) {
	t.Helper()
	turn.MeshID = r.meshID.ExternalRepresentation()
	if _, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, r.svc.Recorder().RecordTurn(ctx, turn)
	}); err != nil {
		t.Fatalf("RecordTurn: %v", err)
	}
}

// documents returns the documents of the store, oldest first.
func (r recorded) documents(t *testing.T) []mnemonic.Document {
	t.Helper()
	results, err := r.svc.Engine().Documents(t.Context(), mnemonic.Partition(r.storeID.ExternalRepresentation()), mnemonic.DocumentSearch{
		Parameters: page.Parameters[mnemonic.DocumentSort]{
			Limit: 100,
			Sort:  mnemonic.DocumentByIngest,
			Order: page.Ascending,
		},
	})
	if err != nil {
		t.Fatalf("Documents: %v", err)
	}
	return results.Records
}

func TestRecordTurnWritesTheConversation(t *testing.T) {
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                "support",
		IngestConversations: true,
		UserNameTagKey:      optional.Of("user"),
	})

	at := time.Now().UTC().Truncate(time.Second)
	r.record(t, conversation.Turn{
		ConversationID: "rcnv_one",
		ExternalID:     "request:crq_1",
		Role:           conversation.SpeakerRoleUser,
		Tags: []*conversation.Tag{
			{Name: "user", Value: "Ada"},
			{Name: "tenant", Value: "acme"},
			{Name: "team", Value: "platform"},
			{Name: "team", Value: "ui"},
		},
		Content:  serializable.NewMap(serializable.ObjectProperty{Key: "question", Value: serializable.VString("where is my order")}),
		At:       at,
		Sequence: 1,
	})
	r.record(t, conversation.Turn{
		ConversationID: "rcnv_one",
		ExternalID:     "output:rout_1",
		Role:           conversation.SpeakerRoleAgent,
		Tags:           []*conversation.Tag{{Name: "tenant", Value: "acme"}},
		Content:        serializable.NewMap(serializable.ObjectProperty{Key: "answer", Value: serializable.VString("it shipped")}),
		At:             at.Add(time.Second),
		Sequence:       2,
	})

	docs := r.documents(t)
	if len(docs) != 2 {
		t.Fatalf("%d documents, want 2", len(docs))
	}

	user, agent := docs[0], docs[1]
	if user.Conversation != "rcnv_one" || agent.Conversation != "rcnv_one" {
		t.Errorf("conversations = %q and %q, want both to be the conversation of the turns",
			user.Conversation, agent.Conversation)
	}
	if user.ExternalID != "request:crq_1" {
		t.Errorf("external id = %q, want the one the turn named", user.ExternalID)
	}
	if user.Sequence != 1 || agent.Sequence != 2 {
		t.Errorf("sequences = %d and %d, want the order the turns were said in", user.Sequence, agent.Sequence)
	}
	if !user.Time.Equal(at) {
		t.Errorf("time = %v, want %v", user.Time, at)
	}

	// Every tag of the turn reaches the document, and a key that holds two
	// values keeps both. The store returns them in an order of its own, so they
	// are compared as a set.
	wantTags := []mnemonic.Tag{
		{Key: "team", Value: "platform"},
		{Key: "team", Value: "ui"},
		{Key: "tenant", Value: "acme"},
		{Key: "user", Value: "Ada"},
	}
	got := append([]mnemonic.Tag(nil), user.Tags...)
	slices.SortFunc(got, func(a, b mnemonic.Tag) int {
		if a.Key != b.Key {
			return strings.Compare(a.Key, b.Key)
		}
		return strings.Compare(a.Value, b.Value)
	})
	if !slices.Equal(got, wantTags) {
		t.Errorf("tags = %+v, want %+v", got, wantTags)
	}

	if user.Speaker == nil || user.Speaker.Role != mnemonic.SpeakerExternal {
		t.Fatalf("the speaker of the request is %+v, want an external one", user.Speaker)
	}
	if user.Speaker.Name != "Ada" {
		t.Errorf("the name of the participant is %q, want the value of the tag the store names", user.Speaker.Name)
	}
	if agent.Speaker == nil || agent.Speaker.Role != mnemonic.SpeakerAgent {
		t.Fatalf("the speaker of the response is %+v, want the agent", agent.Speaker)
	}
	if agent.Speaker.Name != "" {
		t.Errorf("the agent is named %q, want no name: its role is what marks its turns",
			agent.Speaker.Name)
	}

	// The content is kept as JSON, so nothing of the turn is guessed at.
	chunks, err := r.svc.Engine().DocumentChunks(t.Context(), mnemonic.Partition(r.storeID.ExternalRepresentation()), user.ID, mnemonic.ChunkSearch{Limit: 10})
	if err != nil {
		t.Fatalf("DocumentChunks: %v", err)
	}
	if len(chunks.Records) == 0 {
		t.Fatal("the document holds no chunk")
	}
	if got := chunks.Records[0].Text; got == "" || got[0] != '{' {
		t.Errorf("chunk text = %q, want the JSON of the turn", got)
	}
}

func TestRecordTurnIsWrittenOneTime(t *testing.T) {
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{Name: "support", IngestConversations: true})

	turn := conversation.Turn{
		ConversationID: "rcnv_one",
		ExternalID:     "output:rout_1",
		Role:           conversation.SpeakerRoleAgent,
		Content:        serializable.NewMap(),
		At:             time.Now(),
		Sequence:       1,
	}
	r.record(t, turn)
	r.record(t, turn)

	if docs := r.documents(t); len(docs) != 1 {
		t.Errorf("%d documents, want one: a turn recorded twice is kept one time", len(docs))
	}
}

func TestRecordTurnSkipsAStoreThatDoesNotIngest(t *testing.T) {
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{Name: "facts only", IngestConversations: false})

	r.record(t, conversation.Turn{
		ConversationID: "rcnv_one",
		ExternalID:     "output:rout_1",
		Role:           conversation.SpeakerRoleAgent,
		Content:        serializable.NewMap(),
		At:             time.Now(),
		Sequence:       1,
	})

	if docs := r.documents(t); len(docs) != 0 {
		t.Errorf("%d documents, want none: the store does not ingest conversations", len(docs))
	}
}

func TestRecordTurnWithNoMemoryAttachedWritesNothing(t *testing.T) {
	ctx := t.Context()
	db := setupConfigDB(t)
	svc := setupService(t, db)

	// A mesh with no memory attached, which is what most meshes are.
	var meshID configuration.MeshID
	_, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		profile, err := seedModelProfileFor(ctx, db)
		if err != nil {
			return struct{}{}, err
		}
		set, err := configuration.NewModelSetQueries(db).CreateModelSet(ctx, &configuration.ModelSetCreateParams{
			Name:                  "default",
			DefaultModelProfileID: profile,
		})
		if err != nil {
			return struct{}{}, err
		}
		mesh, err := configuration.NewMeshQueries(db).CreateMesh(ctx, &configuration.MeshCreateParams{
			Name:       "plain",
			ModelSetID: set.ID,
		})
		meshID = mesh.ID
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, svc.Recorder().RecordTurn(ctx, conversation.Turn{
			ConversationID: "rcnv_one",
			MeshID:         meshID.ExternalRepresentation(),
			ExternalID:     "output:rout_1",
			Role:           conversation.SpeakerRoleAgent,
			Content:        serializable.NewMap(),
			At:             time.Now(),
			Sequence:       1,
		})
	}); err != nil {
		t.Fatalf("RecordTurn: %v", err)
	}
}

func seedModelProfileFor(ctx context.Context, db *tx.DB) (configuration.ModelProfileID, error) {
	var none configuration.ModelProfileID
	provider, err := configuration.NewModelProviderQueries(db).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
		Name:           "anthropic",
		ProviderType:   configuration.ModelProviderTypeAnthropic,
		ProviderConfig: json.RawMessage(`{"apiKey":"sk-test"}`),
	})
	if err != nil {
		return none, err
	}
	profile, err := configuration.NewModelProfileQueries(db).CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
		Name:          "chat",
		ProviderID:    provider.ID,
		ProfileConfig: json.RawMessage(`{"model":"claude-sonnet-5","maxTokens":4096}`),
	})
	if err != nil {
		return none, err
	}
	return profile.ID, nil
}
