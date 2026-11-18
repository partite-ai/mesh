package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/script"
	"github.com/tetratelabs/wazero/experimental"
)

// maxScriptInstanceUses is how many requests one script instance serves
// before it is closed.
const maxScriptInstanceUses = 1000

// errScriptRejected is returned when the runtime loaded a script and
// reported an error in it. The instance is still usable.
var errScriptRejected = errors.New("load webhook handler script")

// scriptRuntime is the javascript runtime, with a pool of instances that
// are reused across requests and handlers.
//
// An instance is reset between requests by copying its starting memory
// back. That makes it the same as a fresh instance because the runtime is
// built so that memory is its only changing state: it has one core module
// with one memory, requests leave the stack pointer and tables where they
// found them, and it imports nothing but the types interface, whose
// functions keep no state. Memory may not grow after instantiation, since a
// grown memory could not be reset. The snapshot has heap headroom instead,
// and that headroom is all the memory a handler gets.
type scriptRuntime struct {
	runtime   *Runtime
	component lazyEmbeddedComponent
	maxIdle   int

	mu sync.Mutex
	// startingMemory is the memory of a newly instantiated instance. Every
	// instance starts with the same bytes. It is dropped when no instance
	// is open.
	startingMemory []byte
	// openInstances counts instances that are idle or in use.
	openInstances int
	// memoryBytes is the memory of one instance, once one was made. Every
	// instance has the same memory, which cannot grow.
	memoryBytes int64
	// idle holds instances waiting for a request, least recently used
	// first.
	idle []*scriptInstance
}

// scriptInstance is one pooled instance of a script runtime.
type scriptInstance struct {
	*handlerInstance
	script script.Script
	memory *instanceMemory
	output *switchableWriter
	uses   int
	// lastUsed is when the instance was last returned to the pool.
	lastUsed time.Time
}

// instanceBytes is the memory of one instance. Before any instance was made
// it is unknown, and is math.MaxInt64.
func (sr *scriptRuntime) instanceBytes() int64 {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if sr.memoryBytes == 0 {
		return math.MaxInt64
	}
	return sr.memoryBytes
}

// acquire returns an idle instance, or a new one when none is idle.
func (sr *scriptRuntime) acquire(ctx context.Context) (*scriptInstance, error) {
	sr.mu.Lock()
	if n := len(sr.idle); n > 0 {
		inst := sr.idle[n-1]
		sr.idle = sr.idle[:n-1]
		sr.mu.Unlock()
		return inst, nil
	}
	sr.mu.Unlock()
	return sr.newInstance(ctx)
}

// release resets inst and returns it to the pool when reusable is true and
// the reset is possible. Otherwise it closes inst.
func (sr *scriptRuntime) release(ctx context.Context, inst *scriptInstance, reusable bool) {
	ctx = context.WithoutCancel(ctx)
	inst.output.set(io.Discard)
	inst.uses++
	if !reusable || inst.uses >= maxScriptInstanceUses || inst.inst.Poisoned() != nil {
		_ = sr.closeInstance(ctx, inst.handlerInstance)
		return
	}
	copy(inst.memory.buf, sr.startingMemory)
	inst.lastUsed = time.Now()
	sr.mu.Lock()
	if len(sr.idle) < sr.maxIdle {
		sr.idle = append(sr.idle, inst)
		inst = nil
	}
	sr.mu.Unlock()
	if inst != nil {
		_ = sr.closeInstance(ctx, inst.handlerInstance)
	}
}

// closeIdleSince closes the idle instances that have not been used since
// cutoff.
func (sr *scriptRuntime) closeIdleSince(ctx context.Context, cutoff time.Time) {
	sr.mu.Lock()
	n := 0
	for n < len(sr.idle) && sr.idle[n].lastUsed.Before(cutoff) {
		n++
	}
	stale := sr.idle[:n:n]
	sr.idle = sr.idle[n:]
	sr.mu.Unlock()
	for _, inst := range stale {
		_ = sr.closeInstance(ctx, inst.handlerInstance)
	}
}

// closeInstance closes hi and drops the starting memory once no instance
// is open.
func (sr *scriptRuntime) closeInstance(ctx context.Context, hi *handlerInstance) error {
	err := hi.close(ctx)
	sr.mu.Lock()
	sr.openInstances--
	if sr.openInstances == 0 {
		sr.startingMemory = nil
	}
	sr.mu.Unlock()
	return err
}

