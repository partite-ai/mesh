package configuration_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/optional"
)

// seedEmbeddingProfile writes a provider and one embedding profile under it,
// and returns the profile.
func seedEmbeddingProfile(ctx context.Context, t *testing.T, txDB *tx.DB) *configuration.EmbeddingProfile {
	t.Helper()
	providers := configuration.NewModelProviderQueries(txDB)
	profiles := configuration.NewEmbeddingProfileQueries(txDB)

	profile, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		provider, err := providers.CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           "openai",
			ProviderType:   configuration.ModelProviderTypeOpenAI,
			ProviderConfig: json.RawMessage(`{"apiKey":"sk-test"}`),
		})
		if err != nil {
			return nil, err
		}
		return profiles.CreateEmbeddingProfile(ctx, &configuration.EmbeddingProfileCreateParams{
			Name:          "small",
			ProviderID:    provider.ID,
			ProfileConfig: json.RawMessage(`{"model":"text-embedding-3-small","dimensions":512,"sendDimensions":true}`),
			Dimensions:    512,
		})
	})
	if err != nil {
		t.Fatalf("seed embedding profile: %v", err)
	}
	return profile
}

func TestEmbeddingProfileRoundTrip(t *testing.T) {
	ctx := context.Background()
	txDB := setup(t)
	profile := seedEmbeddingProfile(ctx, t, txDB)

	if profile.Dimensions != 512 {
		t.Errorf("Dimensions = %d, want 512", profile.Dimensions)
	}
	if profile.ProviderType != configuration.ModelProviderTypeOpenAI {
		t.Errorf("ProviderType = %v, want OpenAI", profile.ProviderType)
	}
	if profile.ProviderName != "openai" {
		t.Errorf("ProviderName = %q, want openai", profile.ProviderName)
	}
	// The provider configuration comes back with the profile, because building
	// an embedder needs the credentials of the provider.
	if len(profile.ProviderConfig) == 0 {
		t.Error("ProviderConfig is empty, want the configuration of the provider")
	}

	q := configuration.NewEmbeddingProfileQueries(txDB)
	summaries, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (common.PagedRowSet[configuration.EmbeddingProfileSummary, string], error) {
		return q.FindAllEmbeddingProfileSummaries(ctx, &common.OrderByPageSearchParameters[string, configuration.EmbeddingProfileSortColumn]{
			OrderBy: optional.Of(configuration.EmbeddingProfileSortColumnName),
		})
	})
	if err != nil {
		t.Fatalf("FindAllEmbeddingProfileSummaries: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("%d summaries, want 1", len(summaries))
	}
	if got := summaries[0].Row.Dimensions; got != 512 {
		t.Errorf("summary Dimensions = %d, want 512", got)
	}
}

// The planning intervals are written on a create and on an update, and an
// update that names one leaves the other as it was.
func TestTheIntervalsOfAMemoryStoreAreWritten(t *testing.T) {
	ctx := context.Background()
	txDB := setup(t)
	stores := configuration.NewMemoryStoreQueries(txDB)

	store, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return stores.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{
			Name:                       "support",
			ExtractIntervalSeconds:     300,
			ConsolidateIntervalSeconds: 28800,
		})
	})
	if err != nil {
		t.Fatalf("CreateMemoryStore: %v", err)
	}
	if store.ExtractIntervalSeconds != 300 || store.ConsolidateIntervalSeconds != 28800 {
		t.Fatalf("intervals = %d/%d, want the 300/28800 the store was written with",
			store.ExtractIntervalSeconds, store.ConsolidateIntervalSeconds)
	}

	updated, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return stores.UpdateMemoryStore(ctx, store.ID, &configuration.MemoryStoreUpdateParams{
			ConsolidateIntervalSeconds: optional.Of(3600),
		})
	})
	if err != nil {
		t.Fatalf("UpdateMemoryStore: %v", err)
	}
	if updated.ConsolidateIntervalSeconds != 3600 {
		t.Errorf("ConsolidateIntervalSeconds = %d, want the 3600 the update asked for",
			updated.ConsolidateIntervalSeconds)
	}
	if updated.ExtractIntervalSeconds != 300 {
		t.Errorf("ExtractIntervalSeconds = %d, want the 300 the update left alone",
			updated.ExtractIntervalSeconds)
	}

	read, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return stores.GetMemoryStore(ctx, store.ID)
	})
	if err != nil {
		t.Fatalf("GetMemoryStore: %v", err)
	}
	if read.ConsolidateIntervalSeconds != 3600 {
		t.Errorf("the store reads back with %d, want the 3600 that was written",
			read.ConsolidateIntervalSeconds)
	}
}

