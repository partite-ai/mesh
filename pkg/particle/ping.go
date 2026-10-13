package particle

import (
	"context"
	"errors"
	"fmt"

	kvmem "github.com/partite-ai/particles/kv/memory"
	prt "github.com/partite-ai/particles/runtime"
)

// Ping invokes the installed particle's health-check handler on its active
// artifact. The return values discriminate three outcomes:
//
//   - (*PingResult, nil, nil): the particle declared a ping handler and it
//     returned the carried status / message / details.
//   - (nil, *HealthError, nil): the particle didn't declare ping
//     (HealthError.NotImplemented == true) or its handler errored
//     (HealthError.Message carries the reason).
//   - (nil, nil, err): mesh-side failure (install not found, artifact load,
//     unpack, runtime instantiation). The caller should bubble this up as a
//     transport error.
//
// Ping uses an ephemeral in-memory KV and no mounts — the handler is a
// health probe, not user-state code; per-install workspace bindings are
// out of scope for the lifecycle check.
func (s *Service) Ping(ctx context.Context, installedID ID) (*prt.PingResult, *prt.HealthError, error) {
	loaded, err := s.loader.Load(ctx, installedID)
	if err != nil {
		return nil, nil, fmt.Errorf("particle ping: load particle: %w", err)
	}
	if loaded == nil {
		return nil, nil, fmt.Errorf("particle ping: installed particle not found")
	}

	credStore := NewCredentialStore(s.credentials, installedID)
	kvStore := kvmem.New().Scoped("ping")

	p, err := s.rt.NewParticle(ctx, loaded.FS, credStore, kvStore, nil, prt.WithLog(forwardParticleLog))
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
