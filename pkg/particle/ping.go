package particle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"testing/fstest"

	kvmem "github.com/partite-ai/particles/kv/memory"
	prt "github.com/partite-ai/particles/runtime"
)

// A PreparedPing is a health check of an installed particle with its active
// artifact loaded, ready to run.
type PreparedPing struct {
	InstalledID ID
	Loaded      *Loaded

	service *Service
}

// PreparePing loads the installed particle's active artifact. It reads
// configuration only, and it runs in a transaction.
func (s *Service) PreparePing(ctx context.Context, installedID ID) (*PreparedPing, error) {
	loaded, err := s.loader.Load(ctx, installedID)
	if err != nil {
		return nil, fmt.Errorf("particle ping: load particle: %w", err)
	}
	if loaded == nil {
		return nil, fmt.Errorf("particle ping: installed particle not found")
	}
	return &PreparedPing{InstalledID: installedID, Loaded: loaded, service: s}, nil
}

// Run invokes the particle's health-check handler in this process. It runs
// with no transaction open. The return values discriminate three outcomes:
//
//   - (*PingResult, nil, nil): the particle declared a ping handler and it
//     returned the carried status / message / details.
//   - (nil, *HealthError, nil): the particle didn't declare ping
//     (HealthError.NotImplemented == true) or its handler errored
//     (HealthError.Message carries the reason).
//   - (nil, nil, err): mesh-side failure: the runtime would not start the
//     particle. The caller should bubble this up as a transport error.
//
// Run uses an ephemeral in-memory KV, and an empty file system for each
// mount the particle requires — the handler is a health probe, not
// user-state code; per-install workspace bindings are out of scope for the
// lifecycle check.
func (pp *PreparedPing) Run(ctx context.Context) (*prt.PingResult, *prt.HealthError, error) {
	s, loaded := pp.service, pp.Loaded
	credStore := NewCredentialStore(s.credentials, pp.InstalledID)
	kvStore := kvmem.New().Scoped("ping")

	var mounts map[string]fs.FS
	if loaded.Manifest != nil {
		for name, decl := range loaded.Manifest.Capabilities.Filesystem.Mounts {
			if decl.Required {
				if mounts == nil {
					mounts = map[string]fs.FS{}
				}
				mounts[name] = fstest.MapFS{}
			}
		}
	}

	files, closeFiles, err := loaded.OpenFiles(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("particle ping: open the particle's files: %w", err)
	}
	defer closeFiles.Close()

	callLog := &CallLog{}
	defer callLog.Close(ctx)
	p, err := s.rt.NewParticle(ctx, files, credStore, kvStore, mounts, prt.WithLog(callLog.Forward), prt.WithHTTPClient(s.particleHTTPClient))
	if err != nil {
		return nil, nil, fmt.Errorf("particle ping: NewParticle: %w", err)
	}
	defer p.Close(ctx)

	var callOpts []prt.CallOption
	if s.toolCallTimeout > 0 {
		callOpts = append(callOpts, prt.WithCPUBudget(s.toolCallTimeout))
	}

	pr, err := p.Ping(ctx, callOpts...)
	if err != nil {
		var he *prt.HealthError
		if errors.As(err, &he) {
			return nil, he, nil
		}
		return nil, nil, fmt.Errorf("particle ping: %w", err)
	}
	return pr, nil, nil
}
