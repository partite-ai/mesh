package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"net/url"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/asset/memstore"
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

// A read's reply becomes the read output: a read result that holds the part
// of the text that was asked for.
func TestQueuedReadReplyBecomesTheReadOutput(t *testing.T) {
	gateway := &Gateway{assetStore: memstore.New()}
	reply := &QueueRequest{Message: json.RawMessage(
		`{"jsonrpc":"2.0","id":"req-1","result":{"contents":[{"uri":"doc://1","mimeType":"text/plain","text":"hello world"}]}}`)}

	response, err := gateway.queuedReplyResponse(context.Background(), reply.Message, "conn-1", &queuedRead{Handle: "r3", URI: "doc://1", Offset: 6, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if response.IsError || len(response.Output) != 1 {
		t.Fatalf("response = %+v", response)
	}
	read, ok := response.Output[0].(*resource.ReadResult)
	if !ok {
		t.Fatalf("output 0 = %T, want a read result", response.Output[0])
	}
	if s := read.Summary(); s.Of != "r3" || s.Offset.Value() != 6 || s.Limit.Value() != 5 {
		t.Errorf("summary = %+v, want a read of r3 from 6 for 5", s)
	}
	if data, err := asset.ReadAll(context.Background(), read.Asset()); err != nil || string(data) != "world" {
		t.Errorf("content = %q, %v, want the part asked for", data, err)
	}
}

// A read that returns contents under other URIs only, such as a directory's
// files, says what the read resource holds, and each one is a resource of the
// connection that came with its content.
func TestReadOfADirectoryAddsWhatItHolds(t *testing.T) {
	gateway := &Gateway{assetStore: memstore.New()}
	result := &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{
		{URI: "file:///src/a.go", MIMEType: "text/x-go", Text: "package a"},
		{URI: "file:///src/b.go", MIMEType: "text/x-go", Text: "package b"},
	}}

	output, err := gateway.readOutput(context.Background(), "conn-1", &queuedRead{Handle: "r2", URI: "file:///src/"}, result)
	if err != nil {
		t.Fatal(err)
	}
	if len(output) != 3 || output[0] != serializable.VString("r2 holds these:") {
		t.Fatalf("output = %v, want what r2 holds", output)
	}
	for i, want := range []string{"a.go", "b.go"} {
		file, ok := output[i+1].(*resource.Embedded)
		if !ok {
			t.Fatalf("output %d = %T, want an embedded resource", i+1, output[i+1])
		}
		if file.Summary().Name != want || file.ServerReadRequest().ConnectionID != "conn-1" {
			t.Errorf("output %d = %s of %s", i+1, file.Summary().Name, file.ServerReadRequest().ConnectionID)
		}
	}
}

// Null contents from a server that breaks the protocol are skipped, not read.
func TestAReadSkipsNullContents(t *testing.T) {
	gateway := &Gateway{assetStore: memstore.New()}
	result := &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{
		nil,
		{URI: "file:///notes.txt", MIMEType: "text/plain", Text: "hello"},
		nil,
	}}

	output, err := gateway.readOutput(context.Background(), "conn-1", &queuedRead{Handle: "r2", URI: "file:///other.txt"}, result)
	if err != nil {
		t.Fatal(err)
	}
	if len(output) != 1 {
		t.Fatalf("output = %v, want the one read", output)
	}
	if _, ok := output[0].(*resource.ReadResult); !ok {
		t.Errorf("output 0 = %T, want a read result", output[0])
	}
}

