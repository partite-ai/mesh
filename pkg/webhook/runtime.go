package webhook

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/klauspost/compress/zstd"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/handler"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
	"github.com/partite-ai/wacogo"
	"github.com/partite-ai/wacogo/host"
	"github.com/partite-ai/wacogo/wasi"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"golang.org/x/sync/singleflight"
)

//go:embed runtimes/script-webhook-handler-js.wasm.zst
var jsRuntimeZstd []byte

const (
	// uploadedComponentCacheSize is how many compiled wasm-component
	// handlers stay in memory.
	uploadedComponentCacheSize = 64

	// scriptCacheSize is how many javascript handler scripts stay in memory.
	// A script is at most WebhookHandlerMaxScriptSizeBytes.
	scriptCacheSize = 256

	// maxHandlerOutputBytes caps how much stdout and stderr from one handler
	// call is kept for logging.
	maxHandlerOutputBytes = 16 * 1024

	handlerInterfaceName = "partite:webhook/handler@0.1.0"
	scriptInterfaceName  = "partite:webhook/script@0.1.0"
)

// HandlerCode is a stored webhook handler: a script for the javascript
// type, or a component for the wasm-component type.
type HandlerCode struct {
	Type       configuration.WebhookHandlerType
	CodeSHA256 string
	// LoadCode reads the code, whose digest is CodeSHA256. The runtime calls
	// it only when it has no copy of that code already.
	LoadCode func(ctx context.Context) ([]byte, error)
	Config     map[string]string
	// Secrets are the handler's secrets, by name.
	Secrets map[string]string
}