func (sr *scriptRuntime) close(ctx context.Context) error {
	sr.mu.Lock()
	idle := sr.idle
	sr.idle = nil
	sr.mu.Unlock()
	var errs []error
	for _, inst := range idle {
		errs = append(errs, sr.closeInstance(ctx, inst.handlerInstance))
	}
	return errors.Join(errs...)
}

func (sr *scriptRuntime) newInstance(ctx context.Context) (*scriptInstance, error) {
	// The instance outlives this request, so it must not be tied to the
	// request's cancellation.
	ctx = context.WithoutCancel(ctx)
	comp, err := sr.component.get(ctx, sr.runtime.engine)
	if err != nil {
		return nil, err
	}
	allocator := &instanceMemoryAllocator{}
	output := &switchableWriter{w: io.Discard}
	hi, err := sr.runtime.newInstance(ctx, comp, output, allocator)
	if err != nil {
		return nil, err
	}
	if len(allocator.memories) != 1 {
		_ = hi.close(ctx)
		return nil, fmt.Errorf("script runtime has %d memories, want 1", len(allocator.memories))
	}
	memory := allocator.memories[0]
	memory.instantiated = true

	sr.mu.Lock()
	if sr.startingMemory == nil {
		sr.startingMemory = bytes.Clone(memory.buf)
	}
	sr.memoryBytes = int64(len(memory.buf))
	sr.openInstances++
	same := bytes.Equal(sr.startingMemory, memory.buf)
	sr.mu.Unlock()
	if !same {
		_ = sr.closeInstance(ctx, hi)
		return nil, errors.New("script runtime instance started with different memory than the first instance")
	}

	scriptExport := hi.inst.ExportedInstance(scriptInterfaceName)
	if scriptExport == nil {
		_ = sr.closeInstance(ctx, hi)
		return nil, fmt.Errorf("script runtime does not export %s", scriptInterfaceName)
	}
	return &scriptInstance{
		handlerInstance: hi,
		script:          script.WrapInstance(hi.typesInst, scriptExport),
		memory:          memory,
		output:          output,
	}, nil
}

// loadScript loads the handler script. A script the runtime rejects gives
// an error wrapping errScriptRejected.
func (inst *scriptInstance) loadScript(ctx context.Context, code []byte) error {
	result, err := inst.script.LoadScript(ctx, string(code))
	if err != nil {
		return fmt.Errorf("load webhook handler script: %w", err)
	}
	if loadErr, ok := result.(script.Result_StringErr); ok {
		return fmt.Errorf("%w: %s", errScriptRejected, truncateText(loadErr.Value, maxHandlerOutputBytes))
	}
	return nil
}

// instanceMemoryAllocator records the memories wazero allocates while one
// component is instantiated.
type instanceMemoryAllocator struct {
	memories []*instanceMemory
}

func (a *instanceMemoryAllocator) Allocate(capacity, maxSize uint64) experimental.LinearMemory {
	m := &instanceMemory{buf: make([]byte, 0, capacity)}
	a.memories = append(a.memories, m)
	return m
}

// instanceMemory is a wasm linear memory backed by a Go slice. Once the
// instance is created it refuses to grow: memory.grow returns -1, and the
// guest's malloc reports out of memory.
type instanceMemory struct {
	buf          []byte
	instantiated bool
}

func (m *instanceMemory) Reallocate(size uint64) []byte {
	if m.instantiated {
		return nil
	}
	if size <= uint64(cap(m.buf)) {
		m.buf = m.buf[:size]
		return m.buf
	}
	buf := make([]byte, size)
	copy(buf, m.buf)
	m.buf = buf
	return m.buf
}

func (m *instanceMemory) Free() {
	m.buf = nil
}

// switchableWriter sends writes to the current request's output. A pooled
// instance keeps one types instance, so its log is fixed when it is created.
type switchableWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (sw *switchableWriter) set(w io.Writer) {
	sw.mu.Lock()
	sw.w = w
	sw.mu.Unlock()
}

func (sw *switchableWriter) Write(p []byte) (int, error) {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	return sw.w.Write(p)
}
