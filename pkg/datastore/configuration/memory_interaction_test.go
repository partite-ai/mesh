package configuration_test

import (
	"context"
	"database/sql"
	"errors"
	"github.com/partite-ai/mesh/pkg/memory"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/optional"
)

// fullProfile is a profile that exercises every interaction a profile holds.
func fullProfile() *configuration.MemoryInteractionProfileCreateParams {
	return &configuration.MemoryInteractionProfileCreateParams{
		Name:                "support agent",
		ConversationHistory: &memory.ConversationHistoryInjection{TokenBudget: 4000},
		ContextInjections: []memory.ContextInjection{
			{
				Name:        "what this tenant said",
				TokenBudget: 2000,
				RecordTypes: []memory.RecordType{memory.RecordTypeObservation},
				Selection: memory.Selection{
					Kind: memory.SelectionKindTags,
					Tags: []memory.SelectionTag{{
						Source:        memory.TagSourceKindRequestTag,
						TagKey:        "audience",
						RequestTagKey: "tenant",
					}},
				},
				Query: memory.QuerySource{Kind: memory.QuerySourceKindDerived},
			},
		},
		QueryTools: []memory.QueryTool{
			{
				ToolName:    "search_memory",
				Description: "Search what is known.",
				RecordTypes: []memory.RecordType{
					memory.RecordTypeFact,
					memory.RecordTypeObservation,
				},
				Selection: memory.Selection{Kind: memory.SelectionKindAll},
				EffortLevels: []memory.QueryEffortLevel{
					{Level: "quick", TokenBudget: 500},
					{Level: "deep", TokenBudget: 4000},
				},
			},
		},
		WriteTools: []memory.WriteTool{
			{
				ToolName:    "remember",
				Description: "Write something worth keeping.",
				TagMappings: []memory.TagMapping{
					{Kind: memory.TagMappingKindAllFromRequest},
					{Kind: memory.TagMappingKindFixed, TagKey: "source", TagValue: "agent"},
				},
			},
		},
		AllowExpansion: true,
	}
}

func TestMemoryInteractionProfileRoundTrip(t *testing.T) {
	ctx := context.Background()
	txDB := setup(t)
	q := configuration.NewMemoryInteractionProfileQueries(txDB)

	written, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return q.CreateMemoryInteractionProfile(ctx, fullProfile())
	})
	if err != nil {
		t.Fatalf("CreateMemoryInteractionProfile: %v", err)
	}

	held, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return q.GetMemoryInteractionProfile(ctx, written.ID)
	})
	if err != nil {
		t.Fatalf("GetMemoryInteractionProfile: %v", err)
	}

	if held.ConversationHistory == nil || held.ConversationHistory.TokenBudget != 4000 {
		t.Errorf("conversation history = %+v, want a budget of 4000", held.ConversationHistory)
	}
	if len(held.ContextInjections) != 1 {
		t.Fatalf("%d context injections, want 1", len(held.ContextInjections))
	}
	if got := held.ContextInjections[0].Selection; got.Kind != memory.SelectionKindTags ||
		len(got.Tags) != 1 || got.Tags[0].Source != memory.TagSourceKindRequestTag ||
		got.Tags[0].TagKey != "audience" || got.Tags[0].From() != "tenant" {
		t.Errorf("selection = %+v, want the request tag tenant read into the store tag audience", got)
	}
	if got := held.ContextInjections[0].Query.Kind; got != memory.QuerySourceKindDerived {
		t.Errorf("query kind = %v, want derived", got)
	}
	if len(held.QueryTools) != 1 || len(held.QueryTools[0].EffortLevels) != 2 {
		t.Fatalf("query tools = %+v, want one with two effort levels", held.QueryTools)
	}
	if held.QueryTools[0].EffortLevels[0].Level != "quick" {
		t.Errorf("the first effort level is %q, want the order it was written in",
			held.QueryTools[0].EffortLevels[0].Level)
	}
	if len(held.WriteTools) != 1 || len(held.WriteTools[0].TagMappings) != 2 {
		t.Fatalf("write tools = %+v, want one with two tag mappings", held.WriteTools)
	}
	if !held.AllowExpansion {
		t.Error("AllowExpansion is not set, want it kept")
	}

	// An update replaces a whole list, so a profile that drops its write tools
	// comes back with none.
	updated, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return q.UpdateMemoryInteractionProfile(ctx, written.ID, &configuration.MemoryInteractionProfileUpdateParams{
			WriteTools:          optional.Of([]memory.WriteTool{}),
			ConversationHistory: optional.Of[*memory.ConversationHistoryInjection](nil),
		})
	})
	if err != nil {
		t.Fatalf("UpdateMemoryInteractionProfile: %v", err)
	}
	if len(updated.WriteTools) != 0 {
		t.Errorf("%d write tools after the update, want none", len(updated.WriteTools))
	}
	if updated.ConversationHistory != nil {
		t.Errorf("conversation history = %+v after the update, want none", updated.ConversationHistory)
	}
	if len(updated.QueryTools) != 1 {
		t.Errorf("%d query tools after the update, want the one it was not asked to change", len(updated.QueryTools))
	}
}

