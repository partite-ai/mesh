package webhook

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
	"github.com/partite-ai/watigo"
	"github.com/partite-ai/watigo/cache"
	"github.com/partite-ai/watigo/component"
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

	// maxLiftBytes is the most of strings and lists one call can make mesh
	// copy out of the runtime. The most a handler needs is a body set, so
	// this leaves room to spare; anything larger, such as a rejection message
	// of megabytes, fails the call instead of costing the host its size.
	maxLiftBytes = 2 * WebhookHandlerMaxBodySizeBytes

	// handlerMemoryBytes is all the memory one handler call's instance may
	// have: the runtime's own and its heap. A handler that needs more gets
	// an out of memory error.
	handlerMemoryBytes = 8 << 20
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
	// CompilationCacheDir is the directory compiled code is kept in, so the
	// runtime is not compiled again in each process. Empty compiles it in
	// each process.
	CompilationCacheDir string
}

// Runtime runs webhook handlers. It owns its watigo engine, apart from the
// particles'. It is safe for concurrent use.
type Runtime struct {
	engine      *watigo.Engine
	callTimeout time.Duration

	js *scriptRuntime
	// checking lets one ValidateHandlerCode check run at a time.
	checking *semaphore.Weighted

	// scripts are javascript handler scripts, by their digest.
	scripts *lru.Cache[string, []byte]
}

// NewRuntime builds a Runtime. Close releases it.
func NewRuntime(ctx context.Context, opts RuntimeOptions) (*Runtime, error) {
	var engineOpts []watigo.EngineOption
	if opts.CompilationCacheDir != "" {
		engineOpts = append(engineOpts, watigo.WithCache(cache.Dir(opts.CompilationCacheDir)))
	}
	engine, err := watigo.NewEngine(engineOpts...)
	if err != nil {
		return nil, fmt.Errorf("webhook engine: %w", err)
	}
	scripts, err := lru.New[string, []byte](scriptCacheSize)
	if err != nil {
		engine.Close()
		return nil, err
	}
	return &Runtime{
		engine:      engine,
		callTimeout: opts.CallTimeout,
		js:          &scriptRuntime{engine: engine, compressed: jsRuntimeZstd},
		checking:    semaphore.NewWeighted(1),
		scripts:     scripts,
	}, nil
}

// Close releases the compiled runtime and the engine. No call may be
// running.
func (rt *Runtime) Close(ctx context.Context) error {
	return errors.Join(rt.js.close(), rt.engine.Close())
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
	inst, err := rt.js.newInstance(ctx, io.Discard)
	if err != nil {
		return err
	}
	defer inst.close()
	ctx, cancel := rt.withCallTimeout(ctx)
	defer cancel()
	err = inst.script.CheckScript(ctx, string(source))
	if checkErr, ok := errors.AsType[component.Error[string]](err); ok {
		return errors.New(truncateText(checkErr.Value, maxHandlerOutputBytes))
	}
	if err != nil {
		return fmt.Errorf("check webhook handler script: %w", err)
	}
	return nil
}

func (rt *Runtime) withCallTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if rt.callTimeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, rt.callTimeout)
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

// typesHosts holds each store's typesHost.
var typesHosts = watigo.NewLocal[typesHost](nil)

// typesHost implements the types interface's functions for one instance.
// The request and config resources are implemented by requestResource and
// configResource.
type typesHost struct {
	// output is the handler's output log.
	output io.Writer
}

func (th *typesHost) Log(ctx context.Context, destination types.LogStream, message string) {
	io.WriteString(th.output, message)
}

func (th *typesHost) UnixTimeMicros(ctx context.Context) uint64 {
	return uint64(time.Now().UnixMicro())
}

func (th *typesHost) RandomBytes(ctx context.Context, length uint32) []uint8 {
	if length > maxRandomBytes {
		panic(fmt.Errorf("random-bytes asked for %d bytes, more than %d", length, maxRandomBytes))
	}
	bytes := make([]uint8, length)
	rand.Read(bytes)
	return bytes
}
