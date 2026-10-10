package particle

import (
	"context"
	"io/fs"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/workspace"
	prt "github.com/partite-ai/particles/runtime"
)

// ID is the opaque identifier for an installed particle as the runtime sees
// it. The Loader implementation knows how to map it to whatever live state
// backs the install (local SQLite, cloud HTTP API). Mesh's runtime treats
// the value as opaque — it never decodes it and only ever hands it back to
// the loader for resolution. Cloud-mode IDs are encrypted with the cloud's
// IDKey, which the mesh does not hold; local-mode IDs are encrypted with
// the local mesh IDKey.
type ID string

// Loader resolves an installed-particle ID into the metadata + bytes the
// runtime needs to enumerate and execute tools. It is the single facade
// the particle runtime depends on; callers never see the install →
// active-artifact → bytes chain. Local mode walks the local DB; cloud mode
// hits HTTP endpoints on the cloud.
type Loader interface {
	// Manifest returns the parsed manifest of the install's currently
	// active artifact. Used by AgentToolsProvider to enumerate tools
	// without paying the byte-fetch cost. Returns (nil, nil) when the
	// install is not found so callers can skip the slot quietly.
	Manifest(ctx context.Context, id ID) (*prt.Manifest, error)

	// Load returns the manifest plus an unpacked filesystem ready to
	// hand to runtime.NewParticle — used by ToolExecutor and
	// Service.Ping when actually instantiating a particle. Returns
	// (nil, nil) when the install is not found.
	Load(ctx context.Context, id ID) (*Loaded, error)
}

// Loaded is a particle ready for runtime.NewParticle: the parsed manifest
// alongside the filesystem unpacked from the install's active artifact
// bytes.
type Loaded struct {
	Manifest *prt.Manifest
	FS       fs.FS
}

// Association is one installed-particle slot on an agent: which install
// and which tools survive. The runtime treats InstalledParticleID as opaque
// and forwards it to the Loader.
type Association struct {
	InstalledParticleID ID
	ToolFilter          *configuration.InstalledParticleToolFilterSpec
}

// Mount maps one manifest mount name to the workspace whose fs.FS is
// exposed under that mount.
type Mount struct {
	MountName string
	Workspace *workspace.Workspace
}

// InstalledParticleMounts is the per-install workspace wiring the
// executor needs to build the kv.Store + mount map for one tool
// dispatch. KVWorkspace is nil when the install has no KV binding
// — a normal state for particles whose manifest doesn't grant the KV
// capability. The executor consults the loaded manifest to decide
// whether to require the binding or wire an ephemeral in-memory KV.
type InstalledParticleMounts struct {
	KVWorkspace *workspace.Workspace
	Mounts      []Mount
}

// InstalledParticleMountsResolver looks up the workspace wiring for
// an installed particle. Local mode reads the configuration DB; cloud
// mode reads the configuration from the remotestore endpoints and keeps
// the workspaces' data on the mesh.
type InstalledParticleMountsResolver interface {
	Resolve(ctx context.Context, installedID ID) (*InstalledParticleMounts, error)
}