// RuntimeOptions configures NewRuntime.
type RuntimeOptions struct {
	// CallTimeout bounds one handler call, including loading the script.
	// Zero means no limit.
	CallTimeout time.Duration
	// MemoryLimitMB caps the linear memory of each handler instance. Zero
	// leaves wazero's default of 4 GB.
	MemoryLimitMB int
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
	// memoryLimitBytes is the most memory one instance may have. It has no
	// limit when MemoryLimitMB is zero, and is then math.MaxInt64.
	memoryLimitBytes int64

	js *scriptRuntime

	// uploadedComponents are compiled wasm-component handlers, by their
	// digest. One the cache evicts is closed, which frees its compiled code.
	uploadedComponents *lru.Cache[string, *wacogo.Component]
	// componentLoads joins the requests that miss the cache for the same
	// code, so it is compiled once.
	componentLoads singleflight.Group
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
	if opts.MemoryLimitMB > 0 {
		const bytesPerPage = 64 * 1024
		wasmConfig = wasmConfig.WithMemoryLimitPages(uint32(opts.MemoryLimitMB * 1024 * 1024 / bytesPerPage))
	}
	if opts.CompilationCache != nil {
		wasmConfig = wasmConfig.WithCompilationCache(opts.CompilationCache)
	}
	engine := wacogo.NewEngine(ctx, wacogo.WithRuntimeConfig(wasmConfig))

	typesFactory, err := types.NewFactory(ctx, engine)
	if err != nil {
		engine.Close(ctx)
		return nil, fmt.Errorf("webhook types factory: %w", err)
	}
	uploadedComponents, err := lru.NewWithEvict(uploadedComponentCacheSize, func(_ string, comp *wacogo.Component) {
		// Instances made from comp keep running until each is closed.
		if err := comp.Close(context.Background()); err != nil {
			log.Warn(context.Background(), "failed to free an evicted webhook handler component", "error", err)
		}
	})
	if err != nil {
		engine.Close(ctx)
		return nil, err
	}
	scripts, err := lru.New[string, []byte](scriptCacheSize)
	if err != nil {
		engine.Close(ctx)
		return nil, err
	}
	rt := &Runtime{
		engine:             engine,
		typesFactory:       typesFactory,
		callTimeout:        opts.CallTimeout,
		memoryLimitBytes:   math.MaxInt64,
		uploadedComponents: uploadedComponents,
		scripts:            scripts,
	}
	if opts.MemoryLimitMB > 0 {
		rt.memoryLimitBytes = int64(opts.MemoryLimitMB) * 1024 * 1024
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
// limiter decides whether a request's call may run.
func (rt *Runtime) NewRequestHandler(code *HandlerCode, limiter Limiter) RequestHandler {
	return &ComponentRequestHandler{runtime: rt, code: code, limiter: limiter}
}

// instanceBytes is the memory one instance of a handler of handlerType may
// have: the memory of the javascript runtime, and the memory limit for a
// component.
func (rt *Runtime) instanceBytes(handlerType configuration.WebhookHandlerType) int64 {
	if sr := rt.scriptRuntime(handlerType); sr != nil {
		return sr.instanceBytes(rt.memoryLimitBytes)
	}
	return rt.memoryLimitBytes
}

// ValidateHandlerCode checks that code can run: a script must load, and a
// component must export the handler interface.
func (rt *Runtime) ValidateHandlerCode(ctx context.Context, handlerType configuration.WebhookHandlerType, code []byte) error {
	ctx, cancel := rt.withCallTimeout(ctx)
	defer cancel()

	if sr := rt.scriptRuntime(handlerType); sr != nil {
		inst, err := sr.acquire(ctx)
		if err != nil {
			return err
		}
		err = inst.loadScript(ctx, code)
		sr.release(ctx, inst, err == nil || errors.Is(err, errScriptRejected))
		return err
	}
	if handlerType != configuration.WebhookHandlerTypeWasmComponent {
		return fmt.Errorf("unsupported webhook handler type: %s", handlerType)
	}
	// A component that is only checked is not kept.
	comp, err := rt.engine.LoadComponent(ctx, bytes.NewReader(code))
	if err != nil {
		return fmt.Errorf("load webhook handler component: %w", err)
	}
	defer comp.Close(context.WithoutCancel(ctx))
	inst, err := rt.newInstance(ctx, comp, io.Discard, nil)
	if err != nil {
		return err
	}
	return inst.close(ctx)
}

// CodeSHA256 returns the hex sha256 of handler code, used as its cache key.
func CodeSHA256(code []byte) string {
	sum := sha256.Sum256(code)
	return hex.EncodeToString(sum[:])
}

func (rt *Runtime) withCallTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if rt.callTimeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, rt.callTimeout)
}

// scriptRuntime returns the runtime for a script handler type, or nil for
// other types.
func (rt *Runtime) scriptRuntime(handlerType configuration.WebhookHandlerType) *scriptRuntime {
	switch handlerType {
	case configuration.WebhookHandlerTypeJavaScript:
		return rt.js
	}
	return nil
}

// handlerInstance is one instantiated component plus everything that must
// be closed with it.
type handlerInstance struct {
	world     *wasi.World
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
	if hi.world != nil {
		errs = append(errs, hi.world.Close(ctx))
	}
	return errors.Join(errs...)
}

