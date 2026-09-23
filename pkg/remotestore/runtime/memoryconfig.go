package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/google"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
)

// A MemoryConfiguration reads the configuration of memory from the cloud. It is
// what a mesh that is configured from the cloud uses.
//
// Only the configuration is read here. The documents, the facts and the
// observations of a memory are runtime state, and they stay on the mesh that
// reads them, in the way a conversation does.
type MemoryConfiguration struct {
	rsc remoteStoreClient
}

var _ memory.Configuration = (*MemoryConfiguration)(nil)

// NewMemoryConfiguration returns the configuration of memory as the cloud holds
// it.
func NewMemoryConfiguration(serverURL *url.URL, apiKeyID, apiKeySecret string) *MemoryConfiguration {
	return &MemoryConfiguration{rsc: remoteStoreClient{
		baseURL:      serverURL,
		apiKeyID:     apiKeyID,
		apiKeySecret: apiKeySecret,
	}}
}

func (c *MemoryConfiguration) Store(ctx context.Context, id memory.StoreID) (*memory.Store, error) {
	var info remotestore.MemoryStoreInfo
	if err := c.rsc.Get(ctx, requestInfo{
		Path:   "/memory_stores/" + url.PathEscape(string(id)),
		Target: &info,
	}); err != nil {
		return nil, err
	}
	return memoryStoreOf(&info)
}

func (c *MemoryConfiguration) Stores(ctx context.Context) ([]*memory.Store, error) {
	var info remotestore.MemoryStoresInfo
	if err := c.rsc.Get(ctx, requestInfo{Path: "/memory_stores", Target: &info}); err != nil {
		return nil, err
	}
	return memoryStoresOf(info.Stores)
}

func (c *MemoryConfiguration) StoreForMesh(ctx context.Context, meshID string) (*memory.Store, error) {
	var info remotestore.MeshInfo
	if err := c.rsc.Get(ctx, requestInfo{
		Path:   "/meshes/" + url.PathEscape(string(meshID)),
		Target: &info,
	}); err != nil {
		return nil, err
	}
	if info.MemoryStore == nil {
		return nil, nil
	}
	return memoryStoreOf(info.MemoryStore)
}

func (c *MemoryConfiguration) InteractionProfile(ctx context.Context, id memory.InteractionProfileID) (*memory.InteractionProfile, error) {
	var info remotestore.MemoryInteractionProfileInfo
	if err := c.rsc.Get(ctx, requestInfo{
		Path:   "/memory_interaction_profiles/" + url.PathEscape(string(id)),
		Target: &info,
	}); err != nil {
		return nil, err
	}
	return memoryProfileOf(&info)
}

func (c *MemoryConfiguration) Scope(ctx context.Context, id memory.ScopeID) (*memory.Scope, error) {
	var info remotestore.MemoryScopeInfo
	if err := c.rsc.Get(ctx, requestInfo{
		Path:   "/memory_store_scopes/" + url.PathEscape(string(id)),
		Target: &info,
	}); err != nil {
		return nil, err
	}
	held, err := memoryScopesOf(memory.StoreID(info.MemoryStoreID), []*remotestore.MemoryScopeInfo{&info})
	if err != nil {
		return nil, err
	}
	if len(held) == 0 {
		return nil, fmt.Errorf("the cloud states no scope %s", string(id))
	}
	held[0].ID = id
	return held[0], nil
}

func (c *MemoryConfiguration) Scopes(ctx context.Context, id memory.StoreID) ([]*memory.Scope, error) {
	var info remotestore.MemoryStoreInfo
	if err := c.rsc.Get(ctx, requestInfo{
		Path:   "/memory_stores/" + url.PathEscape(string(id)),
		Target: &info,
	}); err != nil {
		return nil, err
	}
	return memoryScopesOf(id, info.Scopes)
}

func (c *MemoryConfiguration) Model(ctx context.Context, id string) (model.Model, error) {
	var info remotestore.ModelProfileInfo
	if err := c.rsc.Get(ctx, requestInfo{
		Path:   "/model_profiles/" + url.PathEscape(string(id)),
		Target: &info,
	}); err != nil {
		return nil, err
	}
	return modelFor(ctx, info.ProviderType, info.ProviderConfig, info.ProfileConfig)
}

