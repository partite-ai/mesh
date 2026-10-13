package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/optional"
)

type MemoryConfiguration struct {
	db          *tx.DB
	credentials credential.Service

	profiles  configuration.MemoryInteractionProfileQueries
	stores    configuration.MemoryStoreQueries
	scopes    configuration.MemoryStoreScopeQueries
	meshes    configuration.MeshQueries
	models    configuration.ModelProfileQueries
	embedders configuration.EmbeddingProfileQueries
}

var _ memory.Configuration = (*MemoryConfiguration)(nil)

func NewMemoryConfiguration(db *tx.DB, credentials credential.Service) *MemoryConfiguration {
	return &MemoryConfiguration{
		db:          db,
		credentials: credentials,
		profiles:    configuration.NewMemoryInteractionProfileQueries(db),
		stores:      configuration.NewMemoryStoreQueries(db),
		scopes:      configuration.NewMemoryStoreScopeQueries(db),
		meshes:      configuration.NewMeshQueries(db),
		models:      configuration.NewModelProfileQueries(db),
		embedders:   configuration.NewEmbeddingProfileQueries(db),
	}
}

func read[T any](ctx context.Context, c *MemoryConfiguration, fn func(ctx context.Context) (T, error)) (T, error) {
	return tx.DoTx(ctx, c.db, &tx.Opts{ReadOnly: true}, fn)
}

// parseID reads the identity that the memory engine was given. The engine
// keeps identities as the text the application gave it, so this is where that
// text becomes a row identity again.
func parseID[T any](id string) (common.EntityID[T], error) {
	held, err := common.ParseID[T](id)
	if err != nil {
		return 0, fmt.Errorf("%q is not an id of this deployment: %w", id, err)
	}
	return held, nil
}

func (c *MemoryConfiguration) Store(ctx context.Context, id memory.StoreID) (*memory.Store, error) {
	held, err := parseID[configuration.MemoryStore](string(id))
	if err != nil {
		return nil, err
	}
	return read(ctx, c, func(ctx context.Context) (*memory.Store, error) {
		row, err := c.stores.GetMemoryStore(ctx, held)
		if err != nil {
			return nil, err
		}
		return storeOf(row), nil
	})
}

// memoryStorePage is how many stores one page of the list reads.
const memoryStorePage = 100

// Stores reads every memory store, a page at a time. The query sorts by the
// column it is given and builds no SQL without one, so the list names its
// order.
func (c *MemoryConfiguration) Stores(ctx context.Context) ([]*memory.Store, error) {
	return read(ctx, c, func(ctx context.Context) ([]*memory.Store, error) {
		var out []*memory.Store
		var cursor optional.Optional[string]
		for {
			page, err := c.stores.FindAllMemoryStores(ctx, &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
				Limit:   optional.Of(memoryStorePage),
				Order:   common.OrderAsc,
				OrderBy: optional.Of(configuration.SortColumnName),
				Cursor:  cursor,
			})
			if err != nil {
				return nil, err
			}
			for _, row := range page {
				out = append(out, storeOf(&row.Row))
			}
			last, ok := page.EndCursor()
			if !ok {
				return out, nil
			}
			cursor = optional.Of(last)
		}
	})
}

func (c *MemoryConfiguration) StoreForMesh(ctx context.Context, meshID string) (*memory.Store, error) {
	held, err := parseID[configuration.Mesh](string(meshID))
	if err != nil {
		return nil, err
	}
	return read(ctx, c, func(ctx context.Context) (*memory.Store, error) {
		row, err := c.stores.GetMemoryStoreForMesh(ctx, held)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return storeOf(row), nil
	})
}

func (c *MemoryConfiguration) InteractionProfile(ctx context.Context, id memory.InteractionProfileID) (*memory.InteractionProfile, error) {
	held, err := parseID[configuration.MemoryInteractionProfile](string(id))
	if err != nil {
		return nil, err
	}
	return read(ctx, c, func(ctx context.Context) (*memory.InteractionProfile, error) {
		row, err := c.profiles.GetMemoryInteractionProfile(ctx, held)
		if err != nil {
			return nil, err
		}
		return profileOf(row), nil
	})
}

func (c *MemoryConfiguration) Scope(ctx context.Context, id memory.ScopeID) (*memory.Scope, error) {
	held, err := parseID[configuration.MemoryStoreScope](string(id))
	if err != nil {
		return nil, err
	}
	return read(ctx, c, func(ctx context.Context) (*memory.Scope, error) {
		row, err := c.scopes.GetMemoryStoreScope(ctx, held)
		if err != nil {
			return nil, err
		}
		return scopeOf(row), nil
	})
}

func (c *MemoryConfiguration) Scopes(ctx context.Context, id memory.StoreID) ([]*memory.Scope, error) {
	held, err := parseID[configuration.MemoryStore](string(id))
	if err != nil {
		return nil, err
	}
	return read(ctx, c, func(ctx context.Context) ([]*memory.Scope, error) {
		rows, err := c.scopes.FindMemoryStoreScopes(ctx, held)
		if err != nil {
			return nil, err
		}
		out := make([]*memory.Scope, len(rows))
		for i, row := range rows {
			out[i] = scopeOf(row)
		}
		return out, nil
	})
}

