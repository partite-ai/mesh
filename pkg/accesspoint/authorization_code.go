package accesspoint

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/credential"
)

// authorizationCodeLifetime is how long a code lasts. A client trades it for
// a token as soon as it is sent back with it.
const authorizationCodeLifetime = time.Minute

// authorizationCodeKeyLabel derives the key that signs codes from an access
// point's signing key. Codes are not JWTs and not signed with the signing key
// itself, so a code can never be taken for a token.
const authorizationCodeKeyLabel = "access point authorization code"

// errInvalidCode reports a code that is malformed, expired, signed by no key
// of the access point, or for another client or redirect URI.
var errInvalidCode = errors.New("invalid authorization code")

// authorizationCode is what a code holds. Mesh keeps nothing about a code it
// gave out: the code carries everything the token endpoint checks, signed.
type authorizationCode struct {
	KeyID         string `json:"kid"`
	ClientID      string `json:"client_id"`
	RedirectURI   string `json:"redirect_uri"`
	CodeChallenge string `json:"code_challenge"`
	ExpiresAt     int64  `json:"exp"`
}

// issueAuthorizationCode signs code with key, which also sets its key ID.
func issueAuthorizationCode(key credential.SigningKey, code authorizationCode) (string, error) {
	code.KeyID = key.ID
	encoded, err := json.Marshal(code)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(encoded)
	return payload + "." + base64.RawURLEncoding.EncodeToString(authorizationCodeMAC(key, payload)), nil
}

// readAuthorizationCode checks that signed is a code one of keys signed and
// that it has not expired at now, and returns what it holds.
func readAuthorizationCode(keys []credential.SigningKey, signed string, now time.Time) (*authorizationCode, error) {
	payload, mac, ok := strings.Cut(signed, ".")
	if !ok {
		return nil, errInvalidCode
	}
	decodedMAC, err := base64.RawURLEncoding.DecodeString(mac)
	if err != nil {
		return nil, errInvalidCode
	}
	encoded, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, errInvalidCode
	}
	var code authorizationCode
	if err := json.Unmarshal(encoded, &code); err != nil {
		return nil, errInvalidCode
	}
	for _, key := range keys {
		if key.ID != code.KeyID {
			continue
		}
		if !hmac.Equal(decodedMAC, authorizationCodeMAC(key, payload)) {
			return nil, errInvalidCode
		}
		if !now.Before(time.Unix(code.ExpiresAt, 0)) {
			return nil, errInvalidCode
		}
		return &code, nil
	}
	return nil, errInvalidCode
}

func authorizationCodeMAC(key credential.SigningKey, payload string) []byte {
	derive := hmac.New(sha256.New, key.Secret)
	derive.Write([]byte(authorizationCodeKeyLabel))
	sign := hmac.New(sha256.New, derive.Sum(nil))
	sign.Write([]byte(payload))
	return sign.Sum(nil)
}

// codeVerifierMatches reports whether verifier is the PKCE code verifier
// whose S256 challenge is challenge (RFC 7636 4.6).
func codeVerifierMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}
