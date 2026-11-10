package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/log"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TunnelConnection is a connection served by relays.
//
// A caller that reports on relays asserts for this rather than being handed the
// runtime info store, so the store stays an implementation detail of the
// transport.
type TunnelConnection interface {
	Connection

	// AttachedRelays returns the relays serving one of this connection's
	// subscriptions. It does not wait for one: nothing serving is a normal state
	// and an empty result says so.
	AttachedRelays(ctx context.Context, subscriptionID string) ([]*RelaySession, error)
}

// ExploreTarget is the server a one-off operation runs against.
//
// The connection may have been assembled from settings a caller supplied rather
// than loaded from storage, which is how a connection can be exercised while it
// is still being configured.
type ExploreTarget struct {
	Connection Connection

	// Tags stand in for a conversation's tags, which is what decides the
	// subscriptions a tunnel serves this from. Other transports ignore them.
	Tags []Tag
}

// PreparedExplore is a target with what an operation on it needs from
// storage: a tunnel's subscriptions.
type PreparedExplore struct {
	connection Connection
	request    *transportRequest
}

// PrepareExplore reads what an operation on target needs. It only reads, and
// it runs in a transaction. The operation runs with none, since it waits on the
// server.
func (g *Gateway) PrepareExplore(ctx context.Context, target ExploreTarget) (*PreparedExplore, error) {
	if target.Connection == nil {
		return nil, fmt.Errorf("no connection to run against")
	}
	// No conversation id: this belongs to no conversation and is never pooled,
	// because an operator supplying credentials of their own must not have them
	// shared with anything.
	request, err := newTransportRequest(ctx, target.Connection, "", target.Tags)
	if err != nil {
		return nil, err
	}
	return &PreparedExplore{connection: target.Connection, request: request}, nil
}

// InspectTools returns the tools a target offers now.
//
// Nothing is cached and no conversation session is touched: this opens a session
// of its own and closes it again, so an operator looking at a connection cannot
// disturb a conversation using it.
func (g *Gateway) InspectTools(ctx context.Context, target *PreparedExplore) ([]*ToolDefinition, error) {
	transport, release, err := openExploreTransport(ctx, target)
	if err != nil {
		return nil, err
	}
	defer release()

	return transport.getTools(ctx)
}

// InvokeTool calls one tool on a target and returns what the server answered.
//
// A tool that reports failure answers with IsError set rather than with an error:
// the call was made and the server replied. An error means the call could not be
// made.
func (g *Gateway) InvokeTool(ctx context.Context, target *PreparedExplore, name string, arguments json.RawMessage) (*sdk.CallToolResult, error) {
	transport, release, err := openExploreTransport(ctx, target)
	if err != nil {
		return nil, err
	}
	defer release()

	// Deliberately not the async path. A caller waiting for an answer has nowhere
	// to suspend to, so a tunnel queues the call and waits for a relay to take it,
	// bounded by the context.
	// No definition hash: an operator naming a tool directly did not get it from a
	// declared list, so there is nothing to pin the call to.
	result, err := transport.callTool(ctx, &ToolCall{
		Params: &sdk.CallToolParams{Name: name, Arguments: arguments},
	})
	if err != nil {
		return nil, describeToolCallError(err)
	}
	if result == nil {
		return nil, fmt.Errorf("the tool returned no result")
	}
	return result, nil
}

// openExploreTransport opens a transport for one operation and returns the
// function that closes it.
func openExploreTransport(ctx context.Context, target *PreparedExplore) (ConnectionTransport, func(), error) {
	transport, err := openTransport(ctx, target.connection, target.request)
	if err != nil {
		return nil, nil, err
	}

	release := func() {
		// Teardown outlives the request it belongs to, so a caller that has given
		// up waiting still has its transport released.
		timeoutCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		go func() {
			defer cancel()
			if err := transport.close(timeoutCtx); err != nil {
				log.Info(timeoutCtx, "failed to release an explore transport", "error", err)
			}
		}()
	}
	return transport, release, nil
}
