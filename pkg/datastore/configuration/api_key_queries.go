package configuration

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"

	"github.com/partite-ai/mesh/pkg/pwhash"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

func (q *ApiKeyQueries) CreateApiKey(ctx context.Context, name string, description optional.Optional[string], scopes []string) (*ApiKey, string, error) {
	params := &ApiKeyCreateParams{
		Name:        name,
		Description: description,
		Scopes:      scopes,
	}

	for {
		var keyID [10]byte
		var secret [sha256.Size]byte
		_, err := rand.Read(keyID[:])
		if err != nil {
			return nil, "", err
		}

		_, err = rand.Read(secret[:])
		if err != nil {
			return nil, "", err
		}
		secretStr := base64.RawStdEncoding.EncodeToString(secret[:])

		keyIDStr := base32.NewEncoding("1234567890ABCDEFGHJKMNPQRSTVWXYZ").EncodeToString(keyID[:])
		params.Kid = keyIDStr

		hashBytes, err := pwhash.GenerateHash([]byte(secretStr), pwhash.CredentialTypeAPIKey)
		if err != nil {
			return nil, "", err
		}
		params.SecretHash = hashBytes

		_, err = q.db.Exec(ctx, "SAVEPOINT unique_api_key")
		if err != nil {
			return nil, "", err
		}

		createdKey, err := q.createApiKey(ctx, params)
		if err != nil {
			isUKError := errors.Is(err, &modelg.UniqueConstraintError{})
			if isUKError {
				_, err = q.db.Exec(ctx, "ROLLBACK TO SAVEPOINT unique_api_key")
				if err != nil {
					return nil, "", err
				}
				continue // Retry with a new keyID and secret
			}
			return nil, "", err
		}

		_, err = q.db.Exec(ctx, "RELEASE SAVEPOINT unique_api_key")
		if err != nil {
			return nil, "", err
		}

		return createdKey, secretStr, err
	}
}