// newInstance instantiates comp with a fresh WASI world and types instance.
// output receives the guest's stdout and stderr. allocator, when not nil,
// allocates the component's own memories; the WASI host instances
// allocate theirs as usual.
func (rt *Runtime) newInstance(ctx context.Context, comp *wacogo.Component, output io.Writer, allocator experimental.MemoryAllocator) (*handlerInstance, error) {
	hi := &handlerInstance{}
	var err error
	hi.world, err = wasi.NewWorld(ctx, rt.engine, &wasi.Config{
		Stdout:     output,
		Stderr:     output,
		Stdin:      bytes.NewReader(nil),
		HttpClient: deniedHTTPDoer{},
	})
	if err != nil {
		return nil, fmt.Errorf("webhook wasi world: %w", err)
	}

	hi.typesInst, err = rt.typesFactory.NewInstance(ctx, typesHost{output: output}, nil)
	if err != nil {
		_ = hi.close(ctx)
		return nil, fmt.Errorf("webhook types instance: %w", err)
	}

	imports := append(hi.world.Imports(), wacogo.WithInstanceImport(types.InterfaceName, hi.typesInst.Core()))
	instantiateCtx := ctx
	if allocator != nil {
		instantiateCtx = experimental.WithMemoryAllocator(ctx, allocator)
	}
	hi.inst, err = comp.Instantiate(instantiateCtx, imports...)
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

// newUploadedInstance instantiates the component of a wasm-component
// handler. The cache can evict and close the component between reading it and
// instantiating it; the component is then read again.
func (rt *Runtime) newUploadedInstance(ctx context.Context, code *HandlerCode, output io.Writer) (*handlerInstance, error) {
	comp, err := rt.uploadedComponent(ctx, code)
	if err != nil {
		return nil, err
	}
	hi, err := rt.newInstance(ctx, comp, output, nil)
	if !errors.Is(err, wacogo.ErrComponentClosed) {
		return hi, err
	}
	comp, err = rt.uploadedComponent(ctx, code)
	if err != nil {
		return nil, err
	}
	return rt.newInstance(ctx, comp, output, nil)
}

// uploadedComponent returns the compiled component of a wasm-component
// handler. Requests that miss the cache for the same code wait for one of
// them to compile it. The compile does not stop when the request that started
// it ends, since the others still wait for it.
func (rt *Runtime) uploadedComponent(ctx context.Context, code *HandlerCode) (*wacogo.Component, error) {
	if comp, ok := rt.uploadedComponents.Get(code.CodeSHA256); ok {
		return comp, nil
	}
	ctx = context.WithoutCancel(ctx)
	loaded, err, _ := rt.componentLoads.Do(code.CodeSHA256, func() (any, error) {
		if comp, ok := rt.uploadedComponents.Get(code.CodeSHA256); ok {
			return comp, nil
		}
		data, err := loadCode(ctx, code)
		if err != nil {
			return nil, err
		}
		comp, err := rt.engine.LoadComponent(ctx, bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("load webhook handler component: %w", err)
		}
		rt.uploadedComponents.Add(code.CodeSHA256, comp)
		return comp, nil
	})
	if err != nil {
		return nil, err
	}
	return loaded.(*wacogo.Component), nil
}

// script returns the script of a javascript handler.
func (rt *Runtime) script(ctx context.Context, code *HandlerCode) ([]byte, error) {
	if script, ok := rt.scripts.Get(code.CodeSHA256); ok {
		return script, nil
	}
	script, err := loadCode(ctx, code)
	if err != nil {
		return nil, err
	}
	rt.scripts.Add(code.CodeSHA256, script)
	return script, nil
}

// loadCode reads the code of a handler, and checks it against its digest.
func loadCode(ctx context.Context, code *HandlerCode) ([]byte, error) {
	data, err := code.LoadCode(ctx)
	if err != nil {
		return nil, fmt.Errorf("read webhook handler code: %w", err)
	}
	if CodeSHA256(data) != code.CodeSHA256 {
		return nil, errors.New("webhook handler code does not match its digest")
	}
	return data, nil
}

// typesHost implements the types interface's functions. The request and
// config resources are implemented by requestResource and configResource.
type typesHost struct {
	// output is the handler's output log, the same writer as its WASI
	// stdout and stderr.
	output io.Writer
}

func (th typesHost) Log(ctx context.Context, destination types.LogStream, message string) error {
	_, err := io.WriteString(th.output, message)
	return err
}

// deniedHTTPDoer refuses every outbound request. Handlers have no network
// access.
type deniedHTTPDoer struct{}

func (deniedHTTPDoer) Do(req *http.Request) (*http.Response, error) {
	return nil, errors.New("webhook handlers cannot make outbound HTTP requests")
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
