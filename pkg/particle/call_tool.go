package particle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	filestoredisk "github.com/partite-ai/mesh/pkg/filestore/disk"
	"github.com/partite-ai/mesh/pkg/workspace"
	kvpkg "github.com/partite-ai/particles/kv"
	kvmem "github.com/partite-ai/particles/kv/memory"
	"github.com/partite-ai/particles/quotafs"
	prt "github.com/partite-ai/particles/runtime"
)

// ErrInstallNotFound reports an installed particle that is not there. A caller
// answering someone who named it wants to say so, rather than report a failure of
// its own.
var ErrInstallNotFound = errors.New("installed particle not found")

// A PreparedCall is a call to a particle's tool with its artifact loaded and
// its workspaces resolved, ready for a Runner to make.
type PreparedCall struct {
	InstalledID ID
	Loaded      *Loaded
	ToolName    string
	// Arguments are the tool's arguments, in JSON.
	Arguments []byte
	Access    workspace.AccessContext
	// Mounts are the workspaces the particle's files are in, by mount name.
	Mounts map[string]*workspace.Workspace
	// KVWorkspace is the workspace the particle's KV is in, or nil when its
	// manifest doesn't grant KV.
	KVWorkspace *workspace.Workspace
	// Trial is set for a call with no conversation behind it. Its
	// conversation-scoped workspaces are temporary: they start empty, hold
	// at most TrialKVMaxBytes of KV and TrialFilesMaxBytes of files, and are
	// gone when the call ends.
	Trial bool

	service *Service
	kvStore kvpkg.Store
}

// PrepareCall loads what a call to a particle's tool needs: the particle's
// artifact, and the workspaces it is given. It reads configuration only, and it
// runs in a transaction. A missing install is ErrInstallNotFound.
func (s *Service) PrepareCall(
	ctx context.Context,
	installedID ID,
	toolName string,
	argsJSON []byte,
	access workspace.AccessContext,
) (*PreparedCall, error) {
	return s.prepareCall(ctx, installedID, toolName, argsJSON, access, false)
}

// PrepareTrialCall is PrepareCall for a call with no conversation behind it,
// such as an operator trying a tool. Its conversation-scoped workspaces are
// temporary: KV in memory, and files in a directory that is removed when the
// call ends. Its globally scoped workspaces are the real ones.
func (s *Service) PrepareTrialCall(
	ctx context.Context,
	installedID ID,
	toolName string,
	argsJSON []byte,
) (*PreparedCall, error) {
	return s.prepareCall(ctx, installedID, toolName, argsJSON, workspace.AccessContext{}, true)
}

func (s *Service) prepareCall(
	ctx context.Context,
	installedID ID,
	toolName string,
	argsJSON []byte,
	access workspace.AccessContext,
	trial bool,
) (*PreparedCall, error) {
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

	kvStore, kvWorkspace, mounts, err := s.resolveWorkspace(ctx, installedID, loaded.Manifest, access, trial)
	if err != nil {
		return nil, fmt.Errorf("particle call tool: %w", err)
	}
	return &PreparedCall{
		InstalledID: installedID,
		Loaded:      loaded,
		ToolName:    toolName,
		Arguments:   argsJSON,
		Access:      access,
		Mounts:      mounts,
		KVWorkspace: kvWorkspace,
		Trial:       trial,
		service:     s,
		kvStore:     kvStore,
	}, nil
}

