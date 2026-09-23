package memory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/store"
)

// A Service runs the memory engine of this mesh.
//
// Its methods are safe to call from several goroutines at once.
type Service struct {
	engine *mnemonic.Engine

	// worker runs the work the engine queues. Close stops it.
	worker *worker

	// config describes this mesh's memory stores and the models they use.
	config Configuration
}

// New opens the memory engine over a store and starts the loops that run its
// work.
func New(ctx context.Context, store store.Store, conf Configuration,
	extractWorkers, consolidateWorkers, embedWorkers int,
) (*Service, error) {
	if store == nil {
		return nil, errors.New("memory: no store")
	}
	if conf == nil {
		return nil, errors.New("memory: no configuration")
	}
	engine, err := mnemonic.New(store,
		mnemonic.WithModelProvider(&modelProvider{config: conf}),
		mnemonic.WithEmbeddingProvider(&embeddingProvider{config: conf}))
	if err != nil {
		return nil, fmt.Errorf("memory: open the engine: %w", err)
	}

	out := &Service{
		engine: engine,
		config: conf,
		worker: &worker{workers: workers{
			extract:     extractWorkers,
			consolidate: consolidateWorkers,
			embed:       embedWorkers,
		}},
	}
	out.worker.service = out
	out.worker.start(context.WithoutCancel(ctx))
	return out, nil
}

// Close stops the work of the engine and releases its claims. It does not close
// the store: the caller that opened that closes it.
//
// It waits for the work in flight to run to its end.
func (s *Service) Close() error {
	s.worker.close()
	return s.engine.Close(true)
}

// Engine returns the memory engine, which is how the records of a store are
// read and written.
func (s *Service) Engine() *mnemonic.Engine { return s.engine }

// PlanStore queues the work one store is waiting for: the turns it has taken
// become extraction work where extract is set, and the facts they produced
// become consolidation passes where consolidate is set.
//
// A [Planner] calls this on the interval each store names. Where many processes
// share one memory, a scheduler of the application calls it instead, so that
// one of them plans a store at a time rather than all of them planning it at
// once.
func (s *Service) PlanStore(ctx context.Context, id StoreID,
	extract, consolidate bool,
) error {
	scopes, err := s.ScopesOf(ctx, id)
	if err != nil {
		return fmt.Errorf("memory: read the scopes of store %s: %w",
			string(id), err)
	}
	partition := mnemonic.Partition(id)
	if extract {
		if err := s.engine.PlanExtract(ctx, partition, scopes.Extract); err != nil {
			return fmt.Errorf("memory: pack the chunks of store %s that wait for extraction: %w",
				string(id), err)
		}
	}
	if consolidate {
		if err := s.engine.PlanConsolidate(ctx, partition, scopes.Consolidate); err != nil {
			return fmt.Errorf("memory: queue the consolidation passes of store %s: %w",
				string(id), err)
		}
	}
	return nil
}

// Recorder returns the recorder that writes the turns of a conversation into
// the memory stores that its mesh has attached.
//
// Nothing is recorded for a mesh with no memory attached, or for a store that
// does not ingest conversations.
func (s *Service) Recorder() conversation.Recorder {
	return &recorder{service: s}
}

// AgentContextProvider returns what memory adds to one agent version's turns:
// the tools it can call, and what goes in its prompt.
//
// It is built from that agent's memory interaction profiles, so the profiles
// decide what it adds. An agent with no profiles has nothing to add, and
// neither does an agent in a mesh with no memory: a profile only takes effect
// when there is memory to read.
func (s *Service) AgentContextProvider(
	meshID string,
	profiles []*InteractionProfile,
) *AgentContextProvider {
	return &AgentContextProvider{service: s, meshID: meshID, profiles: profiles}
}

// ToolExecutors are the tool schemes memory handles, keyed by scheme. A mesh
// registers them alongside its other tools.
func (s *Service) ToolExecutors() map[string]externaltool.ToolExecutor {
	executor := &ToolExecutor{service: s}
	return map[string]externaltool.ToolExecutor{
		QueryURLScheme:  executor,
		WriteURLScheme:  executor,
		ExpandURLScheme: executor,
	}
}

// ScopesOf returns the scopes of one memory store, as the engine reads them.
func (s *Service) ScopesOf(ctx context.Context, id StoreID) (Scopes, error) {
	found, err := s.config.Scopes(ctx, id)
	if err != nil {
		return Scopes{}, fmt.Errorf("memory: read the scopes of store %s: %w",
			string(id), err)
	}
	var out Scopes
	for _, scope := range found {
		one := mnemonicScope(scope)
		if scope.ExtractionEnabled {
			out.Extract = append(out.Extract, one)
		}
		if scope.ConsolidationEnabled {
			out.Consolidate = append(out.Consolidate, one)
		}
	}
	return out, nil
}

// BackfillScope processes the content a store already had when a scope was
// declared.
//
// A planning run reads each document once, so a scope declared after a document
// arrived never sees it. Call this when declaring a scope, and after clearing
// one.
func (s *Service) BackfillScope(ctx context.Context, id ScopeID) error {
	scope, store, err := s.scope(ctx, id)
	if err != nil {
		return err
	}
	return s.engine.Backfill(ctx, mnemonic.Partition(store), scope, time.Time{})
}

// ClearScope removes the facts and the observations that one scope produced.
// The application calls it when it drops a scope from its configuration.
func (s *Service) ClearScope(ctx context.Context, id ScopeID) error {
	scope, store, err := s.scope(ctx, id)
	if err != nil {
		return err
	}
	return s.engine.ClearScope(ctx, mnemonic.Partition(store), scope)
}

// scope reads one configured scope and the store it belongs to.
func (s *Service) scope(ctx context.Context, id ScopeID) (
	mnemonic.Scope, StoreID, error,
) {
	found, err := s.config.Scope(ctx, id)
	if err != nil {
		return mnemonic.Scope{}, "", fmt.Errorf("memory: read scope %s: %w",
			string(id), err)
	}
	return mnemonicScope(found), found.StoreID, nil
}

// Remove deletes one store's partition from the engine, with every record in
// it. The caller deletes the configuration row.
func (s *Service) Remove(ctx context.Context, id StoreID) error {
	err := s.engine.DeletePartition(ctx, mnemonic.Partition(id))
	if err != nil && !errors.Is(err, mnemonic.ErrNotFound) {
		return fmt.Errorf("memory: remove the partition of store %s: %w", string(id), err)
	}
	return nil
}
