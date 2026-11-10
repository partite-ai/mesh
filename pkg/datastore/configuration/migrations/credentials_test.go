package migrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	credentialmigrations "github.com/partite-ai/mesh/pkg/datastore/credential/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	creds "github.com/partite-ai/particles/credentials"
	prtsqlite "github.com/partite-ai/particles/credentials/sqlite"

	_ "modernc.org/sqlite"
)

// databases are a configuration database at the last version that kept
// credentials, and an empty credential database.
type databases struct {
	configuration    *sql.DB
	credentials      *sql.DB
	credentialsURL   string
	sealer           credential.Sealer
	configurationURL string
}

var registerStdlibOnce sync.Once

func oldDatabases(t *testing.T) *databases {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)
	dir := t.TempDir()
	d := &databases{
		configurationURL: "file:" + dir + "/mesh.db?_pragma=foreign_keys(1)",
		credentialsURL:   "file:" + dir + "/credentials.db",
		sealer:           prtsqlite.PlaintextSealer{},
	}
	var err error
	if d.configuration, err = sql.Open("sqlite", d.configurationURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.configuration.Close() })
	if d.credentials, err = sql.Open("sqlite", d.credentialsURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.credentials.Close() })
	if err := credentialmigrations.Migrate(d.credentials, "sqlite"); err != nil {
		t.Fatal(err)
	}
	p, err := newProvider(d.configuration, "sqlite", d.credentials, d.sealer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(context.Background(), credentialsMoved-1); err != nil {
		t.Fatal(err)
	}
	return d
}

// service reads the credential database the way a local mesh does.
func (d *databases) service(t *testing.T) credential.Service {
	t.Helper()
	return credential.NewStoreService(d.store(t), nil)
}

