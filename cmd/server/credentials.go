package main

import (
	"database/sql"
	"fmt"
	"net/http"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/credential"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	credentialmigrations "github.com/partite-ai/mesh/pkg/datastore/credential/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	prtsqlite "github.com/partite-ai/particles/credentials/sqlite"
)

// The keychain entry that holds the key credentials are sealed with.
const (
	credentialKeychainService = "partite-mesh"
	credentialKeychainName    = "credentials"
)

// credentialSealer returns the sealer of a local mesh's credentials, with the
// key from keyProvider. It opens a secret with the scheme it was sealed with,
// so secrets stored under the other provider stay readable. A mesh set to none
// never touches the keychain, so it refuses a secret the keychain sealed and
// says so.
func credentialSealer(keyProvider string) (credential.Sealer, error) {
	plaintextScheme := credential.SealingScheme{Name: "plaintext", SealedWith: credential.PlaintextSealed, Sealer: prtsqlite.PlaintextSealer{}}
	// A secret the keychain sealed has no marker, so its scheme is last and
	// takes what the others do not.
	keychainScheme := credential.SealingScheme{Name: "keychain", SealedWith: func([]byte) bool { return true }}
	switch keyProvider {
	case "keychain":
		keyring, err := prtsqlite.NewKeyringSealer(credentialKeychainService, credentialKeychainName)
		if err != nil {
			return nil, fmt.Errorf("failed to read the credential key from the keychain (set CREDENTIAL_KEY_PROVIDER=none to store credentials unsealed): %w", err)
		}
		keychainScheme.Sealer = keyring
		return credential.NewSchemeSealer(keyring, plaintextScheme, keychainScheme), nil
	case "none":
		return credential.NewSchemeSealer(prtsqlite.PlaintextSealer{}, plaintextScheme, keychainScheme), nil
	}
	return nil, fmt.Errorf("invalid CREDENTIAL_KEY_PROVIDER: %s, must be one of: keychain, none", keyProvider)
}

// migrateLocalDatabases migrates the credential database at credentialsDBURL,
// then the configuration database at dbURL, which moves the credentials it
// kept into the credential database, sealed with sealer.
func migrateLocalDatabases(dbURL string, credentialsDBURL string, sealer credential.Sealer) error {
	credentialsDB, err := sql.Open("sqlite", credentialsDBURL)
	if err != nil {
		return fmt.Errorf("failed to open credentials database: %w", err)
	}
	defer credentialsDB.Close()
	if err := credentialmigrations.Migrate(credentialsDB, "sqlite"); err != nil {
		return fmt.Errorf("failed to migrate credentials database: %w", err)
	}

	configurationDB, err := sql.Open("sqlite", dbURL)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}
	defer configurationDB.Close()
	if err := confmigrations.Migrate(configurationDB, "sqlite", credentialsDB, sealer); err != nil {
		return fmt.Errorf("failed to migrate configuration database: %w", err)
	}
	return nil
}

// openCredentials opens the credential service of a local mesh over the
// credential database at dbURL, with secrets sealed by sealer. It returns the
// function that closes it.
func openCredentials(dbURL string, sealer credential.Sealer) (*credential.StoreService, func(), error) {
	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PrepareConn: sqlite.InitConnection(
			sqlite.ConfigureConnection,
			sqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create SQLite connection pool for credentials: %w", err)
	}
	db := tx.NewDB(sqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
	return credential.NewStoreService(credential.NewDBStore(db, sealer), http.DefaultClient), func() { pool.Close() }, nil
}
