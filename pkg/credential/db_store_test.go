package credential_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/credential/credentialtest"
	credentialmigrations "github.com/partite-ai/mesh/pkg/datastore/credential/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	prtsqlite "github.com/partite-ai/particles/credentials/sqlite"

	_ "modernc.org/sqlite"
)

var registerStdlibOnce sync.Once

// openDB opens a credential database of its own, as the local server does.
func openDB(t *testing.T) *tx.DB {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/credentials.db"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := credentialmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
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
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	return tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
}

func TestDBStore(t *testing.T) {
	credentialtest.Run(t, func(t *testing.T, httpClient *http.Client) credential.Service {
		return credential.NewStoreService(credential.NewDBStore(openDB(t), reversed{}), httpClient)
	})
}

// A secret is stored sealed.
func TestDBStoreSealsSecrets(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	service := credential.NewStoreService(credential.NewDBStore(db, prtsqlite.PlaintextSealer{}), nil)
	key := credential.Key{Owner: credential.Owner{Kind: "provider", ID: "prov_1"}, Name: "apiKey"}
	err := service.Put(ctx, key, &credential.Credential{
		Method:  "secret",
		Secrets: map[credential.SecretRole][]byte{credential.SecretRoleValue: []byte("sk-123")},
	})
	if err != nil {
		t.Fatal(err)
	}

	stored, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) ([]byte, error) {
		for row, err := range db.Query(ctx, "SELECT value FROM credential_secret") {
			if err != nil {
				return nil, err
			}
			var value []byte
			return value, row.Scan(&value)
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(stored, []byte("particle:plaintext:v1\n")) {
		t.Errorf("stored %q, want it passed through the sealer", stored)
	}

	// A different sealer cannot open it.
	other := credential.NewStoreService(credential.NewDBStore(db, reversed{}), nil)
	if _, err := other.Secret(ctx, key, credential.SecretRoleValue); err == nil {
		t.Error("a secret sealed one way opened another")
	}
}

// reversed is a sealer for tests: it stores secrets backwards, behind a
// marker, so a secret that skipped sealing is caught.
type reversed struct{}

var reversedMarker = []byte("reversed:")

func (reversed) Seal(plaintext []byte) ([]byte, error) {
	out := append([]byte{}, reversedMarker...)
	for i := len(plaintext) - 1; i >= 0; i-- {
		out = append(out, plaintext[i])
	}
	return out, nil
}

func (reversed) Open(ciphertext []byte) ([]byte, error) {
	if !bytes.HasPrefix(ciphertext, reversedMarker) {
		return nil, errNotReversed
	}
	body := ciphertext[len(reversedMarker):]
	out := make([]byte, 0, len(body))
	for i := len(body) - 1; i >= 0; i-- {
		out = append(out, body[i])
	}
	return out, nil
}

var errNotReversed = errors.New("not sealed by reversed")

// A renewal waiting on its token endpoint does not hold up other writes:
// SQLite has one writer.
func TestARenewalDoesNotHoldTheWriteLock(t *testing.T) {
	ctx := context.Background()
	called := make(chan struct{})
	release := make(chan struct{})
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(called)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "renewed", "token_type": "Bearer", "expires_in": 3600})
	}))
	defer endpoint.Close()
	service := credential.NewStoreService(credential.NewDBStore(openDB(t), reversed{}), endpoint.Client())

	renewing := credential.Key{Owner: credential.Owner{Kind: "connection", ID: "mcpc_1"}, Name: "authentication"}
	err := service.Put(ctx, renewing, &credential.Credential{
		Method: "oauth_authorization_code",
		OAuth:  &credential.OAuth{Grant: credential.GrantTypeAuthorizationCode, TokenURL: endpoint.URL, ClientID: "client"},
		Token:  &oauth2.Token{AccessToken: "old", RefreshToken: "refresh", Expiry: time.Now().Add(-time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	renewed := make(chan error, 1)
	go func() {
		token, err := service.AccessToken(ctx, renewing)
		if err == nil && token.AccessToken != "renewed" {
			err = fmt.Errorf("renewed to %q", token.AccessToken)
		}
		renewed <- err
	}()
	<-called

	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	other := credential.Key{Owner: credential.Owner{Kind: "provider", ID: "mprv_1"}, Name: "secrets"}
	err = service.Put(writeCtx, other, &credential.Credential{
		Method:  "secrets",
		Secrets: map[credential.SecretRole][]byte{"apiKey": []byte("k")},
	})
	close(release)
	if err != nil {
		t.Errorf("a write during the renewal: %v", err)
	}
	if err := <-renewed; err != nil {
		t.Errorf("the renewal: %v", err)
	}
}