// store is the credential store itself, which reads what the service never
// hands out, such as a refresh token.
func (d *databases) store(t *testing.T) *credential.DBStore {
	t.Helper()
	pool, err := sqlitex.NewPool(d.credentialsURL, sqlitex.PoolOptions{
		PrepareConn: pkgsqlite.InitConnection(pkgsqlite.ConfigureConnection, pkgsqlite.RegisterCustomFunctions),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	db := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
	return credential.NewDBStore(db, d.sealer)
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// connection adds an HTTP MCP connection that authenticates with authType.
func connection(t *testing.T, db *sql.DB, id int64, authType configuration.McpConnectionAuthenticationType) {
	t.Helper()
	exec(t, db, "INSERT INTO mcp_connection (id, name, transport, created_at, updated_at) VALUES (?, ?, 'http', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')", id, "c"+string(rune('0'+id)))
	exec(t, db, "INSERT INTO mcp_connection_http_settings (connection_id, url, authentication_type) VALUES (?, 'https://mcp.example/mcp', ?)", id, int(authType))
}

func secret(t *testing.T, service credential.Service, key credential.Key, role credential.SecretRole) string {
	t.Helper()
	value, err := service.Secret(context.Background(), key, role)
	if err != nil {
		t.Fatalf("secret %s of %v: %v", role, key, err)
	}
	return string(value)
}

// Every kind of credential the old tables held is moved into the credential
// database, where mesh reads it as it reads the credentials it stores itself,
// and a model provider's config loses its secrets.
func TestOldCredentialsAreMoved(t *testing.T) {
	ctx := context.Background()
	d := oldDatabases(t)
	db := d.configuration

	connection(t, db, 1, configuration.McpConnectionAuthenticationTypeOAuthAuthorizationCode)
	exec(t, db, `INSERT INTO mcp_connection_oauth_client (connection_id, client_id, client_secret, client_expiry, scopes, token_url)
		VALUES (1, 'client', 'shh', NULL, '["read","write"]', 'https://auth.example/token')`)
	exec(t, db, `INSERT INTO mcp_connection_oauth_tokens (connection_id, access_token, refresh_token, access_token_expiry)
		VALUES (1, 'access', 'refresh', '2030-01-01T00:00:00Z')`)
	connection(t, db, 2, configuration.McpConnectionAuthenticationTypeBasic)
	exec(t, db, `INSERT INTO mcp_connection_basic_credentials (connection_id, user, password) VALUES (2, 'ada', 'pw')`)
	connection(t, db, 3, configuration.McpConnectionAuthenticationTypeHeaders)
	exec(t, db, `INSERT INTO mcp_connection_header_credentials (connection_id, name, value) VALUES (3, 'X-Key', 'k')`)

	exec(t, db, `INSERT INTO particle_artifact (id, name, version, manifest_json, artifact_bytes, created_at) VALUES (1, 'p', '1', '{}', x'00', '2026-01-01T00:00:00Z')`)
	exec(t, db, `INSERT INTO installed_particle (id, name, active_artifact_id, accepted_capabilities_json, created_at, updated_at) VALUES (5, 'p', 1, '{}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	oauthMeta, _ := json.Marshal(map[string]any{"kind": "oauth2", "body": creds.OAuth2Meta{TokenURL: "https://auth.example/token", ClientID: "pc"}})
	exec(t, db, `INSERT INTO particle_credential (installed_particle_id, name, method_name, metadata_json, created_at, updated_at) VALUES (5, 'github', 'oauth', ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, oauthMeta)
	// Authorized credentials kept the bare token rather than the bundle.
	exec(t, db, `INSERT INTO particle_credential_secret (installed_particle_id, name, role, value, created_at, updated_at) VALUES (5, 'github', 'access_token', 'bare-token', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	exec(t, db, `INSERT INTO particle_credential_secret (installed_particle_id, name, role, value, created_at, updated_at) VALUES (5, 'github', 'refresh_token', 'prefresh', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)

	exec(t, db, `INSERT INTO model_provider (id, name, provider_type, provider_config, created_at, updated_at) VALUES (9, 'g', ?, '{"vertex":{"projectId":"p","location":"l","serviceAccountKey":"sak"}}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		int(configuration.ModelProviderTypeGoogleGenAI))

	if err := Migrate(db, "sqlite", d.credentials, d.sealer); err != nil {
		t.Fatal(err)
	}
	service := d.service(t)

	oauthKey := mcp.ConnectionCredentialKey(configuration.McpConnectionID(1).ExternalRepresentation())
	described, err := service.Describe(ctx, oauthKey)
	if err != nil {
		t.Fatal(err)
	}
	if described.Method != mcp.CredentialMethodOAuthAuthorizationCode || described.OAuth == nil ||
		described.OAuth.Grant != credential.GrantTypeAuthorizationCode || described.OAuth.ClientID != "client" ||
		len(described.OAuth.Scopes) != 2 {
		t.Errorf("OAuth credential = %+v, grant %+v", described, described.OAuth)
	}
	if got, err := d.store(t).Secret(ctx, oauthKey, credential.SecretRoleRefreshToken); err != nil || string(got) != "refresh" {
		t.Errorf("refresh token = %q, %v", got, err)
	}
	if token, err := service.AccessToken(ctx, oauthKey); err != nil || token.AccessToken != "access" {
		t.Errorf("access token = %+v, %v", token, err)
	}

	basicKey := mcp.ConnectionCredentialKey(configuration.McpConnectionID(2).ExternalRepresentation())
	if got := secret(t, service, basicKey, credential.SecretRolePassword); got != "pw" {
		t.Errorf("password = %q", got)
	}
	if described, err := service.Describe(ctx, basicKey); err != nil || string(described.Metadata) != `{"username":"ada"}` {
		t.Errorf("basic credential = %+v, %v", described, err)
	}
	headerKey := mcp.ConnectionCredentialKey(configuration.McpConnectionID(3).ExternalRepresentation())
	if got := secret(t, service, headerKey, credential.SecretRoleValue); got != "k" {
		t.Errorf("header value = %q", got)
	}

	store := particle.NewCredentialStore(service, particle.ID(configuration.InstalledParticleID(5).ExternalRepresentation()))
	github, err := store.GetByName(ctx, "github")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := store.ReadSecret(ctx, github.ID, creds.SecretRoleAccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if bundle, err := creds.UnmarshalAccessToken(raw); err != nil || bundle.Token != "bare-token" {
		t.Errorf("particle access token = %s, %v", raw, err)
	}

	providerKey := provider.CredentialKey(configuration.ModelProviderID(9).ExternalRepresentation())
	if got := secret(t, service, providerKey, "vertex.serviceAccountKey"); got != "sak" {
		t.Errorf("service account key = %q", got)
	}
	var config string
	if err := db.QueryRow("SELECT provider_config FROM model_provider WHERE id = 9").Scan(&config); err != nil {
		t.Fatal(err)
	}
	if config != `{"vertex":{"location":"l","projectId":"p"}}` {
		t.Errorf("provider config = %s, want it without the key", config)
	}
	var tables int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name LIKE '%credential%'").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Errorf("%d old credential tables are left", tables)
	}
}

// A move that wrote the credentials but did not commit the drop writes them
// again on the next run, replacing what it wrote.
func TestAMoveCutShortRunsAgain(t *testing.T) {
	ctx := context.Background()
	d := oldDatabases(t)
	connection(t, d.configuration, 2, configuration.McpConnectionAuthenticationTypeBasic)
	exec(t, d.configuration, `INSERT INTO mcp_connection_basic_credentials (connection_id, user, password) VALUES (2, 'ada', 'pw')`)

	cutShort, err := d.configuration.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := moveCredentials(ctx, cutShort, d.credentials, d.sealer); err != nil {
		t.Fatal(err)
	}
	if err := cutShort.Rollback(); err != nil {
		t.Fatal(err)
	}

	if err := Migrate(d.configuration, "sqlite", d.credentials, d.sealer); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.credentials.QueryRow("SELECT count(*) FROM credential").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("%d credentials, want 1", count)
	}
	key := mcp.ConnectionCredentialKey(configuration.McpConnectionID(2).ExternalRepresentation())
	if got := secret(t, d.service(t), key, credential.SecretRolePassword); got != "pw" {
		t.Errorf("password = %q", got)
	}
}

// A database that kept no credentials needs no credential database.
func TestADatabaseWithoutCredentialsMigratesAlone(t *testing.T) {
	d := oldDatabases(t)
	if err := Migrate(d.configuration, "sqlite", nil, nil); err != nil {
		t.Fatal(err)
	}
}
