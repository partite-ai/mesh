package webhook

import (
	"context"
	"errors"

	"github.com/partite-ai/mesh/pkg/credential"
)

// SecretsCredentialOwnerKind is the owner kind of a webhook handler's secrets.
// The owner is the handler's destination.
const SecretsCredentialOwnerKind credential.OwnerKind = "webhook_destination"

// SecretsCredentialMethod is the method of a webhook handler's secrets. Each
// secret's role is its name.
const SecretsCredentialMethod = "webhook_handler_secrets"

// SecretsCredentialKey is the key of the secrets of a destination's handler.
func SecretsCredentialKey(destinationID string) credential.Key {
	return credential.Key{Owner: credential.Owner{Kind: SecretsCredentialOwnerKind, ID: destinationID}, Name: "handler_secrets"}
}

// ReadSecrets returns the secrets of a destination's handler, by name. A
// handler with no secrets has an empty map.
func ReadSecrets(ctx context.Context, credentials credential.Service, destinationID string) (map[string]string, error) {
	key := SecretsCredentialKey(destinationID)
	described, err := credentials.Describe(ctx, key)
	if errors.Is(err, credential.ErrNotFound) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	secrets := make(map[string]string, len(described.Roles))
	for _, role := range described.Roles {
		value, err := credentials.Secret(ctx, key, role)
		if err != nil {
			return nil, err
		}
		secrets[string(role)] = string(value)
	}
	return secrets, nil
}
