package memory

import (
	"context"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
)

const (
	// DefaultExtractInterval and DefaultConsolidateInterval are how often a
	// store is planned when its configuration does not set an interval.
	//
	// Extraction runs on the order of minutes: a turn becomes facts while the
	// conversation it came from is still active. Consolidation runs on the order
	// of hours, because a pass reads every fact that is pending in a group and
	// rewrites the observations over them, so a pass over a day of content
	// costs far less than twelve passes over two hours of it.
	DefaultExtractInterval     = 5 * time.Minute
	DefaultConsolidateInterval = 8 * time.Hour

	// MinInterval is the shortest interval a store may set for either layer.
	// Planning a store reads what it took in since the last time, and stores
	// are planned one at a time, so a store planned every second would keep
	// the scheduler from every other store. A shorter interval is refused
	// when it is set, and planned as this one.
	MinInterval = time.Minute

	// planFloor and planCeiling bound how long a planner waits between two
	// looks. It waits for the store that is due soonest, so the floor keeps a
	// short interval from spinning the loop and the ceiling makes it read the
	// configuration often enough to see a store that was added or whose
	// interval was shortened.
	planFloor   = time.Second
	planCeiling = 30 * time.Second
)

// A Planner plans the stores of one service, each on the interval it names.
//
// A process that holds a mesh's memory on its own runs one of these. When many
// processes share one memory, one of them has to plan a store at a time, so
// they run a scheduler of their own and call [Service.PlanStore] from it.
type Planner struct {
	service *Service

	// due is when each store is planned next, by store and by layer. A planner
	// keeps it in memory: one process runs it, and a process that restarts
	// plans every store at once, which costs one planning run.
	due map[StoreID]storeSchedule

	stop context.CancelFunc
	done chan struct{}
	once sync.Once
}

// NewPlanner returns a planner over one service. Nothing is planned until
// [Planner.Start].
func NewPlanner(s *Service) *Planner {
	return &Planner{service: s}
}

// Start plans in the background until [Planner.Close].
func (p *Planner) Start(ctx context.Context) {
	ctx, p.stop = context.WithCancel(ctx)
	p.done = make(chan struct{})
	p.due = map[StoreID]storeSchedule{}
	go func() {
		defer close(p.done)
		p.run(ctx)
	}()
}

// Close stops the planner and waits for the run in flight.
func (p *Planner) Close() {
	p.once.Do(func() {
		if p.stop == nil {
			return
		}
		p.stop()
		<-p.done
	})
}

// A storeSchedule is when each layer of one store is planned next.
type storeSchedule struct {
	extract     time.Time
	consolidate time.Time
}

// run plans the stores that are due, and waits for the next one.
func (p *Planner) run(ctx context.Context) {
	for {
		next := p.planDue(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(max(time.Until(next), planFloor), planCeiling)):
		}
	}
}

// planDue plans each layer of each store whose time has come, sets when that
// layer is planned next, and returns the soonest of those times.
//
// A store the configuration no longer has is forgotten, so the schedule
// follows the stores of the mesh.
func (p *Planner) planDue(ctx context.Context, now time.Time) time.Time {
	next := now.Add(planCeiling)
	stores, err := p.service.config.Stores(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Error(ctx, "memory: could not read the memory stores to plan", "error", err)
		}
		return next
	}

	schedule := make(map[StoreID]storeSchedule, len(stores))
	for _, store := range stores {
		if ctx.Err() != nil {
			return next
		}
		extract, consolidate, at := dueLayers(p.due[store.ID], store, now)
		schedule[store.ID] = at
		if extract || consolidate {
			p.planStore(ctx, store.ID, extract, consolidate)
		}
		next = at.soonest(next)
	}
	p.due = schedule
	return next
}

// soonest is the earliest of this schedule's two times and the one given.
func (at storeSchedule) soonest(other time.Time) time.Time {
	out := other
	for _, t := range []time.Time{at.extract, at.consolidate} {
		if t.Before(out) {
			out = t
		}
	}
	return out
}

// dueLayers reports which layers of a store are due at a time, and returns when
// each layer is due after this run.
//
// A store this loop has not seen has the zero time, so both layers are due at
// once. A process that restarts therefore plans every store one time.
func dueLayers(at storeSchedule, store *Store, now time.Time) (
	extract, consolidate bool, next storeSchedule,
) {
	next = at
	if extract = !now.Before(at.extract); extract {
		next.extract = now.Add(store.extractInterval())
	}
	if consolidate = !now.Before(at.consolidate); consolidate {
		next.consolidate = now.Add(store.consolidateInterval())
	}
	return extract, consolidate, next
}

// extractInterval and consolidateInterval are how often each layer of this
// store is planned. A store that does not set an interval uses the default.
func (s *Store) extractInterval() time.Duration {
	return interval(s.ExtractIntervalSeconds, DefaultExtractInterval)
}

func (s *Store) consolidateInterval() time.Duration {
	return interval(s.ConsolidateIntervalSeconds, DefaultConsolidateInterval)
}

func interval(seconds int, fallback time.Duration) time.Duration {
	if seconds <= 0 {
		return fallback
	}
	return max(time.Duration(seconds)*time.Second, MinInterval)
}

// planStore plans one store and reports a failure of it rather than returning
// one: the stores of a mesh are separate memories, and one that cannot be
// planned does not hold up the rest.
func (p *Planner) planStore(ctx context.Context, id StoreID, extract, consolidate bool) {
	if err := p.service.PlanStore(ctx, id, extract, consolidate); err != nil && ctx.Err() == nil {
		log.Error(ctx, "memory: could not plan a store", "memoryStoreID", id, "error", err)
	}
}
