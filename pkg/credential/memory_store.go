package credential

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"golang.org/x/oauth2"
)

// MemoryStore is a Store that keeps its credentials in memory.
type MemoryStore struct {
	mu     sync.Mutex
	stored map[Key]*memoryCredential

	// updateMu keeps updates from overlapping.
	updateMu sync.Mutex
}

var _ Store = (*MemoryStore)(nil)

type memoryCredential struct {
	method   string
	metadata []byte
	oauth    *OAuth
	token    *oauth2.Token
	secrets  map[SecretRole][]byte
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{stored: map[Key]*memoryCredential{}}
}

func (s *MemoryStore) Describe(_ context.Context, key Key) (*Description, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.stored[key]
	if !ok {
		return nil, ErrNotFound
	}
	return stored.describe(key), nil
}

func (s *MemoryStore) List(_ context.Context, owner Owner) ([]*Description, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var described []*Description
	for key, stored := range s.stored {
		if key.Owner == owner {
			described = append(described, stored.describe(key))
		}
	}
	slices.SortFunc(described, func(a, b *Description) int { return strings.Compare(a.Key.Name, b.Key.Name) })
	return described, nil
}

func (s *MemoryStore) Secret(_ context.Context, key Key, role SecretRole) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.stored[key]
	if !ok {
		return nil, ErrNotFound
	}
	value, ok := stored.secrets[role]
	if !ok {
		return nil, ErrNotFound
	}
	return slices.Clone(value), nil
}

func (s *MemoryStore) AccessToken(_ context.Context, key Key) (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.stored[key]
	if !ok {
		return nil, ErrNotFound
	}
	if stored.token == nil {
		return nil, nil
	}
	token := *stored.token
	return &token, nil
}

func (s *MemoryStore) renewal(key Key) (*Renewal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.stored[key]
	if !ok {
		return nil, ErrNotFound
	}
	return stored.renewal(), nil
}

func (stored *memoryCredential) renewal() *Renewal {
	current := &Renewal{
		ClientSecret: slices.Clone(stored.secrets[SecretRoleClientSecret]),
		RefreshToken: slices.Clone(stored.secrets[SecretRoleRefreshToken]),
	}
	if stored.oauth != nil {
		grant := *stored.oauth
		current.OAuth = &grant
	}
	if stored.token != nil {
		token := *stored.token
		current.Token = &token
	}
	return current
}

func (s *MemoryStore) Renew(ctx context.Context, key Key, renew func(ctx context.Context, current *Renewal) (*oauth2.Token, error)) (*oauth2.Token, error) {
	current, err := s.renewal(key)
	if err != nil {
		return nil, err
	}
	token, err := renew(ctx, current)
	if err != nil {
		return nil, err
	}
	if token == nil {
		return current.Token, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.stored[key]
	if !ok {
		return nil, ErrNotFound
	}
	if now := stored.renewal(); !renewsStored(current, now) {
		return replacedDuringRenewal(now)
	}
	if token.RefreshToken != "" {
		stored.secrets[SecretRoleRefreshToken] = []byte(token.RefreshToken)
	}
	stored.token = &oauth2.Token{AccessToken: token.AccessToken, TokenType: token.TokenType, Expiry: token.Expiry}
	renewed := *stored.token
	return &renewed, nil
}

func (s *MemoryStore) ForgetAccessToken(_ context.Context, key Key, accessToken string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.stored[key]
	if !ok {
		return ErrNotFound
	}
	if stored.token != nil && stored.token.AccessToken == accessToken {
		stored.token = nil
	}
	return nil
}

func (s *MemoryStore) Put(_ context.Context, key Key, credential *Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := &memoryCredential{
		method:   credential.Method,
		metadata: slices.Clone(credential.Metadata),
		secrets:  map[SecretRole][]byte{},
	}
	if len(next.metadata) == 0 {
		next.metadata = []byte("{}")
	}
	if credential.OAuth != nil {
		grant := *credential.OAuth
		next.oauth = &grant
	}
	if prior, ok := s.stored[key]; ok && prior.method == credential.Method {
		maps.Copy(next.secrets, prior.secrets)
		next.token = prior.token
		// Tokens are issued under a grant, so a new grant makes them useless.
		if !reflect.DeepEqual(prior.oauth, next.oauth) {
			next.token = nil
			delete(next.secrets, SecretRoleRefreshToken)
		}
	}
	for role, value := range credential.Secrets {
		next.secrets[role] = slices.Clone(value)
	}
	if credential.Token != nil {
		next.token = &oauth2.Token{
			AccessToken: credential.Token.AccessToken,
			TokenType:   credential.Token.TokenType,
			Expiry:      credential.Token.Expiry,
		}
		// A refresh token belongs to the token it came with.
		delete(next.secrets, SecretRoleRefreshToken)
		if credential.Token.RefreshToken != "" {
			next.secrets[SecretRoleRefreshToken] = []byte(credential.Token.RefreshToken)
		}
	}
	s.stored[key] = next
	return nil
}

func (s *MemoryStore) Delete(_ context.Context, key Key) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.stored, key)
	return nil
}

func (s *MemoryStore) DeleteOwner(_ context.Context, owner Owner) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.stored {
		if key.Owner == owner {
			delete(s.stored, key)
		}
	}
	return nil
}

func (c *memoryCredential) describe(key Key) *Description {
	roles := slices.Collect(maps.Keys(c.secrets))
	if c.token != nil {
		roles = append(roles, SecretRoleAccessToken)
	}
	slices.Sort(roles)
	var grant *OAuth
	if c.oauth != nil {
		copied := *c.oauth
		grant = &copied
	}
	return &Description{
		Key:      key,
		Method:   c.method,
		Metadata: slices.Clone(c.metadata),
		OAuth:    grant,
		Roles:    roles,
	}
}

func (s *MemoryStore) Read(_ context.Context, key Key) (*Stored, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.stored[key]
	if !ok {
		return nil, ErrNotFound
	}
	return stored.read(), nil
}

func (s *MemoryStore) Update(ctx context.Context, key Key, change func(current *Stored) (*Credential, error)) error {
	// The lock is held while change runs, so updates of a credential take
	// turns.
	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	current, err := s.Read(ctx, key)
	if err != nil {
		return err
	}
	next, err := change(current)
	if err != nil || next == nil {
		return err
	}
	if err := s.Put(ctx, key, next); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for role := range current.Secrets {
		if _, ok := next.Secrets[role]; !ok {
			delete(s.stored[key].secrets, role)
		}
	}
	return nil
}

func (s *MemoryStore) FindKeys(_ context.Context, method string) ([]Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []Key
	for key, stored := range s.stored {
		if stored.method == method {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func (c *memoryCredential) read() *Stored {
	secrets := map[SecretRole][]byte{}
	for role, value := range c.secrets {
		secrets[role] = slices.Clone(value)
	}
	return &Stored{Method: c.method, Metadata: slices.Clone(c.metadata), Secrets: secrets}
}
