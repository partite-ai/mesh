package particle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/workspace"
	kvpkg "github.com/partite-ai/particles/kv"
	kvmem "github.com/partite-ai/particles/kv/memory"
	prt "github.com/partite-ai/particles/runtime"
)

// URLScheme is the URL scheme used by particle tools.
//
// Tool URLs look like:
//
//	particle://{installed_particle_id}/{tool_name}
const URLScheme = "particle"

// ToolExecutor handles tool requests on the particle:// scheme. It
// resolves the active version for the installed particle, looks up the
// install's workspace bindings, constructs a fresh *runtime.Particle,
// and invokes the tool.
type ToolExecutor struct {
	svc *Service
}

func NewToolExecutor(svc *Service) *ToolExecutor {
	return &ToolExecutor{svc: svc}
}

// HandleToolRequest implements externaltool.ToolExecutor.
func (e *ToolExecutor) HandleToolRequest(ctx context.Context, req *externaltool.CallRequest) error {
	if req.ToolURL == nil || req.ToolURL.Scheme != URLScheme {
		return fmt.Errorf("particle executor: unexpected scheme %q", schemeOrEmpty(req.ToolURL))
	}

	installedID, err := installedIDFromURL(req.ToolURL)
	if err != nil {
		return fmt.Errorf("particle executor: %w", err)
	}
	if len(req.ToolURL.Path) < 2 {
		return fmt.Errorf("particle executor: missing tool name in %s", req.ToolURL)
	}
	toolName := req.ToolURL.Path[1:] // drop leading "/"

	loaded, err := e.svc.loader.Load(ctx, installedID)
	if err != nil {
		return fmt.Errorf("particle executor: load particle: %w", err)
	}
	if loaded == nil {
		return e.replyError(req, "installed particle not found")
	}
	if loaded.Manifest == nil {
		return fmt.Errorf("particle executor: loader returned nil manifest for %s", installedID)
	}
	fsys := loaded.FS

	// The runtime resolves each credential name on-demand at HTTP-policy
	// time via Store.ConfiguredMethod(name) — no pre-selected method needs
	// to be threaded through NewParticle.
	credStore := e.svc.credFactory.Scoped(installedID)

	access := workspace.AccessContext{}
	if req.Conversation != nil {
		access.ConversationID = req.Conversation.ID()
	}

	kvStore, mounts, err := e.resolveWorkspace(ctx, installedID, loaded.Manifest, access)
	if err != nil {
		return fmt.Errorf("particle executor: %w", err)
	}

	p, err := e.svc.rt.NewParticle(ctx, fsys, credStore, kvStore, mounts, prt.WithLog(forwardParticleLog))
	if err != nil {
		return fmt.Errorf("particle executor: NewParticle: %w", err)
	}
	defer p.Close(ctx)

	argsJSON, err := json.Marshal(req.Input)
	if err != nil {
		return fmt.Errorf("particle executor: marshal input: %w", err)
	}

	var callOpts []prt.CallOption
	if e.svc.toolCallTimeout > 0 {
		// CPU budget meters wasm-side execution only; time spent in host
		// calls (HTTP, KV, OAuth refresh) is paused out. With the engine
		// built with CloseOnContextDone, a pure-wasm tight loop is
		// halted mid-instruction when the budget trips.
		callOpts = append(callOpts, prt.WithCPUBudget(e.svc.toolCallTimeout))
	}

	out, err := p.CallTool(ctx, toolName, argsJSON, callOpts...)
	if err != nil {
		var te *prt.ToolError
		if errors.As(err, &te) {
			return req.Replier.Reply(&externaltool.CallResponse{
				Output:  []any{serializable.VString(te.Error())},
				IsError: true,
			})
		}
		if prt.IsBudgetExceeded(err) {
			return req.Replier.Reply(&externaltool.CallResponse{
				Output:  []any{serializable.VString(fmt.Sprintf("particle tool exceeded CPU budget: %v", err))},
				IsError: true,
			})
		}
		return fmt.Errorf("particle executor: CallTool: %w", err)
	}

	var output []any
	if len(out) > 0 {
		v, err := serializable.ReadJSON(bytes.NewReader(out))
		if err != nil {
			return req.Replier.Reply(&externaltool.CallResponse{
				Output:  []any{serializable.VString(fmt.Sprintf("particle tool returned invalid JSON: %v", err))},
				IsError: true,
			})
		}
		if v != nil {
			output = []any{v}
		}
	}
	return req.Replier.Reply(&externaltool.CallResponse{Output: output})
}

