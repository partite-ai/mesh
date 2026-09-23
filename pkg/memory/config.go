package memory

import (
	"context"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// A Configuration describes the memory a mesh has and the models that serve
// it.
//
// The memory engine reads its configuration through this, so where that
// configuration comes from is not the engine's concern. A mesh that keeps its
// own configuration reads it from the database beside the conversation, and a
// mesh that is configured from the cloud reads it over HTTP. The records of
// memory stay on the mesh either way, as a conversation does.
//
// The models come back built rather than as the rows that describe them,
// because a provider's credentials are part of that description and the two
// sources keep them differently.
//
// An implementation is safe to call from several goroutines at once. It is
// called inside the transaction that writes a conversation turn, and outside
// any transaction on the goroutines that run the work of memory, so a database
// implementation joins a transaction when there is one and opens its own when
// there is not.
type Configuration interface {
	// Store returns one memory store, and an error when there is no such
	// store.
	Store(ctx context.Context, id StoreID) (*Store, error)

	// Stores returns every memory store there is. A process syncs them all when
	// it opens, and there are few of them.
	Stores(ctx context.Context) ([]*Store, error)

	// StoreForMesh returns the memory store attached to one mesh. A mesh
	// without one is not an error, and the result is nil.
	StoreForMesh(ctx context.Context, meshID string) (*Store, error)

	// InteractionProfile returns one memory interaction profile, and an error
	// when there is no such profile.
	InteractionProfile(ctx context.Context, id InteractionProfileID) (*InteractionProfile, error)

	// Scope returns one scope of one store, and an error when there is no such
	// scope.
	Scope(ctx context.Context, id ScopeID) (*Scope, error)

	// Scopes returns one store's scopes, ordered by key.
	Scopes(ctx context.Context, id StoreID) ([]*Scope, error)

	// Model returns the model that a model profile names. Extraction and
	// consolidation run on it.
	Model(ctx context.Context, id string) (model.Model, error)

	// Embedder returns the embedder that an embedding profile names.
	Embedder(ctx context.Context, id string) (model.Embedder, error)
}
