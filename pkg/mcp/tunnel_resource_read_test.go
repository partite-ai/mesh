package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A read through a tunnel is queued as resources/read for a relay whose server
// reads resources, and its reply is decoded.
func TestTunnelReadResourceQueuesForAReadingRelay(t *testing.T) {
	store := newFakeQueueStore()
	store.reply = `{"contents":[{"uri":"doc://1","mimeType":"text/plain","text":"hello"}]}`
	session := newTunnelSession(t, store, &RelaySession{})

	result, err := session.readResource(context.Background(), "doc://1")
	if err != nil {
		t.Fatalf("readResource: %v", err)
	}
	if len(result.Contents) != 1 || result.Contents[0].Text != "hello" {
		t.Fatalf("contents = %+v", result.Contents)
	}

	queued := store.queued()
	if len(queued) != 1 {
		t.Fatalf("queued %d requests, want 1", len(queued))
	}
	if method := queuedMethod(t, queued[0].request); method != "resources/read" {
		t.Errorf("queued method = %q, want resources/read", method)
	}
	if queued[0].request.RequiredCapability != "resources" || queued[0].request.RequiredToolHash != "" {
		t.Errorf("queued request = %+v, want it routed by the resources capability", queued[0].request)
	}
}

// An async read is queued with the key its reply resumes the run by.
func TestTunnelReadResourceAsyncQueuesWithItsKey(t *testing.T) {
	store := newFakeQueueStore()
	session := newTunnelSession(t, store, &RelaySession{}).(asyncTransport)

	key := serializable.NewMap(serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")})
	if err := session.readResourceAsync(context.Background(), "doc://1", key); err != nil {
		t.Fatalf("readResourceAsync: %v", err)
	}
	queued := store.queued()
	if len(queued) != 1 || queued[0].correlationKey == nil {
		t.Fatalf("queued = %+v", queued)
	}
	if !strings.Contains(string(queued[0].request.Message), `"uri":"doc://1"`) {
		t.Errorf("queued message = %s", queued[0].request.Message)
	}
	if queued[0].request.RequiredCapability != "resources" {
		t.Errorf("required capability = %q", queued[0].request.RequiredCapability)
	}
}

func readKey(handle string, offset, limit int) serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "conversation_id", Value: serializable.VString("convo-1")},
		serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")},
		serializable.ObjectProperty{Key: "resource_read", Value: serializable.NewMap(
			serializable.ObjectProperty{Key: "handle", Value: serializable.VString(handle)},
			serializable.ObjectProperty{Key: "offset", Value: serializable.VInt(offset)},
			serializable.ObjectProperty{Key: "limit", Value: serializable.VInt(limit)},
		)},
	)
}

// A read's reply becomes the read output: the resource, then the part of its
// text that was asked for.
func TestQueuedReadReplyBecomesTheReadOutput(t *testing.T) {
	gateway := &Gateway{}
	reply := &QueueRequest{Message: json.RawMessage(
		`{"jsonrpc":"2.0","id":"req-1","result":{"contents":[{"uri":"doc://1","mimeType":"text/plain","text":"hello world"}]}}`)}

	response, err := gateway.CreateQueuedReplyResponse(context.Background(), reply, readKey("r3", 6, 5))
	if err != nil {
		t.Fatal(err)
	}
	if response.IsError || len(response.Output) != 2 {
		t.Fatalf("response = %+v", response)
	}
	if ref, ok := response.Output[0].(serializable.VReference); !ok || ref.Type() != resource.ReferenceType || ref.ID() != "r3" {
		t.Errorf("output 0 = %v, want a reference to r3", response.Output[0])
	}
	if response.Output[1] != serializable.VString("world") {
		t.Errorf("output 1 = %v, want the part asked for", response.Output[1])
	}
}

// An error the server answers with is a failed read or call the agent sees,
// not a failure to deliver.
func TestQueuedErrorReplyIsAnErrorResponse(t *testing.T) {
	gateway := &Gateway{}
	reply := &QueueRequest{Message: json.RawMessage(
		`{"jsonrpc":"2.0","id":"req-1","error":{"code":-32002,"message":"Resource not found"}}`)}

	for name, key := range map[string]serializable.Value{
		"read":      readKey("r1", 0, 0),
		"tool call": serializable.NewMap(serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")}),
	} {
		response, err := gateway.CreateQueuedReplyResponse(context.Background(), reply, key)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !response.IsError || len(response.Output) != 1 {
			t.Fatalf("%s: response = %+v", name, response)
		}
		if text, _ := response.Output[0].(serializable.VString); !strings.Contains(string(text), "Resource not found") {
			t.Errorf("%s: output = %v", name, response.Output[0])
		}
	}
}

// A tool call's reply becomes its tool result.
func TestQueuedToolReplyBecomesTheToolResult(t *testing.T) {
	gateway := &Gateway{}
	reply := &QueueRequest{Message: json.RawMessage(
		`{"jsonrpc":"2.0","id":"req-1","result":{"content":[{"type":"text","text":"done"}]}}`)}
	key := serializable.NewMap(serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")})

	response, err := gateway.CreateQueuedReplyResponse(context.Background(), reply, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Output) != 1 || response.Output[0] != serializable.VString("done") {
		t.Fatalf("response = %+v", response)
	}
}
