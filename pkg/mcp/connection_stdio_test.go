package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// pipeTransport is a stdio MCP server wired over in-process pipes. It stands in
// for a real subprocess so a test can drive a genuine handshake and then sever
// the connection the way a crashed server would, which killing a real process
// cannot do reliably when a launcher sits in between.
type pipeTransport struct {
	mu      sync.Mutex
	methods []string

	stdinR  *io.PipeReader
	stdinW  *io.PipeWriter
	stdoutR *io.PipeReader
	stdoutW *io.PipeWriter
}

var _ sdk.Transport = (*pipeTransport)(nil)

func (t *pipeTransport) Connect(context.Context) (sdk.Connection, error) {
	t.stdinR, t.stdinW = io.Pipe()
	t.stdoutR, t.stdoutW = io.Pipe()

	go t.serve()

	return &pipeConnection{
		writer: t.stdinW,
		// Closing the read side too, because the Connection contract requires
		// Close to unblock a Read that is waiting for input.
		readCloser: t.stdoutR,
		reader:     bufio.NewReader(t.stdoutR),
	}, nil
}

func (t *pipeTransport) serve() {
	scanner := bufio.NewScanner(t.stdinR)
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			continue
		}

		t.mu.Lock()
		t.methods = append(t.methods, request.Method)
		t.mu.Unlock()

		if len(request.ID) == 0 {
			continue // Notifications get no reply.
		}

		var result string
		switch request.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}`
		case "tools/list":
			result = `{"tools":[{"name":"echo","title":"Echo","inputSchema":{"type":"object"}}]}`
		case "tools/call":
			result = `{"content":[{"type":"text","text":"ok"}]}`
		default:
			// Including server/discover: this server speaks only the legacy era,
			// so the client has to fall back to the initialize handshake.
			fmt.Fprintf(t.stdoutW, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"Method not found"}}`+"\n", request.ID)
			continue
		}
		fmt.Fprintf(t.stdoutW, `{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", request.ID, result)
	}
}

// die severs both directions, as a crashed server would.
func (t *pipeTransport) die() {
	t.stdoutW.CloseWithError(io.EOF)
	t.stdinR.CloseWithError(io.EOF)
}

func (t *pipeTransport) sawMethod(method string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, seen := range t.methods {
		if seen == method {
			return true
		}
	}
	return false
}

type pipeConnection struct {
	writer     io.WriteCloser
	readCloser io.Closer
	reader     *bufio.Reader
	writeMu    sync.Mutex
	closeOnce  sync.Once
}

func (c *pipeConnection) Read(context.Context) (sdkjsonrpc.Message, error) {
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return sdkjsonrpc.DecodeMessage(line)
}

func (c *pipeConnection) Write(_ context.Context, message sdkjsonrpc.Message) error {
	data, err := sdkjsonrpc.EncodeMessage(message)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.writer.Write(append(data, '\n'))
	return err
}

func (c *pipeConnection) Close() error {
	c.closeOnce.Do(func() {
		_ = c.writer.Close()
		_ = c.readCloser.Close()
	})
	return nil
}

func (c *pipeConnection) SessionID() string { return "" }

// stubExecutor hands back a prepared transport, or refuses.
type stubExecutor struct {
	transport sdk.Transport
	err       error
}

func (e *stubExecutor) Transport(context.Context, string, []string, []string) (sdk.Transport, error) {
	if e.err != nil {
		return nil, e.err
	}
	return e.transport, nil
}

func newPipeStdioSession(t *testing.T) (*pipeTransport, ConnectionSession) {
	t.Helper()

	transport := &pipeTransport{}
	conn := NewStdioConnection("stdio-1", &stubExecutor{transport: transport}, "server", nil, nil)

	session, err := createNewSession(context.Background(), conn)
	if err != nil {
		t.Fatalf("createNewSession: %v", err)
	}
	t.Cleanup(func() { _ = session.destroy(context.Background()) })
	return transport, session
}

// The executor seam is what lets a deployment decide how a server runs, so the
// session has to work over whatever transport it hands back.
func TestStdioSessionOverExecutorTransport(t *testing.T) {
	transport, session := newPipeStdioSession(t)
	ctx := context.Background()

	tools, err := session.getTools(ctx)
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" || tools[0].Title != "Echo" {
		t.Fatalf("tools = %+v", tools)
	}

	result, err := session.callTool(ctx, &sdk.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hi"},
	})
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}
	text, ok := result.Content[0].(*sdk.TextContent)
	if !ok || text.Text != "ok" {
		t.Fatalf("content = %+v", result.Content)
	}

	// stdio has no status codes, so era detection probes with server/discover and
	// falls back to initialize on any unrecognized error.
	if !transport.sawMethod("server/discover") {
		t.Error("client did not probe with server/discover")
	}
	if !transport.sawMethod("initialize") {
		t.Error("client did not fall back to the initialize handshake")
	}

	if !session.alive() {
		t.Error("a working session reported itself as not alive")
	}
}

// Once the server is gone the session cannot recover: nothing restarts it. The
// first failure surfaces the raw I/O error and later ones wrap
// ErrConnectionClosed, so liveness is tracked rather than inferred from errors.
func TestStdioSessionReportsItselfDeadAfterServerDies(t *testing.T) {
	transport, session := newPipeStdioSession(t)
	ctx := context.Background()

	if _, err := session.callTool(ctx, &sdk.CallToolParams{Name: "echo"}); err != nil {
		t.Fatalf("baseline callTool: %v", err)
	}

	transport.die()

	if _, err := session.callTool(ctx, &sdk.CallToolParams{Name: "echo"}); err == nil {
		t.Fatal("expected a failure after the server died")
	}
	_, err := session.callTool(ctx, &sdk.CallToolParams{Name: "echo"})
	if !errors.Is(err, sdk.ErrConnectionClosed) {
		t.Errorf("a later failure should wrap ErrConnectionClosed, got %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !session.alive() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("session still reported itself alive after the server died")
}

// An executor that refuses has to fail the handshake rather than produce a
// session that looks usable. This is the hosted path, where stdio is disabled.
func TestStdioSessionRefusedByExecutor(t *testing.T) {
	conn := NewStdioConnection("stdio-1", &stubExecutor{err: errors.New("stdio execution is disabled")}, "server", nil, nil)

	_, err := createNewSession(context.Background(), conn)
	if err == nil {
		t.Fatal("expected createNewSession to fail when the executor refuses")
	}
	if !strings.Contains(err.Error(), "stdio execution is disabled") {
		t.Errorf("error should carry the executor's reason: %v", err)
	}
}
