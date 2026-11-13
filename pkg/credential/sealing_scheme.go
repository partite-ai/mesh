package credential

import (
	"bytes"
	"errors"
	"fmt"
)

// A SealingScheme is one way a stored secret can have been sealed: the name
// of the scheme, how to tell a secret sealed with it, and the sealer that
// opens it, which is nil when this deployment cannot open it.
type SealingScheme struct {
	Name       string
	SealedWith func(sealed []byte) bool
	Sealer     Sealer
}

// NewSchemeSealer seals new secrets with sealWith, and opens each stored
// secret with the sealer of the first of schemes it was sealed with. A
// deployment can then change how it seals secrets and still read the ones it
// sealed before.
func NewSchemeSealer(sealWith Sealer, schemes ...SealingScheme) Sealer {
	return schemeSealer{sealWith: sealWith, schemes: schemes}
}

type schemeSealer struct {
	sealWith Sealer
	schemes  []SealingScheme
}

func (s schemeSealer) Seal(plaintext []byte) ([]byte, error) {
	return s.sealWith.Seal(plaintext)
}

func (s schemeSealer) Open(sealed []byte) ([]byte, error) {
	for _, scheme := range s.schemes {
		if !scheme.SealedWith(sealed) {
			continue
		}
		if scheme.Sealer == nil {
			return nil, fmt.Errorf("the secret is sealed with the %s scheme, which this deployment cannot open", scheme.Name)
		}
		return scheme.Sealer.Open(sealed)
	}
	return nil, errors.New("the secret is sealed with no scheme this deployment knows")
}

// plaintextMarker starts every secret particles' PlaintextSealer stores. It is
// a copy of the marker in particles, which does not export it.
const plaintextMarker = "particle:plaintext:v1\n"

// PlaintextSealed reports whether a secret was stored by particles'
// PlaintextSealer.
func PlaintextSealed(sealed []byte) bool {
	return bytes.HasPrefix(sealed, []byte(plaintextMarker))
}