func TestMemoryStoreAndScopeRoundTrip(t *testing.T) {
	ctx := context.Background()
	txDB := setup(t)
	profile := seedEmbeddingProfile(ctx, t, txDB)

	stores := configuration.NewMemoryStoreQueries(txDB)
	scopes := configuration.NewMemoryStoreScopeQueries(txDB)

	store, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return stores.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{
			Description:               optional.Of("what support learns"),
			IngestConversations:       true,
			IndexConversationMessages: true,
			EmbeddingProfileID:        optional.Of(profile.ID),
			UserNameTagKey:            optional.Of("user"),
		})
	})
	if err != nil {
		t.Fatalf("CreateMemoryStore: %v", err)
	}
	if !store.IngestConversations || !store.IndexConversationMessages {
		t.Errorf("store flags = %v/%v, want both set", store.IngestConversations, store.IndexConversationMessages)
	}
	if !store.EmbeddingProfileID.HasValue() || store.EmbeddingProfileID.Value() != profile.ID {
		t.Errorf("EmbeddingProfileID = %v, want %v", store.EmbeddingProfileID, profile.ID)
	}
	if !store.UserNameTagKey.HasValue() || store.UserNameTagKey.Value() != "user" {
		t.Errorf("UserNameTagKey = %v, want the key the store was written with", store.UserNameTagKey)
	}

	// The key is optional, so a store without one has no speaker.
	plain, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStore, error) {
		return stores.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{Name: "scratch"})
	})
	if err != nil {
		t.Fatalf("CreateMemoryStore without a user name tag key: %v", err)
	}
	if plain.UserNameTagKey.HasValue() {
		t.Errorf("UserNameTagKey = %v, want none for a store that named none", plain.UserNameTagKey)
	}

	written, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) ([]*configuration.MemoryStoreScope, error) {
		unsliced, err := scopes.CreateMemoryStoreScope(ctx, &configuration.MemoryStoreScopeCreateParams{
			MemoryStoreID:     store.ID,
			Kind:              configuration.MemoryStoreScopeKindUnsliced,
			Key:               "scope",
			Value:             "all",
			ExtractionEnabled: true,
			ExtractionPrompt:  optional.Of("Attend to the preferences of the participant."),
		})
		if err != nil {
			return nil, err
		}
		sliced, err := scopes.CreateMemoryStoreScope(ctx, &configuration.MemoryStoreScopeCreateParams{
			MemoryStoreID: store.ID,
			Kind:          configuration.MemoryStoreScopeKindSliced,
			Key:           "team",
			Match:         "team",
		})
		if err != nil {
			return nil, err
		}
		return []*configuration.MemoryStoreScope{unsliced, sliced}, nil
	})
	if err != nil {
		t.Fatalf("CreateMemoryStoreScope: %v", err)
	}
	if len(written) != 2 {
		t.Fatalf("%d scopes written, want 2", len(written))
	}

	// Two scopes of one store may share a key: what they apply differs by the
	// value, and a store that slices one key two ways holds two scopes of it.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.MemoryStoreScope, error) {
		return scopes.CreateMemoryStoreScope(ctx, &configuration.MemoryStoreScopeCreateParams{
			MemoryStoreID: store.ID,
			Kind:          configuration.MemoryStoreScopeKindUnsliced,
			Key:           "scope",
			Value:         "recent",
		})
	}); err != nil {
		t.Errorf("a second scope of one key was refused: %v", err)
	}

	held, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) ([]*configuration.MemoryStoreScope, error) {
		return scopes.FindMemoryStoreScopes(ctx, store.ID)
	})
	if err != nil {
		t.Fatalf("FindMemoryStoreScopes: %v", err)
	}
	if len(held) != 3 {
		t.Fatalf("%d scopes, want 3", len(held))
	}
	if held[0].Key != "scope" || held[1].Key != "scope" || held[2].Key != "team" {
		t.Errorf("scope keys = %q, %q, %q, want them ordered by key",
			held[0].Key, held[1].Key, held[2].Key)
	}
	if !held[0].ExtractionEnabled || held[0].ConsolidationEnabled {
		t.Errorf("extraction/consolidation = %v/%v, want only extraction on",
			held[0].ExtractionEnabled, held[0].ConsolidationEnabled)
	}

	// Removing a store takes its scopes with it.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := stores.DeleteMemoryStore(ctx, store.ID)
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("DeleteMemoryStore: %v", err)
	}
	left, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) ([]*configuration.MemoryStoreScope, error) {
		return scopes.FindMemoryStoreScopes(ctx, store.ID)
	})
	if err != nil {
		t.Fatalf("FindMemoryStoreScopes after delete: %v", err)
	}
	if len(left) != 0 {
		t.Errorf("%d scopes remain, want none", len(left))
	}
}

// seedModelProfileIn writes a provider and one model profile under it inside
// the transaction of the caller, and returns the identity of the profile.
func seedModelProfileIn(ctx context.Context, txDB *tx.DB) (configuration.ModelProfileID, error) {
	provider, err := configuration.NewModelProviderQueries(txDB).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
		Name:           "anthropic",
		ProviderType:   configuration.ModelProviderTypeAnthropic,
		ProviderConfig: json.RawMessage(`{"apiKey":"sk-test"}`),
	})
	if err != nil {
		var none configuration.ModelProfileID
		return none, err
	}
	profile, err := configuration.NewModelProfileQueries(txDB).CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
		Name:          "chat",
		ProviderID:    provider.ID,
		ProfileConfig: json.RawMessage(`{"model":"claude-sonnet-5","maxTokens":4096}`),
	})
	if err != nil {
		var none configuration.ModelProfileID
		return none, err
	}
	return profile.ID, nil
}