// An error the server answers with is a failed read or call the agent sees,
// not a failure to deliver.
func TestQueuedErrorReplyIsAnErrorResponse(t *testing.T) {
	gateway := &Gateway{}
	reply := &QueueRequest{Message: json.RawMessage(
		`{"jsonrpc":"2.0","id":"req-1","error":{"code":-32002,"message":"Resource not found"}}`)}

	for name, read := range map[string]*queuedRead{
		"read":      {Handle: "r1"},
		"tool call": nil,
	} {
		response, err := gateway.queuedReplyResponse(context.Background(), reply.Message, "conn-1", read)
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
	response, err := gateway.queuedReplyResponse(context.Background(), reply.Message, "conn-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Output) != 1 || response.Output[0] != serializable.VString("done") {
		t.Fatalf("response = %+v", response)
	}
}

// A queued tool result that needs input this client cannot give fails the
// call, not the request: the agent is told, and the run continues.
func TestAQueuedReplyThatNeedsInputFailsTheCall(t *testing.T) {
	gateway := &Gateway{}
	request := &queuedReplyRequest{gateway: gateway, connectionID: "conn-1",
		reply: externaltool.ResumeResponse{Value: serializable.VString(
			`{"jsonrpc":"2.0","id":"rpc-1","result":{"resultType":"input_required","inputRequests":{"login":{"method":"elicitation/create","params":{}}}}}`)}}
	result, err := request.Commit(context.Background(), nil, nil)
	if err != nil {
		t.Fatalf("Commit failed, which fails the request: %v", err)
	}
	response, ok := result.Reply()
	if !ok || !response.IsError || len(response.Output) == 0 || !strings.Contains(fmt.Sprint(response.Output[0]), "additional input") {
		t.Errorf("response = %+v, want a failed call that says the server asked for input", response)
	}
}

// A reply that cannot be read fails the call, so the run continues.
func TestUnreadableQueuedReplyFailsTheCall(t *testing.T) {
	gateway := &Gateway{}
	request := &queuedReplyRequest{gateway: gateway, connectionID: "conn-1",
		reply: externaltool.ResumeResponse{Value: serializable.VString(`{"jsonrpc":"2.0","id":"rpc-1","result":{"content":"not a list"}}`)}}
	result, err := request.Commit(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, ok := result.Reply()
	if !ok || !response.IsError || len(response.Output) == 0 || !strings.Contains(fmt.Sprint(response.Output[0]), "could not be read") {
		t.Errorf("response = %+v, want a failed call that says the reply could not be read", response)
	}
}

// A queued call resumed with its reply is not made again: the gateway opens
// no connection, and the reply is the call's result.
func TestAQueuedCallResumedWithItsReplyIsNotMadeAgain(t *testing.T) {
	gateway := &Gateway{}
	toolURL, err := url.Parse("mcp://conn-1/slow")
	if err != nil {
		t.Fatal(err)
	}
	request, err := gateway.ResumeToolRequest(context.Background(), &externaltool.ResumeRequest{
		ToolURL:  toolURL,
		WaitName: replyWaitName,
		Response: externaltool.ResumeResponse{
			Value: serializable.VString(`{"jsonrpc":"2.0","id":"req-1","result":{"content":[{"type":"text","text":"done"}]}}`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := request.Perform(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := request.Commit(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, ok := result.Reply()
	if !ok || len(response.Output) != 1 || response.Output[0] != serializable.VString("done") {
		t.Errorf("response = %+v, want the reply's result", response)
	}
}

// A queued read resumed with its reply reads the part of the resource it
// saved when it was queued, by the URI and connection it saved.
func TestAQueuedReadResumesWithWhatItSaved(t *testing.T) {
	tool := &ResourceReadTool{gateway: &Gateway{assetStore: memstore.New()}}
	request, err := tool.ResumeToolRequest(context.Background(), &externaltool.ResumeRequest{
		WaitName: replyWaitName,
		State: serializable.NewMap(
			serializable.ObjectProperty{Key: "handle", Value: serializable.VString("r3")},
			serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")},
			serializable.ObjectProperty{Key: "uri", Value: serializable.VString("doc://1")},
			serializable.ObjectProperty{Key: "offset", Value: serializable.VInt(6)},
			serializable.ObjectProperty{Key: "limit", Value: serializable.VInt(5)},
		),
		Response: externaltool.ResumeResponse{Value: serializable.VString(
			`{"jsonrpc":"2.0","id":"req-1","result":{"contents":[{"uri":"doc://1","mimeType":"text/plain","text":"hello world"}]}}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := request.Commit(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, ok := result.Reply()
	if !ok || response.IsError || len(response.Output) != 1 {
		t.Fatalf("response = %+v, want one read result", response)
	}
	read, ok := response.Output[0].(*resource.ReadResult)
	if !ok {
		t.Fatalf("output = %T, want a read result", response.Output[0])
	}
	if data, err := asset.ReadAll(context.Background(), read.Asset()); err != nil || string(data) != "world" || read.Summary().Of != "r3" {
		t.Errorf("read = %q of %s, %v, want r3's text from offset 6 for 5", data, read.Summary().Of, err)
	}
}

// A queued call's reply that the server marked an error is a failed call.
func TestAQueuedReplyKeepsTheToolsError(t *testing.T) {
	request := &queuedReplyRequest{gateway: &Gateway{}, connectionID: "conn-1",
		reply: externaltool.ResumeResponse{Value: serializable.VString(`{"jsonrpc":"2.0","id":"req-1","result":{"isError":true,"content":[{"type":"text","text":"no such order"}]}}`)}}
	result, err := request.Commit(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, ok := result.Reply()
	if !ok || !response.IsError || len(response.Output) != 1 || response.Output[0] != serializable.VString("no such order") {
		t.Errorf("response = %+v, want a failed call with the tool's text", response)
	}
}