func TestAMeshHoldsOneMemoryStore(t *testing.T) {
	ctx := context.Background()
	txDB := setup(t)

	meshes := configuration.NewMeshQueries(txDB)
	stores := configuration.NewMemoryStoreQueries(txDB)
	modelSets := configuration.NewModelSetQueries(txDB)
	profile := seedEmbeddingProfile(ctx, t, txDB)

	var meshID configuration.MeshID
	var firstID, secondID configuration.MemoryStoreID
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		modelProfile, err := seedModelProfileIn(ctx, txDB)
		if err != nil {
			return struct{}{}, err
		}
		set, err := modelSets.CreateModelSet(ctx, &configuration.ModelSetCreateParams{
			Name:                  "default",
			DefaultModelProfileID: modelProfile,
		})
		if err != nil {
			return struct{}{}, err
		}
		mesh, err := meshes.CreateMesh(ctx, &configuration.MeshCreateParams{
			Name:       "support",
			ModelSetID: set.ID,
		})
		if err != nil {
			return struct{}{}, err
		}
		meshID = mesh.ID
		for _, held := range []struct {
			name string
			into *configuration.MemoryStoreID
		}{{"support memory", &firstID}, {"product memory", &secondID}} {
			store, err := stores.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{
				Name:               held.name,
				EmbeddingProfileID: optional.Of(profile.ID),
			})
			if err != nil {
				return struct{}{}, err
			}
			*held.into = store.ID
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// A mesh starts with no memory.
	if _, err := memoryStoreOfMesh(ctx, t, txDB, meshID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the memory store of a new mesh = %v, want no rows", err)
	}

	// Attaching one store, and then a second, leaves the mesh with the second.
	for _, storeID := range []configuration.MemoryStoreID{firstID, secondID} {
		if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
			_, err := meshes.UpdateMesh(ctx, meshID,
				&configuration.MeshUpdateParams{MemoryStoreID: optional.Of(storeID)})
			return struct{}{}, err
		}); err != nil {
			t.Fatalf("UpdateMesh: %v", err)
		}
	}
	held, err := memoryStoreOfMesh(ctx, t, txDB, meshID)
	if err != nil {
		t.Fatalf("GetMemoryStoreForMesh: %v", err)
	}
	if held.ID != secondID {
		t.Errorf("the mesh holds %s, want the store attached last", held.Name)
	}

	// Removing the store leaves the mesh standing with no memory.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := stores.DeleteMemoryStore(ctx, secondID)
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("DeleteMemoryStore: %v", err)
	}
	if _, err := memoryStoreOfMesh(ctx, t, txDB, meshID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the memory store after the store was removed = %v, want no rows", err)
	}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.Mesh, error) {
		return meshes.GetMesh(ctx, meshID)
	}); err != nil {
		t.Errorf("the mesh was removed with its store: %v", err)
	}

	// Clearing the attachment leaves the store standing.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := meshes.UpdateMesh(ctx, meshID,
			&configuration.MeshUpdateParams{MemoryStoreID: optional.Of(firstID)})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("UpdateMesh: %v", err)
	}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := meshes.UpdateMesh(ctx, meshID, &configuration.MeshUpdateParams{
			MemoryStoreID: optional.Nil[configuration.MemoryStoreID](),
		})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("UpdateMesh: %v", err)
	}
	if _, err := memoryStoreOfMesh(ctx, t, txDB, meshID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the memory store after it was cleared = %v, want no rows", err)
	}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return stores.GetMemoryStore(ctx, firstID)
	}); err != nil {
		t.Errorf("the store was removed with the attachment: %v", err)
	}
}

