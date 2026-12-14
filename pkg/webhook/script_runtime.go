package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/klauspost/compress/zstd"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/handler"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/script"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
	"github.com/partite-ai/watigo"
	"github.com/partite-ai/watigo/component"
)

// scriptRuntime is the javascript runtime. It is compiled the first time it
// is needed, and each call runs in a new instance of it, in its own store, so
// a call sees nothing an earlier one left.
type scriptRuntime struct {
	engine *watigo.Engine
	// compressed is the runtime component, compressed with zstd.
	compressed []byte

	once       sync.Once
	pre        *component.InstancePre
	handlerPre *handler.Pre
	scriptPre  *script.Pre
	err        error
}

// scriptInstance is one instance of the script runtime, in a store of its
// own.
type scriptInstance struct {
	store   *watigo.Store
	handler *handler.Instance
	script  *script.Instance
}

func (inst *scriptInstance) close() error {
	return inst.store.Close()
}

// load compiles the runtime and links it to the types interface.
func (sr *scriptRuntime) load() error {
	sr.once.Do(func() {
		sr.err = sr.link()
		if sr.err != nil {
			sr.err = fmt.Errorf("load javascript runtime: %w", sr.err)
		}
	})
	return sr.err
}

func (sr *scriptRuntime) link() error {
	decoder, err := zstd.NewReader(bytes.NewReader(sr.compressed))
	if err != nil {
		return err
	}
	defer decoder.Close()
	wasm, err := io.ReadAll(decoder)
	if err != nil {
		return err
	}
	comp, err := component.Compile(sr.engine, wasm)
	if err != nil {
		return err
	}
	defer comp.Close()
	linker := component.NewLinker(sr.engine)
	defer linker.Close()
	if err := types.Define(linker, typesHosts.Get); err != nil {
		return err
	}
	pre, err := linker.InstantiatePre(comp)
	if err != nil {
		return err
	}
	handlerPre, err := handler.NewPre(pre)
	if err != nil {
		pre.Close()
		return err
	}
	scriptPre, err := script.NewPre(pre)
	if err != nil {
		pre.Close()
		return err
	}
	sr.pre, sr.handlerPre, sr.scriptPre = pre, handlerPre, scriptPre
	return nil
}

// newInstance makes an instance whose log goes to output. Close it when the
// call is done.
func (sr *scriptRuntime) newInstance(ctx context.Context, output io.Writer) (*scriptInstance, error) {
	if err := sr.load(); err != nil {
		return nil, err
	}
	store := watigo.NewStore(sr.engine,
		watigo.WithLimits(watigo.Limits{MemoryBytes: handlerMemoryBytes}),
		watigo.WithLocal(typesHosts, &typesHost{output: output}))
	if err := component.SetHostcallFuel(store, maxLiftBytes); err != nil {
		store.Close()
		return nil, err
	}
	inst, err := sr.pre.Instantiate(ctx, store)
	if err != nil {
		store.Close()
		return nil, fmt.Errorf("instantiate javascript runtime: %w", err)
	}
	return &scriptInstance{store: store, handler: sr.handlerPre.Bind(inst), script: sr.scriptPre.Bind(inst)}, nil
}

func (sr *scriptRuntime) close() error {
	sr.once.Do(func() { sr.err = errors.New("javascript runtime: closed") })
	if sr.pre == nil {
		return nil
	}
	return sr.pre.Close()
}

// loadScript loads the handler script.
func (inst *scriptInstance) loadScript(ctx context.Context, code []byte) error {
	err := inst.script.LoadScript(ctx, string(code))
	if loadErr, ok := errors.AsType[component.Error[string]](err); ok {
		return fmt.Errorf("load webhook handler script: %s", truncateText(loadErr.Value, maxHandlerOutputBytes))
	}
	if err != nil {
		return fmt.Errorf("load webhook handler script: %w", err)
	}
	return nil
}
