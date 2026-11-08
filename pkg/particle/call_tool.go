package particle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	creds "github.com/partite-ai/particles/credentials"

	"github.com/partite-ai/mesh/pkg/workspace"
	kvpkg "github.com/partite-ai/particles/kv"
	kvmem "github.com/partite-ai/particles/kv/memory"
	prt "github.com/partite-ai/particles/runtime"
)

// ErrInstallNotFound reports an installed particle that is not there. A caller
// answering someone who named it wants to say so, rather than report a failure of
// its own.
var ErrInstallNotFound = errors.New("installed particle not found")

// CallTool runs one of an installed particle's tools.
//
// The return values discriminate three outcomes, the same way Ping does:
//
//   - (out, nil, nil): the tool ran and produced out, which is JSON or empty.
//   - (nil, failure, nil): the tool ran and did not succeed, either because it
//     returned an error or because it exhausted its CPU budget. This is a result
//     and the message belongs to the caller who asked for the call.
//   - (nil, nil, err): a mesh-side failure — the install is missing, the artifact
//     will not load, a workspace binding is wrong. Nothing was run.
func (s *Service) CallTool(
	ctx context.Context,
	installedID ID,
	toolName string,
	argsJSON []byte,
	access workspace.AccessContext,
) (out []byte, failure error, err error) {
	call, err := s.prepareCall(ctx, installedID, toolName, argsJSON, access)
	if err != nil {
		return nil, nil, err
	}
	return call.run(ctx, call.credentials(), call.kv())
}

// A preparedCall is a call to a particle's tool with its artifact loaded and
// its workspaces resolved, ready to run.
type preparedCall struct {
	service     *Service
	installedID ID
	loaded      *Loaded
	kvStore     kvpkg.Store
	mounts      map[string]fs.FS
	toolName    string
	argsJSON    []byte
}

// prepareCall loads what a call to a particle's tool needs: the particle's
// artifact, and the workspaces it is given. It reads configuration only.
func (s *Service) prepareCall(
	ctx context.Context,
	installedID ID,
	toolName string,
	argsJSON []byte,
	access workspace.AccessContext,
) (*preparedCall, error) {
	loaded, err := s.loader.Load(ctx, installedID)
	if err != nil {
		return nil, fmt.Errorf("particle call tool: load particle: %w", err)
	}
	if loaded == nil {
		return nil, fmt.Errorf("particle call tool: %w", ErrInstallNotFound)
	}
	if loaded.Manifest == nil {
		return nil, fmt.Errorf("particle call tool: loader returned nil manifest for %s", installedID)
	}

	kvStore, mounts, err := s.resolveWorkspace(ctx, installedID, loaded.Manifest, access)
	if err != nil {
		return nil, fmt.Errorf("particle call tool: %w", err)
	}
	return &preparedCall{
		service:     s,
		installedID: installedID,
		loaded:      loaded,
		kvStore:     kvStore,
		mounts:      mounts,
		toolName:    toolName,
		argsJSON:    argsJSON,
	}, nil
}

// credentials is the store of the particle's credentials.
func (c *preparedCall) credentials() creds.Store {
	return NewCredentialStore(c.service.credentials, c.installedID)
}

// kv is the particle's KV store. Its operations run in the caller's
// transaction.
func (c *preparedCall) kv() kvpkg.Store {
	return c.kvStore
}

// run runs the tool with the particle's credentials in credStore and its KV
// in kvStore. Its return values discriminate the outcomes the way CallTool's
// do.
func (c *preparedCall) run(ctx context.Context, credStore creds.Store, kvStore kvpkg.Store) (out []byte, failure error, err error) {
	s := c.service

	p, err := s.rt.NewParticle(ctx, c.loaded.FS, credStore, kvStore, c.mounts, prt.WithLog(forwardParticleLog), prt.WithHTTPClient(s.particleHTTPClient))
	if err != nil {
		return nil, nil, fmt.Errorf("particle call tool: NewParticle: %w", err)
	}
	defer p.Close(ctx)

	var callOpts []prt.CallOption
	if s.toolCallTimeout > 0 {
		// CPU budget meters wasm-side execution only; time spent in host calls
		// (HTTP, KV, OAuth refresh) is paused out. With the engine built with
		// CloseOnContextDone, a pure-wasm tight loop is halted mid-instruction when
		// the budget trips.
		callOpts = append(callOpts, prt.WithCPUBudget(s.toolCallTimeout))
	}

	out, err = p.CallTool(ctx, c.toolName, c.argsJSON, callOpts...)
	if err != nil {
		var toolErr *prt.ToolError
		if errors.As(err, &toolErr) {
			return nil, toolErr, nil
		}
		if prt.IsBudgetExceeded(err) {
			return nil, fmt.Errorf("particle tool exceeded CPU budget: %w", err), nil
		}
		return nil, nil, fmt.Errorf("particle call tool: %w", err)
	}
	return out, nil, nil
}

// resolveWorkspace looks up the install's mount wiring and returns the
// kv.Store + mount map ready for runtime.NewParticle. The KV side is
// gated on the manifest: when KV is granted, the install must have a
// binding and the executor errors if it doesn't; when KV is not granted,
// the install must NOT have a binding (validation rejects that earlier)
// and the executor passes an ephemeral in-memory KV that the runtime
// expects but the wasm guest can't reach (the runtime wires the denied
// trap based on the manifest).
func (s *Service) resolveWorkspace(ctx context.Context, installedID ID, manifest *prt.Manifest, access workspace.AccessContext) (kvStore kvpkg.Store, mounts map[string]fs.FS, err error) {
	ipm, err := s.installedParticleMounts.Resolve(ctx, installedID)
	if err != nil {
		return nil, nil, fmt.Errorf("installed particle mounts %v: %w", installedID, err)
	}
	if ipm == nil {
		return nil, nil, fmt.Errorf("install %v has no mounts", installedID)
	}

	wantKV := manifest != nil && manifest.Capabilities.KVGranted()
	if wantKV && ipm.KVWorkspace == nil {
		return nil, nil, fmt.Errorf("install %v: manifest grants KV but the install has no kv workspace binding", installedID)
	}

	if wantKV {
		kvStore, err = ipm.KVWorkspace.KV(access)
		if err != nil {
			return nil, nil, fmt.Errorf("kv workspace %q: %w", ipm.KVWorkspace.Name, err)
		}
	} else {
		// Manifest doesn't grant KV; the upstream runtime wires the
		// denied trap based on the manifest, but NewParticle still
		// requires a non-nil kv.Store argument. An ephemeral
		// in-memory KV is the cheap-and-correct stand-in — nothing
		// reaches it from the guest side.
		kvStore = kvmem.New().Scoped("denied")
	}

	if len(ipm.Mounts) == 0 {
		return kvStore, nil, nil
	}
	mounts = make(map[string]fs.FS, len(ipm.Mounts))
	for _, m := range ipm.Mounts {
		fsys, err := m.Workspace.FS(ctx, access)
		if err != nil {
			return nil, nil, fmt.Errorf("mount %q workspace %q: %w", m.MountName, m.Workspace.Name, err)
		}
		mounts[m.MountName] = fsys
	}
	return kvStore, mounts, nil
}
