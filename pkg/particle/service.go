package particle

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/log"
	creds "github.com/partite-ai/particles/credentials"
	prt "github.com/partite-ai/particles/runtime"
	"github.com/partite-ai/watigo"
)

// A call's particle forwards at most maxParticleLogLines lines, or
// maxParticleLogBytes bytes, of its log to mesh's log, each cut at
// maxParticleLogMessageBytes. The rest are dropped and counted.
const (
	maxParticleLogLines        = 1000
	maxParticleLogBytes        = 256 << 10
	maxParticleLogMessageBytes = 4 << 10
)

// A CallLog forwards the wasi:logging/log calls of one call's particle to
// mesh's log, within the budget above. Forward is its runtime.LogCallback;
// Close logs how many lines the budget dropped.
type CallLog struct {
	mu      sync.Mutex
	lines   int
	bytes   int
	dropped int
}

// Forward logs a particle's log line. The level enum maps onto slog
// severities (trace → Debug-4, critical → Error+4 so they survive level
// filters). The guest-supplied `scope` is attached as a structured attribute.
func (l *CallLog) Forward(ctx context.Context, level prt.LogLevel, scope, message string) {
	if len(message) > maxParticleLogMessageBytes {
		message = strings.ToValidUTF8(message[:maxParticleLogMessageBytes], "") + " [cut]"
	}
	l.mu.Lock()
	if l.lines >= maxParticleLogLines || l.bytes+len(message) > maxParticleLogBytes {
		l.dropped++
		l.mu.Unlock()
		return
	}
	l.lines++
	l.bytes += len(message)
	l.mu.Unlock()
	log.Log(ctx, particleLogLevel(level), message,
		slog.String("source", "particle"),
		slog.String("scope", scope),
	)
}

// Close logs how many of the particle's log lines the budget dropped, if any.
func (l *CallLog) Close(ctx context.Context) {
	l.mu.Lock()
	dropped := l.dropped
	l.mu.Unlock()
	if dropped > 0 {
		log.Warn(ctx, "a particle logged past its budget; the rest of its lines were dropped",
			slog.String("source", "particle"), slog.Int("dropped", dropped))
	}
}

func particleLogLevel(l prt.LogLevel) log.Level {
	switch l {
	case prt.LogLevelTrace:
		return log.LevelDebug - 4
	case prt.LogLevelDebug:
		return log.LevelDebug
	case prt.LogLevelInfo:
		return log.LevelInfo
	case prt.LogLevelWarn:
		return log.LevelWarn
	case prt.LogLevelError:
		return log.LevelError
	case prt.LogLevelCritical:
		return log.LevelError + 4
	}
	return log.LevelInfo
}

// Service owns the per-server singletons needed to run particles. Construct
// once in cmd/server; pass to the ToolExecutor, AgentToolsProvider, and the
// GraphQL Resolver.
//
// The Runtime compiles each language runtime once, on first use. The per-call
// *runtime.Particle instantiation is cheap after that. Per-install stores are
// produced on the fly by the factories.
type Service struct {
	rt *prt.Runtime

	credentials             credential.Service
	installedParticleMounts InstalledParticleMountsResolver

	loader Loader

	toolCallTimeout time.Duration
	transport       http.RoundTripper
}

// ServiceConfig configures Service construction.
type ServiceConfig struct {
	// Engine compiles and runs the particles. Required; the caller
	// retains ownership and is responsible for closing it.
	Engine *watigo.Engine

	// CacheDir is the directory compiled particle code is kept in, so a
	// restart doesn't compile the language runtimes again. Empty compiles
	// in every process.
	CacheDir string

	// MemoryLimit caps each particle's linear memory, in bytes. Zero is
	// watigo's default.
	MemoryLimit uint64

	// Credentials holds the particles' credentials. Required.
	Credentials credential.Service

	// InstalledParticleMountsResolver supplies the per-install workspace
	// wiring (kv workspace + mount → workspace map), with each workspace
	// ready to open. Required.
	InstalledParticleMountsResolver InstalledParticleMountsResolver

	// Loader resolves an installed-particle ID to the manifest + bytes
	// needed to enumerate and execute tools. Local mode walks the local
	// SQLite (install → active artifact → manifest/bytes); cloud mode
	// hits HTTP endpoints on the cloud. The runtime never inspects the
	// IDs and never sees the install/artifact split.
	Loader Loader

	// ToolCallTimeout bounds the wasm-side wall-clock time of one tool
	// dispatch. Passed to runtime.CallTool as runtime.WithCPUBudget; time
	// spent inside host calls (HTTP, KV, OAuth refresh) is paused out.
	// A runaway pure-wasm loop is stopped mid-instruction when the budget
	// is exhausted.
	//
	// Zero disables metering.
	ToolCallTimeout time.Duration

	// Transport makes the particles' outbound HTTP requests, after the
	// manifest's allowed hosts are checked. Nil uses http.DefaultTransport.
	// The particle's uploader writes the manifest, so a deployment shared
	// by several users passes one that keeps requests away from internal
	// addresses.
	Transport http.RoundTripper
}

func NewService(ctx context.Context, cfg ServiceConfig) (*Service, error) {
	if cfg.Engine == nil {
		return nil, fmt.Errorf("particle: NewService: Engine is required")
	}
	if cfg.Credentials == nil {
		return nil, fmt.Errorf("particle: NewService: Credentials is required")
	}
	if cfg.InstalledParticleMountsResolver == nil {
		return nil, fmt.Errorf("particle: NewService: InstalledParticleMountsResolver is required")
	}

	rt, err := prt.New(prt.Config{
		Engine:   cfg.Engine,
		CacheDir: cfg.CacheDir,
		Credentials: creds.NewManager(creds.ManagerConfig{
			Refresher: &credentialRefresher{service: cfg.Credentials, anyInstall: true},
		}),
		MemoryLimit: cfg.MemoryLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("particle: runtime: %w", err)
	}

	return &Service{
		rt:                      rt,
		credentials:             cfg.Credentials,
		installedParticleMounts: cfg.InstalledParticleMountsResolver,
		loader:                  cfg.Loader,
		toolCallTimeout:         cfg.ToolCallTimeout,
		transport:               cfg.Transport,
	}, nil
}

// particleHTTPClient builds the client that makes a particle's HTTP requests.
// It checks each redirect against the manifest's allowed hosts, as the
// runtime's own client does.
func (s *Service) particleHTTPClient(policy *prt.HTTPPolicy) prt.HTTPDoer {
	return &http.Client{Transport: s.transport, CheckRedirect: policy.CheckRedirect}
}

// Close releases the runtime. No call may be running. The Engine is not
// closed here — the caller owns that singleton.
func (s *Service) Close(ctx context.Context) error {
	if s.rt != nil {
		_ = s.rt.Close()
	}
	return nil
}

// Runtime returns the underlying *runtime.Runtime so the executor can call
// NewParticle directly.
func (s *Service) Runtime() *prt.Runtime { return s.rt }
