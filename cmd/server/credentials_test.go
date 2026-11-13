package main

import (
	"strings"
	"testing"

	prtsqlite "github.com/partite-ai/particles/credentials/sqlite"
)

// A mesh set to none reads the secrets it stored plainly, and refuses one the
// keychain sealed by naming the keychain, since it never touches the keychain.
func TestAMeshWithNoKeyProviderOpensEachSecretWithItsScheme(t *testing.T) {
	sealer, err := credentialSealer("none")
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := prtsqlite.PlaintextSealer{}.Seal([]byte("sk-plain"))
	if opened, err := sealer.Open(stored); err != nil || string(opened) != "sk-plain" {
		t.Errorf("a secret stored plainly opened as %q, %v", opened, err)
	}
	keychainSealed := make([]byte, 64)
	if _, err := sealer.Open(keychainSealed); err == nil || !strings.Contains(err.Error(), "keychain") {
		t.Errorf("a secret the keychain sealed gave %v, want an error naming the keychain", err)
	}
}
