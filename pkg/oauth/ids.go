package oauth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
)

// generateExchangeID returns a random opaque ID used as both the store key
// and the OAuth `state` value.
func generateExchangeID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("oauth: failed to generate random bytes")
	}
	return hex.EncodeToString(b)
}

// GeneratePKCECode returns a random RFC 7636 code verifier suitable for the
// PKCE S256 challenge.
func GeneratePKCECode() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
