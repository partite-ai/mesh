package mcp

import (
	"context"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
)

// PoolableConnection is a connection whose transport is worth keeping open
// between uses.
//
// Opening one costs an initialize exchange, so a connection that serves many
// conversations should not pay it each time. Nothing about the transport belongs
// to a conversation, which is why the pool is keyed by the connection and not by
// who is calling.
type PoolableConnection interface {
	Connection

	// poolKey identifies the configuration a pooled transport was opened against.
	// An empty key means do not pool: a connection assembled for one operation,
	// with credentials that are not the stored ones, must not be shared with
	// anything.
	poolKey() string
}

// ConnectionPool keeps one open transport per connection configuration.
//
// It is a performance mechanism and nothing more. What a server holds against a
// transport is either nothing, for a stateless server, or something no
// conversation should be inheriting. Conversations are not tracked at all.
type ConnectionPool struct {
	idleTimeout time.Duration

	mu     sync.Mutex
	open   map[string]*pooledTransport
	closed bool
	done   chan struct{}
}

type pooledTransport struct {
	transport ConnectionTransport
	// users is how many callers hold the transport and haven't released it.
	// The reaper leaves a transport open while anyone holds it, however long
	// a call on it runs.
	users    int
	lastUsed time.Time
}

func NewConnectionPool(idleTimeout time.Duration) *ConnectionPool {
	p := &ConnectionPool{
		idleTimeout: idleTimeout,
		open:        make(map[string]*pooledTransport),
		done:        make(chan struct{}),
	}
	go p.reapIdle()
	return p
}

func (p *ConnectionPool) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	open := p.open
	p.open = make(map[string]*pooledTransport)
	p.mu.Unlock()

	close(p.done)
	for _, entry := range open {
		_ = entry.transport.close(context.Background())
	}
}

// Transport returns a started transport for a connection, and the function that
// finishes with it.
//
// A poolable connection hands back a shared transport and a release that keeps it
// open. Anything else gets one of its own, and releasing closes it.
func (p *ConnectionPool) transport(ctx context.Context, connection Connection, req *transportRequest) (ConnectionTransport, func(), error) {
	key := ""
	if poolable, ok := connection.(PoolableConnection); ok {
		key = poolable.poolKey()
	}
	if key == "" {
		transport, err := openTransport(ctx, connection, req)
		if err != nil {
			return nil, nil, err
		}
		return transport, func() {
			// Teardown outlives the request it belongs to.
			go func() {
				closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if err := transport.close(closeCtx); err != nil {
					log.Info(closeCtx, "failed to release a transport", "error", err)
				}
			}()
		}, nil
	}

	if transport, release := p.take(key); transport != nil {
		return transport, release, nil
	}

	transport, err := openTransport(ctx, connection, req)
	if err != nil {
		return nil, nil, err
	}
	transport, release := p.keep(key, transport)
	return transport, release, nil
}

// take returns the open transport for a key, if there is a usable one, and the
// function that finishes with it.
//
// One whose peer dropped it is discarded rather than handed out: nothing revives it,
// and the caller opens a replacement.
func (p *ConnectionPool) take(key string) (ConnectionTransport, func()) {
	p.mu.Lock()
	entry, ok := p.open[key]
	if !ok || p.closed {
		p.mu.Unlock()
		return nil, nil
	}
	if !entry.transport.alive() {
		delete(p.open, key)
		p.mu.Unlock()
		_ = entry.transport.close(context.Background())
		return nil, nil
	}
	transport, release := p.lend(entry)
	p.mu.Unlock()
	return transport, release
}

// keep pools a transport just opened for key, and returns the transport the
// caller uses and the function that finishes with it.
//
// Another caller may have opened one first. Then the caller uses that one and
// this one is closed, so a key never holds two. A closed pool keeps nothing,
// and the caller's own transport is closed when it is released.
func (p *ConnectionPool) keep(key string, transport ConnectionTransport) (ConnectionTransport, func()) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return transport, func() { _ = transport.close(context.Background()) }
	}
	existing, ok := p.open[key]
	if ok && existing.transport.alive() {
		kept, release := p.lend(existing)
		p.mu.Unlock()
		_ = transport.close(context.Background())
		return kept, release
	}
	entry := &pooledTransport{transport: transport}
	p.open[key] = entry
	_, release := p.lend(entry)
	p.mu.Unlock()
	if ok {
		_ = existing.transport.close(context.Background())
	}
	return transport, release
}

// lend hands an entry's transport to one more caller, and returns the function
// with which the caller gives it back. It runs with p.mu held.
func (p *ConnectionPool) lend(entry *pooledTransport) (ConnectionTransport, func()) {
	entry.users++
	entry.lastUsed = time.Now()
	return entry.transport, func() {
		p.mu.Lock()
		entry.users--
		entry.lastUsed = time.Now()
		p.mu.Unlock()
	}
}

func (p *ConnectionPool) reapIdle() {
	if p.idleTimeout <= 0 {
		return
	}
	ticker := time.NewTicker(p.idleTimeout / 4)
	defer ticker.Stop()

	for {
		select {
		case <-p.done:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-p.idleTimeout)

			p.mu.Lock()
			var stale []ConnectionTransport
			for key, entry := range p.open {
				idle := entry.users == 0 && entry.lastUsed.Before(cutoff)
				if idle || !entry.transport.alive() {
					delete(p.open, key)
					stale = append(stale, entry.transport)
				}
			}
			p.mu.Unlock()

			for _, transport := range stale {
				if err := transport.close(context.Background()); err != nil {
					log.Info(context.Background(), "failed to release an idle transport", "error", err)
				}
			}
		}
	}
}
