package webhook

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/klauspost/compress/zstd"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/handler"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/script"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
	"github.com/partite-ai/wacogo"
	"github.com/partite-ai/wacogo/host"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"golang.org/x/sync/semaphore"
)

//go:embed runtimes/script-webhook-handler-js.wasm.zst
var jsRuntimeZstd []byte

const (
	// scriptCacheSize is how many javascript handler scripts stay in memory.
	// A script is at most WebhookHandlerMaxScriptSizeBytes.
	scriptCacheSize = 256

	// maxHandlerOutputBytes caps how much stdout and stderr from one handler
	// call is kept for logging. A handler's error is cut to the same size.
	maxHandlerOutputBytes = 16 * 1024

	// maxLiftBytes is the most memory one call between mesh and the runtime
	// can make the other side allocate. The most a handler needs is a body,
	// read or set, so this leaves room to spare; anything larger, such as a
	// rejection message of megabytes, fails the call instead of costing the
	// host its size.
	maxLiftBytes = 2 * WebhookHandlerMaxBodySizeBytes

	handlerInterfaceName = "partite:webhook/handler@0.1.0"
	scriptInterfaceName  = "partite:webhook/script@0.1.0"
)

// HandlerCode is a stored webhook handler and its script.
type HandlerCode struct {
	Type       configuration.WebhookHandlerType
	CodeSHA256 string
	// OpenCode opens the code. The runtime calls it only when it has no copy
	// of the code with digest CodeSHA256 already.
	OpenCode func(ctx context.Context) (io.ReadCloser, error)
	Config   map[string]string
	// Secrets are the handler's secrets, by name.
	Secrets map[string]string
}

// RuntimeOptions configures NewRuntime.
type RuntimeOptions struct {
	// CallTimeout bounds one handler call, including loading the script but
	// not making the instance it runs in. Zero means no limit.
	CallTimeout time.Duration
	// IdleScriptInstances is how many javascript instances are kept for
	// reuse between requests.
	IdleScriptInstances int
	// IdleScriptInstanceTimeout is how long an unused script instance is
	// kept. Zero keeps idle instances until the runtime closes.
	IdleScriptInstanceTimeout time.Duration
	// CompilationCache keeps the code wasm compiles to, so the same module
	// is not compiled twice. Nil compiles every module afresh. It must outlive
	// the runtime.
	CompilationCache wazero.CompilationCache
}

// Runtime runs webhook handlers. It owns its wacogo engine, so webhook
// limits are separate from particle limits. It is safe for concurrent use.
type Runtime struct {
	engine       *wacogo.Engine
	typesFactory *types.Factory
	callTimeout  time.Duration

	js *scriptRuntime
	// checking lets one ValidateHandlerCode check run at a time.
	checking *semaphore.Weighted

	// scripts are javascript handler scripts, by their digest.
	scripts *lru.Cache[string, []byte]

	// stopIdleSweep and idleSweepDone stop the goroutine that closes unused
	// script instances. Both are nil when there is no idle timeout.
	stopIdleSweep chan struct{}
	idleSweepDone chan struct{}
}

