package particle

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/workspace"
	creds "github.com/partite-ai/particles/credentials"
	kvpkg "github.com/partite-ai/particles/kv"
	prt "github.com/partite-ai/particles/runtime"
	"github.com/partite-ai/wacogo"
)

// CredStoreFactory produces a per-install creds.Store. Mesh has multiple
// installs per manifest name; the upstream creds.Store is install-scoped, so
// the factory is what mesh exposes externally and the only thing that knows
// how to map a particle install ID to its bound Store.
type CredStoreFactory interface {
	Scoped(installedID ID) creds.Store
}

// forwardParticleLog routes a wasi:logging/log call from a running particle
// into mesh's slog-backed logger. The level enum maps onto slog severities
// (trace → Debug-4, critical → Error+4 so they survive level filters).
// The guest-supplied `scope` is attached as a structured attribute.
func forwardParticleLog(ctx context.Context, level prt.LogLevel, scope, message string) {
	log.Log(ctx, particleLogLevel(level), message,
		slog.String("source", "particle"),
		slog.String("scope", scope),
	)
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
// The Runtime, credentials Manager, and kv Manager are expensive to construct
// (they load and compile WASM components). The per-call *runtime.Particle
// instantiation is cheap once these singletons exist. Per-install stores are
// produced on the fly by the factories.
type Service struct {
	rt      *prt.Runtime
	credMgr *creds.Manager
	kvMgr   *kvpkg.Manager
	engine  *wacogo.Engine

	credFactory             CredStoreFactory
	workspace               *workspace.Registry
	installedParticleMounts InstalledParticleMountsResolver

	loader Loader

	toolCallTimeout time.Duration
}

// ServiceConfig configures Service construction.
type ServiceConfig struct {
	// Engine is the wacogo runtime used by particle. Required; the caller
	// retains ownership and is responsible for closing it.
	Engine *wacogo.Engine

	// CredStoreFactory produces per-install creds.Store views. Required.
	CredStoreFactory CredStoreFactory

	// Workspace opens the KV + FS views for a Workspace row. Required.
	// The executor uses InstalledParticleMountsResolver to look up the
	// install's wiring (kv workspace + mount → workspace map) and
	// resolves each via this registry.
	Workspace *workspace.Registry

	// InstalledParticleMountsResolver supplies the per-install workspace
	// wiring (kv + mounts). Required.
	InstalledParticleMountsResolver InstalledParticleMountsResolver

	// Loader resolves an installed-particle ID to the manifest + bytes
	// needed to enumerate and execute tools. Local mode walks the local
	// SQLite (install → active artifact → manifest/bytes); cloud mode
	// hits HTTP endpoints on the cloud. The runtime never inspects the
	// IDs and never sees the install/artifact split.
	Loader Loader

	// OAuthRefresher performs OAuth 2.0 token refresh. nil → upstream
	// HTTPRefresher with http.DefaultClient.
	OAuthRefresher creds.OAuthRefresher

	// ToolCallTimeout bounds the wasm-side wall-clock time of one tool
	// dispatch. Passed to runtime.CallTool as runtime.WithCPUBudget; time
	// spent inside host calls (HTTP, KV, OAuth refresh) is paused out.
	// Combined with the engine's CloseOnContextDone, a runaway pure-wasm
	// loop is terminated mid-instruction when the budget is exhausted.
	//
	// Zero disables metering.
	ToolCallTimeout time.Duration
}

func NewService(ctx context.Context, cfg ServiceConfig) (*Service, error) {
	if cfg.Engine == nil {
		return nil, fmt.Errorf("particle: NewService: Engine is required")
	}
	if cfg.CredStoreFactory == nil {
		return nil, fmt.Errorf("particle: NewService: CredStoreFactory is required")
	}
	if cfg.Workspace == nil {
		return nil, fmt.Errorf("particle: NewService: Workspace is required")
	}
	if cfg.InstalledParticleMountsResolver == nil {
		return nil, fmt.Errorf("particle: NewService: InstalledParticleMountsResolver is required")
	}

	credMgr, err := creds.NewManager(ctx, creds.ManagerConfig{
		Engine:    cfg.Engine,
		Refresher: cfg.OAuthRefresher,
	})
	if err != nil {
		return nil, fmt.Errorf("particle: credentials manager: %w", err)
	}

	kvMgr, err := kvpkg.NewManager(ctx, kvpkg.ManagerConfig{
		Engine: cfg.Engine,
	})
	if err != nil {
		return nil, fmt.Errorf("particle: kv manager: %w", err)
	}

	rt, err := prt.New(ctx, prt.Config{
		Engine:      cfg.Engine,
		Credentials: credMgr,
		KV:          kvMgr,
	})
	if err != nil {
		return nil, fmt.Errorf("particle: runtime: %w", err)
	}

	return &Service{
		rt:                      rt,
		credMgr:                 credMgr,
		kvMgr:                   kvMgr,
		engine:                  cfg.Engine,
		credFactory:             cfg.CredStoreFactory,
		workspace:               cfg.Workspace,
		installedParticleMounts: cfg.InstalledParticleMountsResolver,
		loader:                  cfg.Loader,
		toolCallTimeout:         cfg.ToolCallTimeout,
	}, nil
}

// Close releases the runtime and credentials manager. The Engine is not
// closed here — the caller owns that singleton.
func (s *Service) Close(ctx context.Context) error {
	if s.rt != nil {
		_ = s.rt.Close(ctx)
	}
	if s.credMgr != nil {
		_ = s.credMgr.Close(ctx)
	}
	return nil
}

// Runtime returns the underlying *runtime.Runtime so the executor can call
// NewParticle directly.
func (s *Service) Runtime() *prt.Runtime { return s.rt }

// CredFactory returns the per-install credentials.Store factory so callers
// outside this package (e.g. the GraphQL resolver's install-setup path) can
// obtain a scoped store without going through tool dispatch.
func (s *Service) CredFactory() CredStoreFactory { return s.credFactory }