func (c *MemoryConfiguration) Model(ctx context.Context, id string) (model.Model, error) {
	held, err := parseID[configuration.ModelProfile](string(id))
	if err != nil {
		return nil, err
	}
	profile, err := read(ctx, c, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return c.models.GetModelProfile(ctx, held)
	})
	if err != nil {
		return nil, fmt.Errorf("read model profile %s: %w", id, err)
	}
	return modelFromProfile(ctx, c.credentials, profile)
}

func (c *MemoryConfiguration) Embedder(ctx context.Context, id string) (model.Embedder, error) {
	held, err := parseID[configuration.EmbeddingProfile](string(id))
	if err != nil {
		return nil, err
	}
	profile, err := read(ctx, c, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		return c.embedders.GetEmbeddingProfile(ctx, held)
	})
	if err != nil {
		return nil, fmt.Errorf("read embedding profile %s: %w", id, err)
	}
	return embedderFromProfile(ctx, c.credentials, profile)
}

// storeOf turns one row into the store the engine reads.
func storeOf(row *configuration.MemoryStore) *memory.Store {
	out := &memory.Store{
		ID:                         memory.StoreID(row.ID.ExternalRepresentation()),
		Name:                       row.Name,
		IngestConversations:        row.IngestConversations,
		IndexConversationMessages:  row.IndexConversationMessages,
		UserNameTagKey:             stringOf(row.UserNameTagKey),
		ExtractIntervalSeconds:     row.ExtractIntervalSeconds,
		ConsolidateIntervalSeconds: row.ConsolidateIntervalSeconds,
	}
	if row.EmbeddingProfileID.HasValue() {
		out.EmbeddingProfileID = row.EmbeddingProfileID.Value().ExternalRepresentation()
	}
	return out
}

// scopeOf turns one row into the scope the engine reads.
func scopeOf(row *configuration.MemoryStoreScope) *memory.Scope {
	out := &memory.Scope{
		ID:                   memory.ScopeID(row.ID.ExternalRepresentation()),
		StoreID:              memory.StoreID(row.MemoryStoreID.ExternalRepresentation()),
		Kind:                 memory.ScopeKind(row.Kind),
		Key:                  row.Key,
		Value:                row.Value,
		Match:                row.Match,
		ExtractionEnabled:    row.ExtractionEnabled,
		ExtractionPrompt:     row.ExtractionPrompt.Value(),
		ConsolidationEnabled: row.ConsolidationEnabled,
		ConsolidationPrompt:  row.ConsolidationPrompt.Value(),
	}
	if row.ExtractionModelProfileID.HasValue() {
		out.ExtractionModelProfileID = row.ExtractionModelProfileID.Value().ExternalRepresentation()
	}
	if row.ConsolidationModelProfileID.HasValue() {
		out.ConsolidationModelProfileID = row.ConsolidationModelProfileID.Value().ExternalRepresentation()
	}
	return out
}

// profileOf turns one row into the interaction profile the engine reads.
func profileOf(row *configuration.MemoryInteractionProfile) *memory.InteractionProfile {
	return &memory.InteractionProfile{
		ID:                  memory.InteractionProfileID(row.ID.ExternalRepresentation()),
		Name:                row.Name,
		ConversationHistory: row.ConversationHistory,
		ContextInjections:   row.ContextInjections,
		QueryTools:          row.QueryTools,
		WriteTools:          row.WriteTools,
		AllowExpansion:      row.AllowExpansion,
	}
}

func modelFromProfile(ctx context.Context, credentials credential.Service, profile *configuration.ModelProfile) (model.Model, error) {
	var conf model.ProfileConfig
	if err := json.Unmarshal(profile.ProfileConfig, &conf); err != nil {
		return nil, fmt.Errorf("read profile config: %w", err)
	}
	providerConfig, err := provider.ConfigWithSecrets(ctx, credentials, profile.ProviderID.ExternalRepresentation(), profile.ProviderConfig)
	if err != nil {
		return nil, err
	}
	return provider.NewModel(ctx, profile.ProviderType, providerConfig, &conf)
}

func embedderFromProfile(ctx context.Context, credentials credential.Service, profile *configuration.EmbeddingProfile) (model.Embedder, error) {
	var conf model.EmbeddingProfileConfig
	if err := json.Unmarshal(profile.ProfileConfig, &conf); err != nil {
		return nil, fmt.Errorf("read embedding profile config: %w", err)
	}
	providerConfig, err := provider.ConfigWithSecrets(ctx, credentials, profile.ProviderID.ExternalRepresentation(), profile.ProviderConfig)
	if err != nil {
		return nil, err
	}
	return provider.NewEmbedder(ctx, profile.ProviderType, providerConfig, &conf)
}

// stringOf is what a nullable column holds, and an empty string for null.
func stringOf(v optional.Optional[string]) string {
	if !v.HasValue() {
		return ""
	}
	return v.Value()
}