// resolveWorkspace the install's mount wiring, loads every
// referenced workspace in one batch, and returns the kv.Store + mount
// map ready for runtime.NewParticle. The KV side is gated on the
// manifest: when KV is granted, the install must have a binding and
// the executor errors if it doesn't; when KV is not granted, the
// install must NOT have a binding (validation rejects that earlier)
// and the executor passes an ephemeral in-memory KV that the runtime
// expects but the wasm guest can't reach (the runtime wires the
// denied trap based on the manifest).
func (e *ToolExecutor) resolveWorkspace(ctx context.Context, installedID ID, manifest *prt.Manifest, access workspace.AccessContext) (kvStore kvpkg.Store, mounts map[string]fs.FS, err error) {
	ipm, err := e.svc.installedParticleMounts.Resolve(ctx, installedID)
	if err != nil {
		return nil, nil, fmt.Errorf("installed particle mounts %v: %w", installedID, err)
	}
	if ipm == nil {
		return nil, nil, fmt.Errorf("install %v has no mounts", installedID)
	}

	wantKV := manifest != nil && manifest.Capabilities.KVGranted()
	if wantKV && !ipm.KVWorkspaceID.IsSet() {
		return nil, nil, fmt.Errorf("install %v: manifest grants KV but the install has no kv workspace binding", installedID)
	}

	ids := make([]configuration.WorkspaceID, 0, 1+len(ipm.Mounts))
	if wantKV {
		ids = append(ids, ipm.KVWorkspaceID.Value())
	}
	for _, m := range ipm.Mounts {
		ids = append(ids, m.WorkspaceID)
	}
	loaded, err := e.svc.workspace.LoadMany(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("load workspaces: %w", err)
	}

	if wantKV {
		kvID := ipm.KVWorkspaceID.Value()
		kvDS, ok := loaded[kvID]
		if !ok {
			return nil, nil, fmt.Errorf("kv workspace %v not found", kvID)
		}
		kvStore, err = kvDS.KV(access)
		if err != nil {
			return nil, nil, fmt.Errorf("kv workspace %v: %w", kvID, err)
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
		ds, ok := loaded[m.WorkspaceID]
		if !ok {
			return nil, nil, fmt.Errorf("mount %q workspace %v not found", m.MountName, m.WorkspaceID)
		}
		fsys, err := ds.FS(ctx, access)
		if err != nil {
			return nil, nil, fmt.Errorf("mount %q workspace %v: %w", m.MountName, m.WorkspaceID, err)
		}
		mounts[m.MountName] = fsys
	}
	return kvStore, mounts, nil
}

func (e *ToolExecutor) replyError(req *externaltool.CallRequest, msg string) error {
	return req.Replier.Reply(&externaltool.CallResponse{
		Output:  []any{serializable.VString(msg)},
		IsError: true,
	})
}

// installedIDFromURL reads the opaque installed-particle ID off the URL host.
func installedIDFromURL(u *url.URL) (ID, error) {
	host, err := url.PathUnescape(u.Host)
	if err != nil {
		return "", fmt.Errorf("invalid installed_particle_id %q: %w", u.Host, err)
	}
	if host == "" {
		return "", fmt.Errorf("missing installed_particle_id in %s", u)
	}
	return ID(host), nil
}

func schemeOrEmpty(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.Scheme
}