// Run runs the tool in this process. It runs with no transaction open: each
// operation on the particle's KV runs in a transaction of its own on db.
//
// The return values discriminate three outcomes:
//
//   - (out, nil, nil): the tool ran and produced out, which is JSON or empty.
//   - (nil, failure, nil): the tool ran and did not succeed, either because it
//     returned an error or because it exhausted its CPU budget. This is a result
//     and the message belongs to the caller who asked for the call.
//   - (nil, nil, err): a mesh-side failure. Nothing was run.
func (c *PreparedCall) Run(ctx context.Context, db *tx.DB) (out []byte, failure error, err error) {
	s := c.service
	credStore := NewCredentialStore(s.credentials, c.InstalledID)
	kvStore := &kvInOwnTransactions{db: db, store: c.kvStore}

	mounts, closeMounts, err := c.openMounts(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("particle call tool: %w", err)
	}
	defer closeMounts()

	files, closeFiles, err := c.Loaded.OpenFiles(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("particle call tool: open the particle's files: %w", err)
	}
	defer closeFiles.Close()

	callLog := &CallLog{}
	defer callLog.Close(ctx)
	p, err := s.rt.NewParticle(ctx, files, credStore, kvStore, mounts, prt.WithLog(callLog.Forward), prt.WithHTTPClient(s.particleHTTPClient))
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

	out, err = p.CallTool(ctx, c.ToolName, c.Arguments, callOpts...)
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

// A trial's conversation-scoped workspaces hold at most these, so a trial
// cannot fill the memory or disk of whatever runs it.
const (
	TrialKVMaxBytes    = 1 << 20
	TrialFilesMaxBytes = 16 << 20
)

// openMounts opens the files of the call's workspaces, by mount name, and
// returns the func that closes them. A trial's conversation-scoped workspaces
// are opened in a temporary directory, which closing removes.
func (c *PreparedCall) openMounts(ctx context.Context) (map[string]fs.FS, func(), error) {
	var closers []func() error
	closeAll := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			_ = closers[i]()
		}
	}
	mounts := make(map[string]fs.FS, len(c.Mounts))
	var trialFiles *filestoredisk.Backend
	for name, wsp := range c.Mounts {
		var fsys filestore.FS
		var err error
		if c.Trial && wsp.Scope == configuration.WorkspaceScopeConversation {
			if trialFiles == nil {
				dir, err := os.MkdirTemp("", "particle-trial-")
				if err != nil {
					closeAll()
					return nil, nil, fmt.Errorf("make the trial's files: %w", err)
				}
				closers = append(closers, func() error { return os.RemoveAll(dir) })
				if trialFiles, err = filestoredisk.New(dir); err != nil {
					closeAll()
					return nil, nil, fmt.Errorf("make the trial's files: %w", err)
				}
				closers = append(closers, trialFiles.Close)
			}
			if fsys, err = trialFiles.Open(ctx, filestore.Namespace{name}); err == nil {
				closers = append(closers, fsys.Close)
				mounts[name], err = quotafs.New(fsys, TrialFilesMaxBytes)
			}
		} else if fsys, err = wsp.FS(ctx, c.Access); err == nil {
			closers = append(closers, fsys.Close)
			mounts[name] = fsys
		}
		if err != nil {
			closeAll()
			return nil, nil, fmt.Errorf("mount %q workspace %q: %w", name, wsp.Name, err)
		}
	}
	return mounts, closeAll, nil
}

// resolveWorkspace looks up the install's mount wiring and returns the
// kv.Store for runtime.NewParticle, the workspace it is in, and the
// workspaces to mount. The KV side is
// gated on the manifest: when KV is granted, the install must have a
// binding and the executor errors if it doesn't; when KV is not granted,
// the install must NOT have a binding (validation rejects that earlier)
// and the executor passes an ephemeral in-memory KV that the runtime
// expects but the wasm guest can't reach (the runtime wires the denied
// trap based on the manifest).
func (s *Service) resolveWorkspace(ctx context.Context, installedID ID, manifest *prt.Manifest, access workspace.AccessContext, trial bool) (kvStore kvpkg.Store, kvWorkspace *workspace.Workspace, mounts map[string]*workspace.Workspace, err error) {
	ipm, err := s.installedParticleMounts.Resolve(ctx, installedID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("installed particle mounts %v: %w", installedID, err)
	}
	if ipm == nil {
		return nil, nil, nil, fmt.Errorf("install %v has no mounts", installedID)
	}

	wantKV := manifest != nil && manifest.Capabilities.KVGranted()
	if wantKV && ipm.KVWorkspace == nil {
		return nil, nil, nil, fmt.Errorf("install %v: manifest grants KV but the install has no kv workspace binding", installedID)
	}
	if wantKV {
		kvWorkspace = ipm.KVWorkspace
	}

	switch {
	case wantKV && trial && ipm.KVWorkspace.Scope == configuration.WorkspaceScopeConversation:
		trialKV := kvmem.New()
		trialKV.QuotaBytes = TrialKVMaxBytes
		kvStore = trialKV.Scoped("trial")
	case wantKV:
		kvStore, err = ipm.KVWorkspace.KV(access)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("kv workspace %q: %w", ipm.KVWorkspace.Name, err)
		}
	default:
		// Manifest doesn't grant KV; the upstream runtime wires the
		// denied trap based on the manifest, but NewParticle still
		// requires a non-nil kv.Store argument. An ephemeral
		// in-memory KV is the cheap-and-correct stand-in — nothing
		// reaches it from the guest side.
		kvStore = kvmem.New().Scoped("denied")
	}

	if len(ipm.Mounts) == 0 {
		return kvStore, kvWorkspace, nil, nil
	}
	mounts = make(map[string]*workspace.Workspace, len(ipm.Mounts))
	for _, m := range ipm.Mounts {
		mounts[m.MountName] = m.Workspace
	}
	return kvStore, kvWorkspace, mounts, nil
}
