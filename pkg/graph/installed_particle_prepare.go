package graph

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/partite-ai/optional"
	prt "github.com/partite-ai/particles/runtime"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/particle"
)

// storeParticleCredentials stores the credentials supplied for an install,
// consuming the OAuth exchange each one's token came from as it does.
func (r *Resolver) storeParticleCredentials(ctx context.Context, id configuration.InstalledParticleID, supplied []parsedParticleCredential) error {
	credStore := particle.NewCredentialStore(r.credentials, particle.ID(id.ExternalRepresentation()))
	for _, c := range supplied {
		if c.exchangeID != "" {
			if _, _, err := r.oauthExchangeStore.Consume(ctx, c.exchangeID); err != nil {
				return fmt.Errorf("consume OAuth exchange for credential %q: %w", c.name, err)
			}
		}
		if _, err := credStore.Put(ctx, c.name, c.method, c.meta, c.secrets...); err != nil {
			return fmt.Errorf("write credential %q: %w", c.name, err)
		}
	}
	return nil
}

// createInstalledParticlePrepared is an install to write, checked against its
// artifact's manifest, with the credentials supplied for it.
type createInstalledParticlePrepared struct {
	artifactID       configuration.ParticleArtifactID
	capabilitiesJSON []byte
	kvWorkspaceID    optional.Optional[configuration.WorkspaceID]
	credentials      []parsedParticleCredential
}

// prepareCreateInstalledParticle reads the artifact, then checks the input
// against its manifest and resolves the credentials supplied, which can mean
// fetching a token or reading an authorization.
func (r *mutationResolver) prepareCreateInstalledParticle(ctx context.Context, input model.CreateInstalledParticleInput) (createInstalledParticlePrepared, error) {
	var prepared createInstalledParticlePrepared
	artifact, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*configuration.ParticleArtifact, error) {
		return r.particleArtifactQueries.GetParticleArtifact(ctx, input.ArtifactID)
	})
	if err != nil {
		return prepared, err
	}
	if artifact == nil {
		return prepared, fmt.Errorf("artifact %s not found", input.ArtifactID.ExternalRepresentation())
	}
	prepared.artifactID = artifact.ID
	manifest, err := prt.ParseManifest(bytes.NewReader(artifact.ManifestJSON))
	if err != nil {
		return prepared, err
	}

	inputCreds := input.Credentials.Value()
	if !particleManifestHasCredentials(manifest) && len(inputCreds) > 0 {
		return prepared, fmt.Errorf("createInstalledParticle: artifact declares no credentials; credentials must be empty")
	}
	prepared.credentials, err = resolveParticleCredentialList(ctx, r.Resolver, manifest, inputCreds)
	if err != nil {
		return prepared, err
	}
	missing, err := missingRequiredParticleCredentials(manifest, nil, prepared.credentials)
	if err != nil {
		return prepared, err
	}
	if len(missing) > 0 {
		return prepared, fmt.Errorf("createInstalledParticle: required credentials missing: %s", strings.Join(missing, ", "))
	}

	// Every required mount the manifest declares has to be bound, as every
	// required credential has to be supplied.
	if err := validateMountBindings(&manifest, input.Mounts); err != nil {
		return prepared, fmt.Errorf("createInstalledParticle: %w", err)
	}
	boundMountNames := make(map[string]struct{}, len(input.Mounts))
	for _, m := range input.Mounts {
		if m != nil {
			boundMountNames[m.MountName] = struct{}{}
		}
	}
	if missing := missingRequiredParticleMounts(manifest, boundMountNames); len(missing) > 0 {
		return prepared, fmt.Errorf("createInstalledParticle: required mounts missing: %s", strings.Join(missing, ", "))
	}

	// KV-binding gating: when the manifest grants KV the input must
	// supply kvWorkspaceID, and when it doesn't, the input must omit
	// it. The runtime treats `nil` and `enabled: false` identically,
	// so both collapse into "no binding may be written".
	prepared.kvWorkspaceID = OptOfOmittable(input.KvWorkspaceID)
	if manifest.Capabilities.KVGranted() {
		if !prepared.kvWorkspaceID.HasValue() {
			return prepared, fmt.Errorf("createInstalledParticle: kvWorkspaceID is required (manifest grants the KV capability)")
		}
	} else if prepared.kvWorkspaceID.IsSet() {
		return prepared, fmt.Errorf("createInstalledParticle: kvWorkspaceID is not allowed (manifest does not grant the KV capability)")
	}

	prepared.capabilitiesJSON, err = canonicalParticleCapabilitiesJSON(manifest)
	return prepared, err
}