// NewRuntime builds a Runtime. Close releases it.
func NewRuntime(ctx context.Context, opts RuntimeOptions) (*Runtime, error) {
	wasmConfig := wazero.NewRuntimeConfig().
		WithCoreFeatures(api.CoreFeaturesV2).
		// Without this a handler stuck in a loop that makes no host calls
		// would never see its deadline.
		WithCloseOnContextDone(true).
		WithDebugInfoEnabled(false)
	if opts.CompilationCache != nil {
		wasmConfig = wasmConfig.WithCompilationCache(opts.CompilationCache)
	}
	engine := wacogo.NewEngine(ctx, wacogo.WithRuntimeConfig(wasmConfig), wacogo.WithMaxLiftBytes(maxLiftBytes))

	typesFactory, err := types.NewFactory(ctx, engine)
	if err != nil {
		engine.Close(ctx)
		return nil, fmt.Errorf("webhook types factory: %w", err)
	}
	scripts, err := lru.New[string, []byte](scriptCacheSize)
	if err != nil {
		engine.Close(ctx)
		return nil, err
	}
	rt := &Runtime{
		engine:       engine,
		typesFactory: typesFactory,
		callTimeout:  opts.CallTimeout,
		checking:     semaphore.NewWeighted(1),
		scripts:      scripts,
	}
	rt.js = &scriptRuntime{
		runtime:   rt,
		component: lazyEmbeddedComponent{name: "javascript runtime", compressed: jsRuntimeZstd},
		maxIdle:   opts.IdleScriptInstances,
	}
	if opts.IdleScriptInstanceTimeout > 0 {
		rt.stopIdleSweep = make(chan struct{})
		rt.idleSweepDone = make(chan struct{})
		go rt.sweepIdleInstances(opts.IdleScriptInstanceTimeout)
	}
	return rt, nil
}

// Close closes the idle script instances and the engine.
func (rt *Runtime) Close(ctx context.Context) error {
	if rt.stopIdleSweep != nil {
		close(rt.stopIdleSweep)
		<-rt.idleSweepDone
	}
	return errors.Join(rt.js.close(ctx), rt.engine.Close(ctx))
}

// sweepIdleInstances closes script instances that have been idle for
// longer than timeout, until Close is called.
func (rt *Runtime) sweepIdleInstances(timeout time.Duration) {
	defer close(rt.idleSweepDone)
	ticker := time.NewTicker(timeout / 2)
	defer ticker.Stop()
	for {
		select {
		case <-rt.stopIdleSweep:
			return
		case now := <-ticker.C:
			rt.js.closeIdleSince(context.Background(), now.Add(-timeout))
		}
	}
}

// NewRequestHandler returns a RequestHandler that runs code on each request.
// limiter decides whether a request's call may run. recordCall is given what
// happened on each call that ran, without its destination; nil records
// nothing.
func (rt *Runtime) NewRequestHandler(code *HandlerCode, limiter Limiter, recordCall func(context.Context, *configuration.WebhookHandlerCallCreateParams)) RequestHandler {
	return &ComponentRequestHandler{runtime: rt, code: code, limiter: limiter, recordCall: recordCall}
}

// ValidateHandlerCode checks that code is a script with valid syntax whose
// imports exist. It runs none of the script, so a script that fails when it
// runs passes. Code that passes has been read to the end.
func (rt *Runtime) ValidateHandlerCode(ctx context.Context, handlerType configuration.WebhookHandlerType, code io.Reader) error {
	if handlerType != configuration.WebhookHandlerTypeJavaScript {
		return fmt.Errorf("unsupported webhook handler type: %s", handlerType)
	}
	source, err := io.ReadAll(code)
	if err != nil {
		return fmt.Errorf("read webhook handler code: %w", err)
	}
	// A check takes milliseconds, so checks run one at a time, and hold at
	// most one instance outside the limiter.
	if err := rt.checking.Acquire(ctx, 1); err != nil {
		return err
	}
	defer rt.checking.Release(1)
	inst, err := rt.js.acquire(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := rt.withCallTimeout(ctx)
	defer cancel()
	result, err := inst.script.CheckScript(ctx, string(source))
	rt.js.release(ctx, inst, err == nil)
	if err != nil {
		return fmt.Errorf("check webhook handler script: %w", err)
	}
	if checkErr, ok := result.(script.Result_StringErr); ok {
		return errors.New(truncateText(checkErr.Value, maxHandlerOutputBytes))
	}
	return nil
}

func (rt *Runtime) withCallTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if rt.callTimeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, rt.callTimeout)
}

// handlerInstance is one instantiated component plus everything that must
// be closed with it.
type handlerInstance struct {
	typesInst *host.ComponentInstance
	inst      *wacogo.ComponentInstance
	handler   handler.Handler
}

