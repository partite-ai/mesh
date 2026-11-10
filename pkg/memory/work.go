package memory

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mnemonic"
)

// Defaults for the loops that run a mesh's memory work.
const (
	// DefaultExtractWorkers is how many pieces of extraction work run at once.
	// A piece reads a batch of chunks and writes the facts found in them; the
	// merge that follows a batch runs in this pool too.
	DefaultExtractWorkers = 4

	// DefaultConsolidateWorkers is how many consolidation passes run at once.
	// Each pass makes several model calls, so a few passes add up to many.
	DefaultConsolidateWorkers = 2

	// DefaultEmbedWorkers is how many pieces of embedding work run at once.
	// Embedding is one cheap request per record, so this is the largest of the
	// three.
	DefaultEmbedWorkers = 8

	// workPollInterval is how long a pool waits before it asks for work again,
	// once it has found none.
	workPollInterval = 2 * time.Second
)

// pools are the kinds of work that run apart, and the work each one takes.
//
// Extraction and the merge that follows it share a pool: a merge is the second
// half of the batch that produced its conflicts, and running the two together
// keeps the model calls of one store's content in one place. Consolidation has
// a pool of its own because a pass makes many calls where a batch makes one.
// Embedding has a pool of its own because it does not call a model at all, so
// it must not wait behind work that does.
var pools = []struct {
	name  string
	types []mnemonic.WorkType
	size  func(workers) int
}{
	{
		name:  "extract",
		types: []mnemonic.WorkType{mnemonic.WorkTypeExtract, mnemonic.WorkTypeMergeFacts},
		size:  func(w workers) int { return sizeOf(w.extract, DefaultExtractWorkers) },
	},
	{
		name:  "consolidate",
		types: []mnemonic.WorkType{mnemonic.WorkTypeConsolidate},
		size:  func(w workers) int { return sizeOf(w.consolidate, DefaultConsolidateWorkers) },
	},
	{
		name:  "embed",
		types: []mnemonic.WorkType{mnemonic.WorkTypeEmbed},
		size:  func(w workers) int { return sizeOf(w.embed, DefaultEmbedWorkers) },
	},
}

// Workers run the work that the engine of a [Service] queues. [New] starts
// them and [Service.Close] closes them. [NewWorkers] returns the workers mesh
// runs; an application that needs the work run another way passes its own.
type Workers interface {
	// Start runs the work of s until Close. The work runs in ctx, and ends
	// only when Close is called.
	Start(ctx context.Context, s *Service)

	// Close stops taking work, cancels the work that is running, and waits
	// for it to end.
	Close()
}

// workers is how many pieces of each kind of work run at one time. A count
// below one takes the default for that kind.
type workers struct {
	extract     int
	consolidate int
	embed       int
}

// sizeOf is the size a pool runs at: what the caller asked for, or the default
// when the caller did not ask for one.
func sizeOf(asked, fallback int) int {
	if asked <= 0 {
		return fallback
	}
	return asked
}

// meshWorkers run a mesh's memory work.
//
// The engine does not run work itself. It queues work when it is asked and
// hands it out when it is asked, and these are the loops that ask. A mesh that
// never ran them would take the turns of its conversations and never extract
// anything from them.
//
// One pool runs for each kind of work, and each pool takes work of every
// store.
type meshWorkers struct {
	service *Service
	workers workers

	stop context.CancelFunc
	done chan struct{}
	once sync.Once
}

// NewWorkers returns workers that run each kind of work in a pool of its own,
// with as many pieces at once as given. A count below one takes the default
// for that kind.
func NewWorkers(extract, consolidate, embed int) Workers {
	return &meshWorkers{workers: workers{extract: extract, consolidate: consolidate, embed: embed}}
}

func (w *meshWorkers) Start(ctx context.Context, s *Service) {
	w.service = s
	ctx, w.stop = context.WithCancel(context.WithoutCancel(ctx))
	w.done = make(chan struct{})
	var loops sync.WaitGroup
	loops.Add(len(pools))
	for _, pool := range pools {
		go func() {
			defer loops.Done()
			w.run(ctx, pool.name, pool.types, pool.size(w.workers))
		}()
	}
	go func() {
		defer close(w.done)
		loops.Wait()
	}()
}

func (w *meshWorkers) Close() {
	w.once.Do(func() {
		if w.stop == nil {
			return
		}
		w.stop()
		<-w.done
	})
}

// run takes the work of one kind, of every store, and runs it.
//
// A round that ran something looks again at once, because work that runs writes
// work: an extraction batch writes the conflicts that a merge reads, and the
// facts it writes are what a consolidation pass reads. A round that ran nothing
// waits.
func (w *meshWorkers) run(ctx context.Context, name string, types []mnemonic.WorkType, size int) {
	for {
		if ran := w.takeAndRun(ctx, name, types, size); !ran {
			select {
			case <-ctx.Done():
				return
			case <-time.After(workPollInterval):
			}
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// takeAndRun runs one batch of work of one kind. It reports whether it ran any.
func (w *meshWorkers) takeAndRun(ctx context.Context, name string, types []mnemonic.WorkType, size int) bool {
	items, err := w.service.engine.TakeWork(ctx, size, mnemonic.WorkFilter{Types: types})
	if err != nil {
		if ctx.Err() == nil {
			log.Error(ctx, "memory: could not take the work that is waiting", "pool", name, "error", err)
		}
		return false
	}
	if len(items) == 0 {
		return false
	}

	// Each piece of work is run with the scopes its store holds now. A scope
	// whose configuration changed is run with the new configuration, and work
	// of a scope the store no longer holds is dropped by the engine.
	scopes := make(map[mnemonic.Partition]Scopes, 1)
	var wg sync.WaitGroup
	for _, item := range items {
		known, ok := scopes[item.Partition]
		if !ok {
			id := StoreID(item.Partition)
			if id == "" {
				log.Error(ctx, "memory: work of a partition that does not name a store",
					"partition", item.Partition)
				w.fail(ctx, item, errors.New("the partition of this work does not name a store"))
				continue
			}
			if known, err = w.service.ScopesOf(ctx, id); err != nil {
				if ctx.Err() == nil {
					log.Error(ctx, "memory: could not read the scopes of the store of a piece of work",
						"memoryStoreID", id, "error", err)
				}
				w.fail(ctx, item, err)
				continue
			}
			scopes[item.Partition] = known
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := item.Run(ctx, known.ForWork(item.Type)); err != nil && ctx.Err() == nil {
				log.Error(ctx, "memory: work failed",
					"work", item.Type, "partition", item.Partition, "error", err)
			}
		}()
	}
	wg.Wait()
	return true
}

// fail reports work this process could not run, so that the engine holds it
// back for a while. Work given back any other way is ready to run at once, and
// the next batch takes it and fails the same way.
func (w *meshWorkers) fail(ctx context.Context, item mnemonic.WorkItem, cause error) {
	if err := item.Fail(ctx, cause); err != nil && ctx.Err() == nil {
		log.Error(ctx, "memory: could not report work that did not run",
			"work", item.Type, "partition", item.Partition, "error", err)
	}
}