// updateInstalledParticlePrepared is a change to an install, checked against
// the manifest of the artifact it ends up with, with the credentials supplied
// for it.
type updateInstalledParticlePrepared struct {
	// install is the install as the change was prepared against.
	install *configuration.InstalledParticle
	// params is the change to the install's row, or nil when the row stays.
	params      *configuration.InstalledParticleUpdateParams
	credentials []parsedParticleCredential
}

// prepareUpdateInstalledParticle reads the install, the artifact it ends up
// with and its mounts, then checks the input against the artifact's manifest
// and resolves the credentials supplied, which can mean fetching a token or
// reading an authorization.
func (r *mutationResolver) prepareUpdateInstalledParticle(ctx context.Context, input model.UpdateInstalledParticleInput) (updateInstalledParticlePrepared, error) {
	newName := input.Name.Value()
	newArtifactID := input.ArtifactID.Value()
	inputCreds := input.Credentials.Value()
	mountsChanged := input.Mounts.IsSet()

	type stored struct {
		install *configuration.InstalledParticle
		// artifact validates the supplied credentials: the new artifact when
		// artifactID is changing, else the active one.
		artifact *configuration.ParticleArtifact
		// boundMounts are the mounts bound before the change, read when an
		// artifact swap keeps them.
		boundMounts []*configuration.InstalledParticleMount
		// activeArtifact is the artifact being replaced, read when artifactID
		// is changing.
		activeArtifact *configuration.ParticleArtifact
	}
	read, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (stored, error) {
		install, err := r.installedParticleQueries.GetInstalledParticle(ctx, input.InstalledParticleID)
		if err != nil || install == nil {
			return stored{}, fmt.Errorf("install not found")
		}
		artifactID, missing := install.ActiveArtifactID, "active artifact not found"
		if newArtifactID != nil {
			artifactID, missing = *newArtifactID, "artifact not found"
		}
		artifact, err := r.particleArtifactQueries.GetParticleArtifact(ctx, artifactID)
		if err != nil || artifact == nil {
			return stored{}, fmt.Errorf("%s", missing)
		}
		read := stored{install: install, artifact: artifact}
		if newArtifactID != nil {
			read.activeArtifact, err = r.particleArtifactQueries.GetParticleArtifact(ctx, install.ActiveArtifactID)
			if err != nil || read.activeArtifact == nil {
				return stored{}, fmt.Errorf("active artifact not found")
			}
		}
		if newArtifactID != nil && !mountsChanged {
			read.boundMounts, err = r.installedParticleMountQueries.FindInstalledParticleMountsForInstall(ctx, install.ID)
			if err != nil {
				return stored{}, fmt.Errorf("read existing mounts: %w", err)
			}
		}
		return read, nil
	})
	if err != nil {
		return updateInstalledParticlePrepared{}, err
	}
	install, targetArtifact := read.install, read.artifact
	prepared := updateInstalledParticlePrepared{install: install}

	targetManifest, err := prt.ParseManifest(bytes.NewReader(targetArtifact.ManifestJSON))
	if err != nil {
		return prepared, err
	}
	if !particleManifestHasCredentials(targetManifest) && len(inputCreds) > 0 {
		return prepared, fmt.Errorf("updateInstalledParticle: artifact declares no credentials; credentials must be empty")
	}
	prepared.credentials, err = resolveParticleCredentialList(ctx, r.Resolver, targetManifest, inputCreds)
	if err != nil {
		return prepared, err
	}

	// Required-credential check only applies when the artifact is changing;
	// reconfiguring credentials on the same artifact preserves any required
	// ones already configured.
	if newArtifactID != nil {
		validPreExisting, err := validPreExistingParticleCredentials(ctx, r.Resolver, install, read.activeArtifact, targetManifest)
		if err != nil {
			return prepared, err
		}
		missing, err := missingRequiredParticleCredentials(targetManifest, validPreExisting, prepared.credentials)
		if err != nil {
			return prepared, err
		}
		if len(missing) > 0 {
			return prepared, fmt.Errorf("updateInstalledParticle: required credentials missing: %s (call replacementRequirements first)", strings.Join(missing, ", "))
		}
	}

	params := &configuration.InstalledParticleUpdateParams{}
	if newName != nil {
		params.Name = optional.Of(*newName)
	}
	if newArtifactID != nil {
		capsJSON, err := canonicalParticleCapabilitiesJSON(targetManifest)
		if err != nil {
			return prepared, err
		}
		params.ActiveArtifactID = optional.Of(targetArtifact.ID)
		params.AcceptedCapabilitiesJSON = optional.Of(capsJSON)
	}
	rowChanged := newName != nil || newArtifactID != nil

	newMounts := input.Mounts.Value()
	if mountsChanged {
		if err := validateMountBindings(&targetManifest, newMounts); err != nil {
			return prepared, fmt.Errorf("updateInstalledParticle: %w", err)
		}
	}

	// Required-mount check applies whenever the post-update bindings or
	// the active manifest changes: the freshly supplied list when `mounts`
	// is set, else the existing rows, which are carried over.
	if newArtifactID != nil || mountsChanged {
		boundNames := make(map[string]struct{})
		if mountsChanged {
			for _, m := range newMounts {
				if m != nil {
					boundNames[m.MountName] = struct{}{}
				}
			}
		} else {
			for _, b := range read.boundMounts {
				boundNames[b.MountName] = struct{}{}
			}
		}
		if missing := missingRequiredParticleMounts(targetManifest, boundNames); len(missing) > 0 {
			return prepared, fmt.Errorf("updateInstalledParticle: required mounts missing: %s (call replacementRequirements first)", strings.Join(missing, ", "))
		}
	}

	// KV-binding gating mirrors create: target manifest gates whether a
	// binding may exist. An artifact swap that removes the KV capability
	// clears the install's kv_workspace_id in the same write.
	newKvWorkspaceID := OptOfOmittable(input.KvWorkspaceID)
	manifestGrantsKV := targetManifest.Capabilities.KVGranted()
	if newKvWorkspaceID.IsSet() && !manifestGrantsKV {
		return prepared, fmt.Errorf("updateInstalledParticle: kvWorkspaceID is not allowed (manifest does not grant the KV capability)")
	}
	boundKvWorkspaceID := install.KvWorkspaceID
	if newKvWorkspaceID.IsSet() {
		boundKvWorkspaceID = newKvWorkspaceID
	}
	if manifestGrantsKV && !boundKvWorkspaceID.HasValue() {
		return prepared, fmt.Errorf("updateInstalledParticle: kvWorkspaceID is required (manifest grants the KV capability and the install would have no binding) — call replacementRequirements first")
	}
	dropKV := !manifestGrantsKV && install.KvWorkspaceID.HasValue()
	switch {
	case newKvWorkspaceID.IsSet():
		params.KvWorkspaceID = newKvWorkspaceID
	case dropKV:
		params.KvWorkspaceID = optional.Nil[configuration.WorkspaceID]()
	}
	if rowChanged || newKvWorkspaceID.IsSet() || dropKV {
		prepared.params = params
	}
	return prepared, nil
}
