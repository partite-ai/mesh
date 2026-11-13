package credential

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// MethodSigningKeys is the method of a signing key set: HMAC keys that sign
// and check tokens. Each key is a secret whose role is the key's ID.
const MethodSigningKeys = "signing_keys"

// SigningKeyRotation is when a signing key set gets a new key and deletes the
// keys it replaced.
type SigningKeyRotation struct {
	// SignFor is how long a key signs before a new one replaces it.
	SignFor time.Duration
	// CheckFor is how long a replaced key still checks tokens. It is at least
	// the lifetime of the tokens the keys sign, so every token a key signed
	// expires before the key is deleted.
	CheckFor time.Duration
}

// SigningKey is a 256-bit HMAC key. The current key signs and has no
// RetiredAt; a replaced key only checks, until CheckFor after RetiredAt.
type SigningKey struct {
	ID        string
	Secret    []byte
	CreatedAt time.Time
	RetiredAt time.Time
}

// SigningKeys is a signing key set: its current key and the keys it replaced.
type SigningKeys struct {
	Rotation SigningKeyRotation
	Keys     []SigningKey
}

// Current returns the key that signs, if there is one.
func (s *SigningKeys) Current() (SigningKey, bool) {
	for _, key := range s.Keys {
		if key.RetiredAt.IsZero() {
			return key, true
		}
	}
	return SigningKey{}, false
}

// Checking returns the keys that may check a token at now.
func (s *SigningKeys) Checking(now time.Time) []SigningKey {
	var checking []SigningKey
	for _, key := range s.Keys {
		if key.RetiredAt.IsZero() || now.Before(key.RetiredAt.Add(s.Rotation.CheckFor)) {
			checking = append(checking, key)
		}
	}
	return checking
}

// due reports whether the set needs writing at now: it has no current key,
// the current key has signed for SignFor, or a replaced key is past CheckFor.
func (s *SigningKeys) due(now time.Time) bool {
	current, ok := s.Current()
	if !ok || !now.Before(current.CreatedAt.Add(s.Rotation.SignFor)) {
		return true
	}
	return len(s.Checking(now)) != len(s.Keys)
}

// rotated returns the set with a new current key. The old current key keeps
// checking for CheckFor unless dropPrevious is set. Replaced keys past
// CheckFor are dropped either way.
func (s *SigningKeys) rotated(now time.Time, dropPrevious bool) (*SigningKeys, error) {
	next, err := newSigningKey(now)
	if err != nil {
		return nil, err
	}
	rotated := &SigningKeys{Rotation: s.Rotation, Keys: []SigningKey{next}}
	if dropPrevious {
		return rotated, nil
	}
	for _, key := range s.Checking(now) {
		if key.RetiredAt.IsZero() {
			key.RetiredAt = now
		}
		rotated.Keys = append(rotated.Keys, key)
	}
	return rotated, nil
}

// refreshed returns the set as it should be stored at now: rotated when the
// current key is missing or has signed for SignFor, and without replaced keys
// past CheckFor.
func (s *SigningKeys) refreshed(now time.Time) (*SigningKeys, error) {
	current, ok := s.Current()
	if !ok || !now.Before(current.CreatedAt.Add(s.Rotation.SignFor)) {
		return s.rotated(now, false)
	}
	return &SigningKeys{Rotation: s.Rotation, Keys: s.Checking(now)}, nil
}

func newSigningKey(now time.Time) (SigningKey, error) {
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return SigningKey{}, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return SigningKey{}, err
	}
	return SigningKey{ID: hex.EncodeToString(id), Secret: secret, CreatedAt: now}, nil
}

// signingKeysMetadata is what a signing key set stores beside its secrets.
type signingKeysMetadata struct {
	SignForSeconds  int64                `json:"sign_for_seconds"`
	CheckForSeconds int64                `json:"check_for_seconds"`
	Keys            []signingKeyMetadata `json:"keys"`
}

type signingKeyMetadata struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	RetiredAt time.Time `json:"retired_at,omitzero"`
}

// credential returns the set as a credential to store.
func (s *SigningKeys) credential() (*Credential, error) {
	metadata := signingKeysMetadata{
		SignForSeconds:  int64(s.Rotation.SignFor / time.Second),
		CheckForSeconds: int64(s.Rotation.CheckFor / time.Second),
		Keys:            []signingKeyMetadata{},
	}
	secrets := map[SecretRole][]byte{}
	for _, key := range s.Keys {
		metadata.Keys = append(metadata.Keys, signingKeyMetadata{ID: key.ID, CreatedAt: key.CreatedAt, RetiredAt: key.RetiredAt})
		secrets[SecretRole(key.ID)] = key.Secret
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	return &Credential{Method: MethodSigningKeys, Metadata: encoded, Secrets: secrets}, nil
}

// ReadSigningKeys reads a signing key set from a credential's method and
// metadata, taking each key from secret.
func ReadSigningKeys(method string, metadata json.RawMessage, secret func(role SecretRole) ([]byte, error)) (*SigningKeys, error) {
	if method != MethodSigningKeys {
		return nil, fmt.Errorf("the credential is not a signing key set: its method is %q", method)
	}
	var stored signingKeysMetadata
	if err := json.Unmarshal(metadata, &stored); err != nil {
		return nil, fmt.Errorf("read the signing key metadata: %w", err)
	}
	set := &SigningKeys{
		Rotation: SigningKeyRotation{
			SignFor:  time.Duration(stored.SignForSeconds) * time.Second,
			CheckFor: time.Duration(stored.CheckForSeconds) * time.Second,
		},
		Keys: make([]SigningKey, 0, len(stored.Keys)),
	}
	for _, key := range stored.Keys {
		value, err := secret(SecretRole(key.ID))
		if err != nil {
			return nil, fmt.Errorf("read signing key %s: %w", key.ID, err)
		}
		set.Keys = append(set.Keys, SigningKey{ID: key.ID, Secret: value, CreatedAt: key.CreatedAt, RetiredAt: key.RetiredAt})
	}
	return set, nil
}

// signingKeys reads the signing key set a credential holds.
func (s *Stored) signingKeys() (*SigningKeys, error) {
	return ReadSigningKeys(s.Method, s.Metadata, func(role SecretRole) ([]byte, error) {
		value, ok := s.Secrets[role]
		if !ok {
			return nil, ErrNotFound
		}
		return value, nil
	})
}