// memoryStoreOfMesh reads the store one mesh holds.
func memoryStoreOfMesh(ctx context.Context, t *testing.T, txDB *tx.DB, meshID configuration.MeshID) (*configuration.MemoryStore, error) {
	t.Helper()
	return tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return configuration.NewMemoryStoreQueries(txDB).GetMemoryStoreForMesh(ctx, meshID)
	})
}

func TestCheckMemoryInteractionProfile(t *testing.T) {
	valid := func() *configuration.MemoryInteractionProfile {
		p := fullProfile()
		return &configuration.MemoryInteractionProfile{
			Name:                p.Name,
			ConversationHistory: p.ConversationHistory,
			ContextInjections:   p.ContextInjections,
			QueryTools:          p.QueryTools,
			WriteTools:          p.WriteTools,
			AllowExpansion:      p.AllowExpansion,
		}
	}

	if err := configuration.CheckMemoryInteractionProfile(valid()); err != nil {
		t.Fatalf("a whole profile was refused: %v", err)
	}

	cases := []struct {
		name   string
		break_ func(p *configuration.MemoryInteractionProfile)
		want   string
	}{
		{
			name:   "two tools of one name",
			break_: func(p *configuration.MemoryInteractionProfile) { p.WriteTools[0].ToolName = "search_memory" },
			want:   "two memory tools named",
		},
		{
			name: "a query tool with a budget and levels",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.QueryTools[0].TokenBudget = 100
			},
			want: "want one of the two",
		},
		{
			name: "a query tool with neither",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.QueryTools[0].EffortLevels = nil
			},
			want: "want one of the two",
		},
		{
			name: "two effort levels of one name",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.QueryTools[0].EffortLevels[1].Level = "quick"
			},
			want: "two effort levels named",
		},
		{
			name: "a request match with a value",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.ContextInjections[0].Selection.Tags[0].TagValue = "acme"
			},
			want: "which the request supplies",
		},
		{
			name: "a fixed tag with no value",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.ContextInjections[0].Selection = memory.Selection{
					Kind: memory.SelectionKindTags,
					Tags: []memory.SelectionTag{{
						Source: memory.TagSourceKindFixed,
						TagKey: "tenant",
					}},
				}
			},
			want: "with no tag value",
		},
		{
			name: "a fixed tag that reads the request",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.ContextInjections[0].Selection = memory.Selection{
					Kind: memory.SelectionKindTags,
					Tags: []memory.SelectionTag{{
						Source:        memory.TagSourceKindFixed,
						TagKey:        "tenant",
						TagValue:      "acme",
						RequestTagKey: "account",
					}},
				}
			},
			want: "which only a request tag source reads",
		},
		{
			name: "a tag selection with no tags",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.ContextInjections[0].Selection = memory.Selection{
					Kind: memory.SelectionKindTags,
				}
			},
			want: "a tag selection with no tags",
		},
		{
			name: "a fixed query with no text",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.ContextInjections[0].Query = memory.QuerySource{
					Kind: memory.QuerySourceKindFixed,
				}
			},
			want: "a fixed query with no text",
		},
		{
			name: "an injection with no record type",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.ContextInjections[0].RecordTypes = nil
			},
			want: "no record types",
		},
		{
			name: "expansion with nothing to expand",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.ContextInjections = nil
				p.QueryTools = nil
			},
			want: "nothing to expand",
		},
		{
			name: "a mapping of named keys with no key",
			break_: func(p *configuration.MemoryInteractionProfile) {
				p.WriteTools[0].TagMappings = []memory.TagMapping{
					{Kind: memory.TagMappingKindKeysFromRequest},
				}
			},
			want: "names no key",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			p := valid()
			tt.break_(p)
			err := configuration.CheckMemoryInteractionProfile(p)
			if err == nil {
				t.Fatalf("the profile was accepted, want %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to hold %q", err, tt.want)
			}
		})
	}
}
