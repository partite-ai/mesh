package provider

import (
	"context"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/credential"
)

func TestASecretThatIsMissingOrEmptyIsNotSet(t *testing.T) {
	for name, secrets := range map[string]GivenSecrets{
		"missing": {},
		"empty":   {"apiKey": []byte("")},
	} {
		_, err := ReadSecret(context.Background(), secrets, "apiKey")
		if !errors.Is(err, credential.ErrNotFound) || err.Error() != "apiKey is not set: credential not found" {
			t.Errorf("%s: got %v, want apiKey not set", name, err)
		}
	}
	got, err := ReadSecret(context.Background(), GivenSecrets{"apiKey": []byte("k")}, "apiKey")
	if err != nil || got != "k" {
		t.Errorf("got %q, %v, want k", got, err)
	}
}

func TestAStoredSecretIsReadUnderItsProvidersKey(t *testing.T) {
	service := credential.NewStoreService(credential.NewMemoryStore(), nil)
	if err := service.Put(context.Background(), CredentialKey("mp_1"), &credential.Credential{
		Method:  CredentialMethod,
		Secrets: map[credential.SecretRole][]byte{"apiKey": []byte("stored")},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSecret(context.Background(), StoredSecrets(service, "mp_1"), "apiKey")
	if err != nil || got != "stored" {
		t.Errorf("got %q, %v, want the stored key", got, err)
	}
	if _, err := ReadSecret(context.Background(), StoredSecrets(service, "mp_2"), "apiKey"); !errors.Is(err, credential.ErrNotFound) {
		t.Errorf("another provider's secret: got %v, want not found", err)
	}
}
