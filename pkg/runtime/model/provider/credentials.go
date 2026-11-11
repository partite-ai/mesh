package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/credential"
)

// CredentialOwnerKind is the owner kind of a model provider's credential.
const CredentialOwnerKind credential.OwnerKind = "model_provider"

// CredentialMethod is the method of a model provider's credential.
const CredentialMethod = "provider_secrets"

// CredentialKey is the key of a model provider's credential.
func CredentialKey(providerID string) credential.Key {
	return credential.Key{Owner: credential.Owner{Kind: CredentialOwnerKind, ID: providerID}, Name: "secrets"}
}

// Secrets is where a provider reads the secrets its config does not hold,
// such as its API key. A secret that is not set is credential.ErrNotFound.
type Secrets interface {
	Secret(ctx context.Context, role credential.SecretRole) ([]byte, error)
}

// StoredSecrets returns the secrets stored in credentials for the model
// provider with providerID.
func StoredSecrets(credentials credential.Service, providerID string) Secrets {
	return storedSecrets{credentials: credentials, key: CredentialKey(providerID)}
}

type storedSecrets struct {
	credentials credential.Service
	key         credential.Key
}

func (s storedSecrets) Secret(ctx context.Context, role credential.SecretRole) ([]byte, error) {
	return s.credentials.Secret(ctx, s.key, role)
}

// GivenSecrets are secrets the caller already has, such as those of a
// provider that is not saved yet.
type GivenSecrets map[credential.SecretRole][]byte

func (s GivenSecrets) Secret(_ context.Context, role credential.SecretRole) ([]byte, error) {
	value, ok := s[role]
	if !ok {
		return nil, credential.ErrNotFound
	}
	return value, nil
}

// ReadSecret reads the secret in role. A secret that is not set, or is empty,
// is an error that names role and wraps credential.ErrNotFound.
func ReadSecret(ctx context.Context, secrets Secrets, role credential.SecretRole) (string, error) {
	value, err := secrets.Secret(ctx, role)
	if errors.Is(err, credential.ErrNotFound) || (err == nil && len(value) == 0) {
		return "", fmt.Errorf("%s is not set: %w", role, credential.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", role, err)
	}
	return string(value), nil
}
