package particle_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/transfer"

	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool/externaltooltest"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/modelg"
	prt "github.com/partite-ai/particles/runtime"
	"github.com/partite-ai/wacogo"
)

// TestEndToEnd_UploadCreateInvoke exercises the full happy path:
//  1. Load the hello.particle fixture from testdata/.
//  2. Insert it as a ParticleArtifact row.
//  3. Create an InstalledParticle pointing at the artifact.
//  4. Dispatch a `greet` tool call through the particle.ToolExecutor.
//  5. Verify the tool returned the expected greeting.
//
// The hello fixture declares no capabilities and no credentials, so this
// path tests "particle with no required configuration" end-to-end. Future
// tests covering OAuth / API-key would build new fixtures.
func TestEndToEnd_UploadCreateInvoke(t *testing.T) {
	ctx := context.Background()

	artifactBytes := loadFixture(t)

	txDB := setupInMemoryDB(t)

	artifactQueries := configuration.NewParticleArtifactQueries(txDB)
	installQueries := configuration.NewInstalledParticleQueries(txDB)
	dsQueries := configuration.NewWorkspaceQueries(txDB)
	mountQueries := configuration.NewInstalledParticleMountQueries(txDB)
	kvQueries := conversation.NewWorkspaceKVQueries(txDB)

	blobBackend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobBackend.Close()
	blobs := blob.NewStore(txDB, configuration.NewBlobQueries(txDB), blobBackend, 64<<10, transfer.NewService(transfer.NewMemGrantStore()), configuration.BlobContentStoreName)
	loader := confruntime.NewLocalParticleLoader(installQueries, artifactQueries, blobs, nil)
	registry := workspace.NewRegistry(dsQueries, kvQueries, nil)
	mountsResolver := confruntime.NewLocalInstalledParticleMountsResolver(installQueries, mountQueries, registry)
	engine := wacogo.NewEngine(ctx)
	defer engine.Close(ctx)

	svc, err := particle.NewService(ctx, particle.ServiceConfig{
		Engine:                          engine,
		Credentials:                     credential.NewStoreService(credential.NewMemoryStore(), nil),
		InstalledParticleMountsResolver: mountsResolver,
		Loader:                          loader,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close(ctx)

	fsys, err := particle.UnpackParticle(bytes.NewReader(artifactBytes), int64(len(artifactBytes)))
	if err != nil {
		if strings.Contains(err.Error(), "not a valid zip file") {
			t.Skipf("hello.particle is not a zip archive; rebuild per testdata/README.md")
		}
		t.Fatalf("UnpackParticle: %v", err)
	}
	manifestBytes, err := fs.ReadFile(fsys, "manifest.json")
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	manifest, err := prt.ParseManifest(bytes.NewReader(manifestBytes))
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}

	var installID configuration.InstalledParticleID

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		tarball, err := blobs.PutBytes(ctx, artifactBytes)
		if err != nil {
			return struct{}{}, err
		}
		artifact, err := artifactQueries.CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
			Name:         manifest.Name,
			Version:      manifest.Version,
			ManifestJSON: manifestBytes,
			BlobID:       tarball,
		})
		if err != nil {
			return struct{}{}, err
		}
		install, err := installQueries.CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
			Name:                     "test-hello",
			ActiveArtifactID:         artifact.ID,
			AcceptedCapabilitiesJSON: []byte(`{}`),
		})
		if err != nil {
			return struct{}{}, err
		}
		installID = install.ID

		// The hello fixture's manifest doesn't declare the KV capability
		// (no `kv` block), so no KV workspace binding is written — the
		// executor wires an ephemeral in-memory KV based on the manifest.
		// It also declares no mounts.
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Build a tool URL and dispatch through the executor. The URL only
	// needs the installed_particle_id; bindings live on the install.
	executor := particle.NewToolExecutor(svc, txDB)
	req := &externaltool.CallRequest{
		ToolURL: &url.URL{
			Scheme: particle.URLScheme,
			Host:   installID.ExternalRepresentation(),
			Path:   "/greet",
		},
		// Conversation may be nil for global-scoped KV; the executor handles it.
		Input: serializable.AsVMap(map[string]serializable.Value{"who": serializable.VString("world")}),
	}
	result, err := externaltooltest.Run(ctx, executor, req, nil, func(ctx context.Context, readOnly bool, fn func(context.Context) error) error {
		_, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: readOnly}, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, fn(ctx)
		})
		return err
	})
	if err != nil {
		t.Fatalf("tool call: %v", err)
	}

	resp := result.Response
	if resp == nil {
		t.Fatal("executor did not reply")
	}
	if resp.IsError {
		t.Fatalf("tool reported error: %v", resp.Output)
	}
	if len(resp.Output) != 1 {
		t.Fatalf("expected 1 output value, got %d: %v", len(resp.Output), resp.Output)
	}
	jsonBytes, _ := json.Marshal(resp.Output[0])
	if !strings.Contains(string(jsonBytes), `"greeting":"hello world"`) {
		t.Fatalf("output = %s, want it to contain %q", jsonBytes, `"greeting":"hello world"`)
	}
}

// --- helpers ---------------------------------------------------------------

func loadFixture(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join("testdata", "hello.particle")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("hello.particle fixture missing: %v (see testdata/README.md to rebuild)", err)
	}
	return b
}

var registerStdlibOnce sync.Once

func setupInMemoryDB(t *testing.T) *tx.DB {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/itest.db?_pragma=foreign_keys(1)"

	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := confmigrations.Migrate(migrator, "sqlite", nil, nil); err != nil {
		t.Fatalf("conf migrate: %v", err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("conv migrate: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 4,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	return tx.NewDB(txp)
}
