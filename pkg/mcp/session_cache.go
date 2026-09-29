package mcp

import (
	"context"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
)

// SessionCache holds live MCP sessions for the duration of a conversation.
// Sessions are process-local: a stdio session owns a subprocess and an HTTP
// session may hold a server-minted session id, neither of which can be handed
// to another process. A conversation that resumes on a different replica gets a
// fresh session, which costs one initialize round trip.
type SessionCache interface {
	SetConversationSession(ctx context.Context, connectionID string, convID string, session ConnectionSession) error
	GetConversationSession(ctx context.Context, connectionID string, convID string) (ConnectionSession, error)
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
	key := conversationConnectionKey{connectionID, convID}

	s.mu.Lock()
	entry, exists := s.byConversationConnectionKey[key]
	if !exists {
		s.mu.Unlock()
		return nil, nil
	}

	// A session whose peer has gone cannot be revived. Without this the TTL
	// refresh below would keep it cached for as long as the conversation kept
	// failing against it, because the TTL measures idleness rather than health.
	if !entry.session.alive() {
		delete(s.byConversationConnectionKey, key)
		s.mu.Unlock()

		if err := entry.session.destroy(ctx); err != nil {
			log.Error(ctx, "failed to release a dead session", "connectionID", connectionID, "convID", convID, "error", err)
		}
		// Reporting a miss makes the caller establish a replacement.
		return nil, nil
	}

	entry.expiresAt = time.Now().Add(s.sessionTTL)
	s.mu.Unlock()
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
