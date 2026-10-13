package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/partite-ai/mesh/pkg/credential"
)

// CredentialOwnerKind is the owner kind of a model provider's credential.
const CredentialOwnerKind credential.OwnerKind = "model_provider"

// CredentialMethod is the method of a model provider's credential. Each
// secret's role is the dotted path of its field in the provider config, such
// as "apiKey" or "vertex.serviceAccountKey".
const CredentialMethod = "provider_secrets"

// CredentialKey is the key of a model provider's credential.
func CredentialKey(providerID string) credential.Key {
	return credential.Key{Owner: credential.Owner{Kind: CredentialOwnerKind, ID: providerID}, Name: "secrets"}
}

// SplitSecrets removes the fields at secretFields from a provider config. It
// returns the config without them, and the string values it removed by path.
func SplitSecrets(config json.RawMessage, secretFields []string) (json.RawMessage, map[credential.SecretRole][]byte, error) {
	var fields map[string]any
	if err := json.Unmarshal(config, &fields); err != nil {
		return nil, nil, fmt.Errorf("read the provider config: %w", err)
	}
	secrets := map[credential.SecretRole][]byte{}
	for _, path := range secretFields {
		parent, name := fieldParent(fields, path)
		if parent == nil {
			continue
		}
		value, ok := parent[name].(string)
		if !ok {
			continue
		}
		delete(parent, name)
		if value != "" {
			secrets[credential.SecretRole(path)] = []byte(value)
		}
	}
	public, err := json.Marshal(fields)
	if err != nil {
		return nil, nil, err
	}
	return public, secrets, nil
}

// ConfigWithSecrets returns a provider config with the provider's stored
// secrets put back in their fields.
func ConfigWithSecrets(ctx context.Context, credentials credential.Service, providerID string, config json.RawMessage) (json.RawMessage, error) {
	key := CredentialKey(providerID)
	described, err := credentials.Describe(ctx, key)
	if errors.Is(err, credential.ErrNotFound) {
		return config, nil
	}
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if err := json.Unmarshal(config, &fields); err != nil {
		return nil, fmt.Errorf("read the provider config: %w", err)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	for _, role := range described.Roles {
		value, err := credentials.Secret(ctx, key, role)
		if err != nil {
			return nil, err
		}
		setField(fields, string(role), string(value))
	}
	return json.Marshal(fields)
}

// fieldParent returns the object that holds the field at a dotted path, and
// the field's name in it. It returns nil when an object on the way is missing.
func fieldParent(fields map[string]any, path string) (map[string]any, string) {
	names := strings.Split(path, ".")
	parent := fields
	for _, name := range names[:len(names)-1] {
		next, ok := parent[name].(map[string]any)
		if !ok {
			return nil, ""
		}
		parent = next
	}
	return parent, names[len(names)-1]
}

// setField sets the field at a dotted path, making the objects on the way.
func setField(fields map[string]any, path string, value string) {
	names := strings.Split(path, ".")
	parent := fields
	for _, name := range names[:len(names)-1] {
		next, ok := parent[name].(map[string]any)
		if !ok {
			next = map[string]any{}
			parent[name] = next
		}
		parent = next
	}
	parent[names[len(names)-1]] = value
}
