package mcp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os/exec"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// StdioExecutor decides how a stdio MCP server is run. It is an interface so a
// deployment can run servers somewhere other than this host, or refuse to run
// them at all.
type StdioExecutor interface {
	// Transport builds the transport for one run of a server. Transports are
	// single-use, so each session gets its own.
	Transport(ctx context.Context, command string, args []string, environ []string) (sdk.Transport, error)
}

type stdioConnection struct {
	id       string
	executor StdioExecutor
	command  string
	args     []string
	environ  []string
}

func NewStdioConnection(id string, executor StdioExecutor, command string, args []string, environ []string) *stdioConnection {
	return &stdioConnection{
		id:       id,
		executor: executor,
		command:  command,
		args:     args,
		environ:  environ,
	}
}

func (c *stdioConnection) ID() string {
	return c.id
}

func (c *stdioConnection) createSession(ctx context.Context) (ConnectionSession, error) {
	transport, err := c.executor.Transport(ctx, c.command, c.args, c.environ)
	if err != nil {
		return nil, fmt.Errorf("failed to prepare MCP server execution: %w", err)
	}

	// On stdio there is no status code to drive era detection, so the SDK probes
	// with server/discover and falls back to the initialize handshake.
	return newSDKSession(transport, nil), nil
}

// localStdioExecutor runs MCP servers as child processes of this one.
type localStdioExecutor struct{}

func NewLocalStdioExecutor() *localStdioExecutor {
	return &localStdioExecutor{}
}

func (e *localStdioExecutor) Transport(ctx context.Context, command string, args []string, environ []string) (sdk.Transport, error) {
	cmd := exec.Command(command, args...)
	cmd.Env = environ

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create stderr pipe: %w", err)
	}
	go logServerStderr(stderr, slog.Default().With(
		"component", "mcp_stdio_server",
		"command", command,
	))

	// CommandTransport starts the process on connect and, on close, follows the
	// shutdown the stdio transport prescribes: close stdin, wait, then escalate
	// to SIGTERM and SIGKILL if the server does not exit.
	return &sdk.CommandTransport{Command: cmd}, nil
}

// logServerStderr forwards a server's diagnostics. stdio servers use stderr for
// all logging, not only errors, so this is not logged at error level.
func logServerStderr(stderr io.Reader, logger *slog.Logger) {
	logger = logger.With("stream", "stderr")
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if line := scanner.Text(); line != "" {
			logger.Info(line)
		}
	}
}