func (hi *handlerInstance) close(ctx context.Context) error {
	var errs []error
	if hi.inst != nil {
		errs = append(errs, hi.inst.Close(ctx))
	}
	if hi.typesInst != nil {
		errs = append(errs, hi.typesInst.Close(ctx))
	}
	return errors.Join(errs...)
}

// newInstance instantiates comp with a fresh types instance, its only
// import. output receives the guest's log. allocator allocates the
// component's memories.
func (rt *Runtime) newInstance(ctx context.Context, comp *wacogo.Component, output io.Writer, allocator experimental.MemoryAllocator) (*handlerInstance, error) {
	hi := &handlerInstance{}
	var err error
	hi.typesInst, err = rt.typesFactory.NewInstance(ctx, typesHost{output: output}, nil)
	if err != nil {
		return nil, fmt.Errorf("webhook types instance: %w", err)
	}

	hi.inst, err = comp.Instantiate(experimental.WithMemoryAllocator(ctx, allocator), wacogo.WithInstanceImport(types.InterfaceName, hi.typesInst.Core()))
	if err != nil {
		_ = hi.close(ctx)
		return nil, fmt.Errorf("instantiate webhook handler: %w", err)
	}

	handlerExport := hi.inst.ExportedInstance(handlerInterfaceName)
	if handlerExport == nil {
		_ = hi.close(ctx)
		return nil, fmt.Errorf("webhook handler does not export %s", handlerInterfaceName)
	}
	hi.handler = handler.WrapInstance(hi.typesInst, handlerExport)
	return hi, nil
}

// script returns the script of a javascript handler.
func (rt *Runtime) script(ctx context.Context, code *HandlerCode) ([]byte, error) {
	if script, ok := rt.scripts.Get(code.CodeSHA256); ok {
		return script, nil
	}
	content, err := code.OpenCode(ctx)
	if err != nil {
		return nil, fmt.Errorf("open webhook handler code: %w", err)
	}
	defer content.Close()
	script, err := io.ReadAll(content)
	if err != nil {
		return nil, fmt.Errorf("read webhook handler code: %w", err)
	}
	rt.scripts.Add(code.CodeSHA256, script)
	return script, nil
}

// maxRandomBytes is the most random bytes one random-bytes call returns,
// the limit crypto.getRandomValues has.
const maxRandomBytes = 65536

// typesHost implements the types interface's functions. The request and
// config resources are implemented by requestResource and configResource.
type typesHost struct {
	// output is the handler's output log.
	output io.Writer
}

func (th typesHost) Log(ctx context.Context, destination types.LogStream, message string) error {
	_, err := io.WriteString(th.output, message)
	return err
}

func (th typesHost) UnixTimeMicros(ctx context.Context) (uint64, error) {
	return uint64(time.Now().UnixMicro()), nil
}

func (th typesHost) RandomBytes(ctx context.Context, length uint32) ([]uint8, error) {
	if length > maxRandomBytes {
		return nil, fmt.Errorf("random-bytes asked for %d bytes, more than %d", length, maxRandomBytes)
	}
	bytes := make([]uint8, length)
	rand.Read(bytes)
	return bytes, nil
}

// lazyEmbeddedComponent loads a zstd compressed embedded component the
// first time it is needed.
type lazyEmbeddedComponent struct {
	name       string
	compressed []byte
	once       sync.Once
	comp       *wacogo.Component
	err        error
}

func (lc *lazyEmbeddedComponent) get(ctx context.Context, engine *wacogo.Engine) (*wacogo.Component, error) {
	lc.once.Do(func() {
		decoder, err := zstd.NewReader(bytes.NewReader(lc.compressed))
		if err != nil {
			lc.err = fmt.Errorf("decompress %s: %w", lc.name, err)
			return
		}
		defer decoder.Close()
		lc.comp, lc.err = engine.LoadComponent(ctx, decoder)
		if lc.err != nil {
			lc.err = fmt.Errorf("load %s: %w", lc.name, lc.err)
		}
	})
	return lc.comp, lc.err
}
