package configuration

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/partite-ai/mesh/pkg/pwhash"
	"github.com/partite-ai/optional"
)

// clientSecretPrefix starts an access point client secret, so a leaked one can
// be recognised.
const clientSecretPrefix = "prt_cs_"

// CreateAccessPointClient adds a client to an access point, with a new client
// ID.
func (q AccessPointClientQueries) CreateAccessPointClient(ctx context.Context, accessPointID AccessPointID, name string, claims json.RawMessage) (*AccessPointClient, error) {
	var raw [10]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	clientID := base32.NewEncoding("1234567890ABCDEFGHJKMNPQRSTVWXYZ").EncodeToString(raw[:])
	return q.createAccessPointClient(ctx, accessPointID, clientID, name, claims)
}

// CreateAccessPointClientSecret makes a new secret and returns it, the only
// time it is seen outside its hash. With no client, the secret is unattached
// until a client takes it.
func (q AccessPointClientSecretQueries) CreateAccessPointClientSecret(ctx context.Context, accessPointClientID optional.Optional[AccessPointClientID], expiresAt optional.Optional[time.Time]) (*AccessPointClientSecret, string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, "", err
	}
	secret := clientSecretPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	hash, err := pwhash.GenerateHash([]byte(secret), pwhash.CredentialTypeAPIKey)
	if err != nil {
		return nil, "", err
	}
	created, err := q.createAccessPointClientSecret(ctx, accessPointClientID, hash, expiresAt)
	if err != nil {
		return nil, "", err
	}
	return created, secret, nil
}
