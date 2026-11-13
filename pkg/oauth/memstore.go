package oauth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// memExchangeLifetime is how long a MemExchangeStore keeps an exchange.
const memExchangeLifetime = 15 * time.Minute

// MemExchangeStore is an in-memory ExchangeStore with TTL cleanup. Suitable
// for single-node mesh deployments where the OAuth flow is initiated and
// completed by the same process.
type MemExchangeStore struct {
	mu        sync.Mutex
	store     map[string]*exchangeState
	cleanDone chan struct{}
}

var _ ExchangeStore = (*MemExchangeStore)(nil)

func NewMemExchangeStore() *MemExchangeStore {
	cleanDone := make(chan struct{})

	s := &MemExchangeStore{
		store:     make(map[string]*exchangeState),
		cleanDone: cleanDone,
	}

	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				now := time.Now()
				func() {
					s.mu.Lock()
					defer s.mu.Unlock()

					for id, st := range s.store {
						if st.deadline.Before(now) {
							delete(s.store, id)
						}
					}
				}()
			case <-cleanDone:
				return
			}
		}
	}()

	return s
}

func (s *MemExchangeStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cleanDone != nil {
		close(s.cleanDone)
		s.cleanDone = nil
	}
}

func (s *MemExchangeStore) Store(ctx context.Context, exch *Exchange) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exchangeID := generateExchangeID()
	s.store[exchangeID] = &exchangeState{
		exch:     exch,
		deadline: time.Now().Add(memExchangeLifetime),
	}
	return exchangeID, nil
}

func (s *MemExchangeStore) Get(ctx context.Context, exchangeID string) (*Exchange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, ok := s.store[exchangeID]
	if !ok {
		return nil, fmt.Errorf("exchange not found: %s", exchangeID)
	}
	return state.exch, nil
}

func (s *MemExchangeStore) Status(ctx context.Context, exchangeID string) (ExchangeState, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, ok := s.store[exchangeID]
	if !ok {
		return ExchangePending, "", fmt.Errorf("exchange not found: %s", exchangeID)
	}
	switch {
	case !state.done:
		return ExchangePending, "", nil
	case state.success:
		return ExchangeCompleted, "", nil
	}
	return ExchangeFailed, state.message, nil
}

func (s *MemExchangeStore) Fail(ctx context.Context, exchangeID string, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exchange, ok := s.store[exchangeID]
	if !ok {
		return fmt.Errorf("exchange not found: %s", exchangeID)
	}
	if exchange.done {
		return fmt.Errorf("exchange already completed: %s", exchangeID)
	}
	exchange.success = false
	exchange.message = message
	exchange.done = true
	return nil
}

func (s *MemExchangeStore) Complete(ctx context.Context, exchangeID string, token *oauth2.Token) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	exchange, ok := s.store[exchangeID]
	if !ok {
		return fmt.Errorf("exchange not found: %s", exchangeID)
	}
	if exchange.done {
		return fmt.Errorf("exchange already completed: %s", exchangeID)
	}
	exchange.success = true
	exchange.token = token
	exchange.done = true
	return nil
}

func (s *MemExchangeStore) ExchangeLifetime() time.Duration {
	return memExchangeLifetime
}

func (s *MemExchangeStore) Consume(ctx context.Context, exchangeID string) (*ClientInfo, *oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	clientInfo, token, err := s.completed(exchangeID)
	if err != nil {
		return nil, nil, err
	}
	delete(s.store, exchangeID)
	return clientInfo, token, nil
}

func (s *MemExchangeStore) Peek(ctx context.Context, exchangeID string) (*ClientInfo, *oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.completed(exchangeID)
}

// completed reads a successfully completed exchange. Callers hold the lock.
func (s *MemExchangeStore) completed(exchangeID string) (*ClientInfo, *oauth2.Token, error) {
	state, ok := s.store[exchangeID]
	if !ok {
		return nil, nil, fmt.Errorf("exchange not found: %s", exchangeID)
	}
	if !state.done {
		return nil, nil, fmt.Errorf("exchange not completed: %s", exchangeID)
	}
	if !state.success {
		if state.message == "" {
			return nil, nil, fmt.Errorf("exchange failed: %s", exchangeID)
		}
		return nil, nil, errors.New(state.message)
	}

	return &ClientInfo{
		ClientID:                state.exch.ClientID,
		ClientSecret:            state.exch.ClientSecret,
		TokenURL:                state.exch.TokenURL,
		Scopes:                  state.exch.Scopes,
		Expiry:                  state.exch.ClientExpiry,
		TokenEndpointAuthMethod: state.exch.TokenEndpointAuthMethod,
	}, state.token, nil
}

type exchangeState struct {
	exch     *Exchange
	success  bool
	message  string
	token    *oauth2.Token
	deadline time.Time
	done     bool
}