func (c *MemoryConfiguration) Embedder(ctx context.Context, id string) (model.Embedder, error) {
	var info remotestore.EmbeddingProfileInfo
	if err := c.rsc.Get(ctx, requestInfo{
		Path:   "/embedding_profiles/" + url.PathEscape(string(id)),
		Target: &info,
	}); err != nil {
		return nil, err
	}
	providerType, err := providerTypeOf(info.ProviderType)
	if err != nil {
		return nil, err
	}
	switch providerType {
	case configuration.ModelProviderTypeOpenAI:
		var providerConfig openai.ModelProviderConfig
		if err := json.Unmarshal(info.ProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig openai.EmbeddingProfileConfig
		if err := json.Unmarshal(info.ProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal embedding profile config: %w", err)
		}
		return openai.NewEmbedder(&providerConfig, &profileConfig)
	case configuration.ModelProviderTypeGoogleGenAI:
		var providerConfig google.ModelProviderConfig
		if err := json.Unmarshal(info.ProviderConfig, &providerConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal provider config: %w", err)
		}
		var profileConfig google.EmbeddingProfileConfig
		if err := json.Unmarshal(info.ProfileConfig, &profileConfig); err != nil {
			return nil, fmt.Errorf("failed to unmarshal embedding profile config: %w", err)
		}
		return google.NewEmbedder(ctx, &providerConfig, &profileConfig)
	default:
		return nil, fmt.Errorf("model provider type %v serves no embedding model", providerType)
	}
}

// providerTypeOf reads the provider type the cloud stated.
func providerTypeOf(t remotestore.ModelProviderType) (configuration.ModelProviderType, error) {
	held := t.ToModelProviderType()
	if held == 0 {
		return 0, fmt.Errorf("invalid model provider type: %q", t)
	}
	return held, nil
}

// memoryStoresOf turns what the cloud stated into the stores a mesh reads.
func memoryStoresOf(infos []*remotestore.MemoryStoreInfo) ([]*memory.Store, error) {
	out := make([]*memory.Store, 0, len(infos))
	for _, info := range infos {
		held, err := memoryStoreOf(info)
		if err != nil {
			return nil, err
		}
		out = append(out, held)
	}
	return out, nil
}

// memoryStoreOf turns one store the cloud stated into the one the engine reads.
//
// The identities pass through as text. They were made by the cloud, and only
// the cloud can read them as rows, so a mesh keeps them the way it was given
// them.
func memoryStoreOf(info *remotestore.MemoryStoreInfo) (*memory.Store, error) {
	return &memory.Store{
		ID:                         memory.StoreID(info.MemoryStoreID),
		Name:                       info.Name,
		IngestConversations:        info.IngestConversations,
		IndexConversationMessages:  info.IndexConversationMessages,
		EmbeddingProfileID:         info.EmbeddingProfileID,
		UserNameTagKey:             info.UserNameTagKey,
		ExtractIntervalSeconds:     info.ExtractIntervalSeconds,
		ConsolidateIntervalSeconds: info.ConsolidateIntervalSeconds,
	}, nil
}

// memoryScopesOf turns the scopes the cloud stated into the ones a mesh reads.
func memoryScopesOf(storeID memory.StoreID, infos []*remotestore.MemoryScopeInfo) ([]*memory.Scope, error) {
	out := make([]*memory.Scope, 0, len(infos))
	for _, info := range infos {
		kind := memory.ScopeKindSliced
		switch info.Kind {
		case "sliced":
		case "unsliced":
			kind = memory.ScopeKindUnsliced
		default:
			return nil, fmt.Errorf("invalid memory scope kind: %q", info.Kind)
		}
		out = append(out, &memory.Scope{
			ID:                          memory.ScopeID(info.MemoryStoreScopeID),
			StoreID:                     storeID,
			Kind:                        kind,
			Key:                         info.Key,
			Value:                       info.Value,
			Match:                       info.Match,
			ExtractionEnabled:           info.ExtractionEnabled,
			ExtractionPrompt:            info.ExtractionPrompt,
			ExtractionModelProfileID:    info.ExtractionModelProfileID,
			ConsolidationEnabled:        info.ConsolidationEnabled,
			ConsolidationPrompt:         info.ConsolidationPrompt,
			ConsolidationModelProfileID: info.ConsolidationModelProfileID,
		})
	}
	return out, nil
}

// memoryProfileOf turns one memory interaction profile the cloud stated into
// the one a provider reads. What sits under it is held the way the cloud holds
// it, so it passes through unchanged.
func memoryProfileOf(info *remotestore.MemoryInteractionProfileInfo) (*memory.InteractionProfile, error) {
	return &memory.InteractionProfile{
		ID:                  memory.InteractionProfileID(info.MemoryInteractionProfileID),
		Name:                info.Name,
		ConversationHistory: info.ConversationHistory,
		ContextInjections:   info.ContextInjections,
		QueryTools:          info.QueryTools,
		WriteTools:          info.WriteTools,
		AllowExpansion:      info.AllowExpansion,
	}, nil
}
