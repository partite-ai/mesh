package particle_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/transfer"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/watigo"
)

// withRequiredMount rewrites a particle artifact so its manifest declares a
// required mount.
func withRequiredMount(t *testing.T, artifact []byte) (newArtifact, manifestJSON []byte) {
	t.Helper()
	in, err := zip.NewReader(bytes.NewReader(artifact), int64(len(artifact)))
	if err != nil {
		t.Skipf("hello.particle is not a zip archive: %v", err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range in.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "manifest.json" {
			var manifest map[string]any
			if err := json.Unmarshal(content, &manifest); err != nil {
				t.Fatal(err)
			}
			capabilities, _ := manifest["capabilities"].(map[string]any)
			if capabilities == nil {
				capabilities = map[string]any{}
			}
			capabilities["filesystem"] = map[string]any{"mounts": map[string]any{"data": map[string]any{
				"description": "The data.", "path": "/data", "access": "readonly", "required": true,
			}}}
			manifest["capabilities"] = capabilities
			if content, err = json.Marshal(manifest); err != nil {
				t.Fatal(err)
			}
			manifestJSON = content
		}
		fw, err := w.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), manifestJSON
}

// A particle that requires a mount can be pinged: the probe gets an empty one.
func TestPingAParticleThatRequiresAMount(t *testing.T) {
	ctx := context.Background()
	artifactBytes, manifestJSON := withRequiredMount(t, loadFixture(t))

	txDB := setupInMemoryDB(t)
	artifactQueries := configuration.NewParticleArtifactQueries(txDB)
	installQueries := configuration.NewInstalledParticleQueries(txDB)
	registry := workspace.NewRegistry(configuration.NewWorkspaceQueries(txDB), conversation.NewWorkspaceKVQueries(txDB), nil)
	blobBackend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobBackend.Close()
	blobs := blob.NewStore(txDB, configuration.NewBlobQueries(txDB), blobBackend, 64<<10, transfer.NewService(transfer.NewMemGrantStore()), configuration.BlobContentStoreName)
	engine, err := watigo.NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	svc, err := particle.NewService(ctx, particle.ServiceConfig{
		Engine:                          engine,
		Credentials:                     credential.NewStoreService(credential.NewMemoryStore(), nil),
		InstalledParticleMountsResolver: confruntime.NewLocalInstalledParticleMountsResolver(installQueries, configuration.NewInstalledParticleMountQueries(txDB), registry),
		Loader:                          confruntime.NewLocalParticleLoader(installQueries, artifactQueries, blobs, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close(ctx)

	install, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.InstalledParticle, error) {
		tarball, err := blobs.PutBytes(ctx, artifactBytes)
		if err != nil {
			return nil, err
		}
		artifact, err := artifactQueries.CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
			Name: "hello", Version: "1.0.0", ManifestJSON: manifestJSON, BlobID: tarball,
		})
		if err != nil {
			return nil, err
		}
		return installQueries.CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
			Name: "test-hello", ActiveArtifactID: artifact.ID, AcceptedCapabilitiesJSON: []byte(`{}`),
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	// The fixture has no ping handler, so a ping that starts the particle
	// reports that, rather than failing.
	ping, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*particle.PreparedPing, error) {
		return svc.PreparePing(ctx, particle.ID(install.ID.ExternalRepresentation()))
	})
	if err == nil {
		_, _, err = ping.Run(ctx)
	}
	if err != nil {
		t.Errorf("Ping() = %v, want the particle to start", err)
	}
}
