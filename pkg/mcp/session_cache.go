package mcp

import (
	"context"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
)

type SessionCache interface {
	SetConversationSession(ctx context.Context, connectionID string, convID string, session ConnectionSession) error
	GetConversationSession(ctx context.Context, connectionID string, convID string) (ConnectionSession, error)
}

type SessionCacheHooks interface {
	OnStateChange(ctx context.Context, state *SessionState)
	OnSessionDestroyed(ctx context.Context)
	DoLocked(ctx context.Context, fn func(state *SessionState) error) error
}

type MemorySessionCache struct {
	mu                          sync.Mutex
	sessionTTL                  time.Duration
	byConversationConnectionKey map[conversationConnectionKey]*connectionSessionEntry
	done                        chan struct{}
}

func NewMemorySessionCache(sessionTTL time.Duration) *MemorySessionCache {
	msc := &MemorySessionCache{
		sessionTTL:                  sessionTTL,
		byConversationConnectionKey: make(map[conversationConnectionKey]*connectionSessionEntry),
		done:                        make(chan struct{}),
	}

	go msc.reaper()

	return msc
}

func (s *MemorySessionCache) Close() {
	close(s.done)
}

func (s *MemorySessionCache) reaper() {
	// Run a background goroutine to periodically clean up expired sessions
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.mu.Lock()
			now := time.Now()
			var toReap []ConnectionSession

			for k, entry := range s.byConversationConnectionKey {
				if entry.expiresAt.Before(now) {
					delete(s.byConversationConnectionKey, k)
					toReap = append(toReap, entry.session)
				}
			}
			s.mu.Unlock()

			for _, session := range toReap {
				err := session.destroy(context.Background())
				if err != nil {
					log.Error(context.Background(), "failed to destroy expired session", "error", err)
				}
			}
		case <-s.done:
			// Exit the reaper goroutine
			return
		}
	}
}

func (s *MemorySessionCache) SetConversationSession(ctx context.Context, connectionID string, convID string, session ConnectionSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.byConversationConnectionKey[conversationConnectionKey{connectionID, convID}]
	if !exists {
		entry = &connectionSessionEntry{
			connectionID: connectionID,
			session:      session,
			expiresAt:    time.Now().Add(s.sessionTTL),
		}
		s.byConversationConnectionKey[conversationConnectionKey{connectionID, convID}] = entry
	} else {
		if entry.session != session {
			if err := entry.session.destroy(ctx); err != nil {
				log.Error(ctx, "failed to destroy existing session", "error", err)
			}
			entry.session = session
		}
		entry.expiresAt = time.Now().Add(s.sessionTTL)
	}

	return nil
}

func (s *MemorySessionCache) GetConversationSession(ctx context.Context, connectionID string, convID string) (ConnectionSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, exists := s.byConversationConnectionKey[conversationConnectionKey{connectionID, convID}]
	if !exists {
		return nil, nil
	}
	entry.expiresAt = time.Now().Add(s.sessionTTL)
	return entry.session, nil
}

type conversationConnectionKey struct {
	connectionID string
	convID       string
}

type connectionSessionEntry struct {
	connectionID string
	session      ConnectionSession
	expiresAt    time.Time
}
