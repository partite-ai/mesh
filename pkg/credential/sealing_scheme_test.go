package credential_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	prtsqlite "github.com/partite-ai/particles/credentials/sqlite"

	"github.com/partite-ai/mesh/pkg/credential"
)

// prefixSealer seals a secret by putting its prefix in front.
type prefixSealer string

func (p prefixSealer) Seal(plaintext []byte) ([]byte, error) {
	return append([]byte(p), plaintext...), nil
}

func (p prefixSealer) Open(sealed []byte) ([]byte, error) {
	plain, ok := bytes.CutPrefix(sealed, []byte(p))
	if !ok {
		return nil, errors.New("not sealed by " + string(p))
	}
	return plain, nil
}

func sealedBy(prefix string) func([]byte) bool {
	return func(sealed []byte) bool { return bytes.HasPrefix(sealed, []byte(prefix)) }
}

// New secrets are sealed with the sealer given, and each stored secret is
// opened by the sealer of the scheme it was sealed with.
func TestASchemeSealerOpensEachSecretWithItsScheme(t *testing.T) {
	sealer := credential.NewSchemeSealer(prefixSealer("new:"),
		credential.SealingScheme{Name: "new", SealedWith: sealedBy("new:"), Sealer: prefixSealer("new:")},
		credential.SealingScheme{Name: "old", SealedWith: sealedBy("old:"), Sealer: prefixSealer("old:")},
		credential.SealingScheme{Name: "gone", SealedWith: sealedBy("gone:")},
	)

	sealed, err := sealer.Seal([]byte("s1"))
	if err != nil || string(sealed) != "new:s1" {
		t.Fatalf("sealed as %q, %v; want new:s1", sealed, err)
	}
	for _, stored := range []string{"new:s1", "old:s2"} {
		if opened, err := sealer.Open([]byte(stored)); err != nil || string(opened) != stored[strings.Index(stored, ":")+1:] {
			t.Errorf("Open(%q) = %q, %v", stored, opened, err)
		}
	}
	if _, err := sealer.Open([]byte("gone:s3")); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Errorf("a secret of a scheme with no sealer gave %v, want an error naming the scheme", err)
	}
	if _, err := sealer.Open([]byte("other:s4")); err == nil {
		t.Error("a secret of no scheme opened")
	}
}

// The plaintext marker is a copy of the one particles writes, so this fails
// if particles changes it.
func TestPlaintextSealedMatchesWhatParticlesStores(t *testing.T) {
	stored, err := prtsqlite.PlaintextSealer{}.Seal([]byte("sk-plain"))
	if err != nil {
		t.Fatal(err)
	}
	if !credential.PlaintextSealed(stored) {
		t.Errorf("%q is not recognised as stored plainly", stored)
	}
	if credential.PlaintextSealed([]byte("sk-plain")) {
		t.Error("a bare secret is recognised as stored plainly")
	}
}
