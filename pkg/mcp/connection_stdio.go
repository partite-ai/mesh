package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
)

type StdioExecution interface {
	Start(ctx context.Context) (string, io.WriteCloser, io.Reader, io.Reader, error)
	Wait() error
}

type StdioExecutor interface {
	Execute(ctx context.Context, command string, args []string, environ []string) (StdioExecution, error)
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
	exc, err := c.executor.Execute(ctx, c.command, c.args, c.environ)
	if err != nil {
		return nil, fmt.Errorf("failed to execute command: %w", err)
	}

	return &stdioSession{
		exec:        exc,
		fromServer:  make(chan any, 1),
		toServer:    make(chan any),
		writeResult: make(chan error),
		done:        make(chan struct{}),
	}, nil
}

type localStdioExecutor struct {
}

func NewLocalStdioExecutor() *localStdioExecutor {
	return &localStdioExecutor{}
}

func (e *localStdioExecutor) Execute(ctx context.Context, command string, args []string, environ []string) (StdioExecution, error) {
	return &localStdioExecution{
		command: command,
		args:    args,
		environ: environ,
	}, nil
}

type localStdioExecution struct {
	command string
	args    []string
	environ []string
	cmd     *exec.Cmd
}

func (e *localStdioExecution) Start(ctx context.Context) (string, io.WriteCloser, io.Reader, io.Reader, error) {
	cmd := exec.Command(e.command, e.args...)
	cmd.Env = e.environ
	stdinW, err := cmd.StdinPipe()
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("failed to create stdin pipe: %w", err)
	}
	stdoutR, err := cmd.StdoutPipe()
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("failed to create stdout pipe: %w", err)
	}
	stderrR, err := cmd.StderrPipe()
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("failed to create stderr pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return "", nil, nil, nil, fmt.Errorf("failed to start command: %w", err)
	}

	e.cmd = cmd

	return fmt.Sprint(cmd.Process.Pid), stdinW, stdoutR, stderrR, nil
}

func (e *localStdioExecution) Wait() error {
	if e.cmd == nil {
		return fmt.Errorf("execution not started")
	}
	return e.cmd.Wait()
}

type stdioSession struct {
	baseSession
	exec StdioExecution

	logger      *slog.Logger
	fromServer  chan any
	toServer    chan any
	writeResult chan error
	done        chan struct{}
}

var _ ConnectionSession = (*stdioSession)(nil)

func (s *stdioSession) start(ctx context.Context) error {
	pid, stdinW, stdoutR, stderrR, err := s.exec.Start(ctx)
	if err != nil {
		return fmt.Errorf("failed to start execution: %w", err)
	}

	s.logger = slog.Default().With(
		"component", "mcp_stdio_connection",
		"process_id", pid,
	)

	go s.handleServerStdout(stdoutR)
	go s.handleServerStderr(stderrR)
	go s.handleServerStdin(stdinW)

	go func() {
		s.exec.Wait()
		close(s.done)
	}()

	return nil
}

func (s *stdioSession) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.baseSession.getTools(ctx, s.sendRequest)
}

func (s *stdioSession) sendRequest(
	ctx context.Context,
	request *jsonRPCRequest,
) (*JSONRPCResponse, error) {
	err := s.write(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case message := <-s.fromServer:
			switch msg := message.(type) {
			case error:
				return nil, msg
			case *JSONRPCResponse:
				if msg.ID == request.ID {
					return msg, nil
				}
			case *jsonRPCRequest:
				s.logger.Debug("received request", "method", msg.Method, "params", msg.Params)
			}
		}
	}
}

func (s *stdioSession) sendNotification(
	ctx context.Context,
	notif *jsonRPCNotification,
) error {
	return s.write(ctx, notif)
}

func (s *stdioSession) destroy(ctx context.Context) error {
	select {
	case <-s.done:
	default:
		close(s.done)
	}
	close(s.toServer)
	return nil
}

func (s *stdioSession) isValid() bool {
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

func (s *stdioSession) write(ctx context.Context, msg any) error {
	select {
	case <-s.done:
		return fmt.Errorf("session is not valid")
	default:
	}
	select {
	case s.toServer <- msg:
		break
	case <-ctx.Done():
		return ctx.Err()
	}

	select {
	case err := <-s.writeResult:
		if err != nil {
			return fmt.Errorf("failed to write message: %w", err)
		}
	case <-ctx.Done():
		return ctx.Err()
	}

	return nil
}

func (s *stdioSession) handleServerStdout(stdout io.Reader) {
	defer close(s.fromServer)

	bufR := bufio.NewReader(stdout)
	for {
		line, err := bufR.ReadBytes('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			s.fromServer <- fmt.Errorf("failed to read line: %w", err)
			continue
		}
		var message jsonRPCMessage
		err = json.Unmarshal(line, &message)

		if err != nil {
			if err == io.EOF {
				break
			}
			s.fromServer <- fmt.Errorf("failed to decode message: %w", err)
			continue
		}

		if message.ID != "" && message.Method != "" {
			// Request
			// FUTURE: Handle inbound requests if needed
		} else if message.ID == "" && message.Method != "" {
			// Notification
			switch message.Method {
			case "notifications/tools/list_changed":
				s.resetTools()
			}
		} else if message.ID != "" && message.Method == "" {
			// Response
			s.fromServer <- &JSONRPCResponse{
				JSONRPC: message.JSONRPC,
				ID:      message.ID,
				Result:  message.Result,
				Error:   message.Error,
			}
		} else {
			s.fromServer <- fmt.Errorf("invalid message format: %s", string(line))
			continue
		}
	}
}

func (s *stdioSession) handleServerStderr(stderr io.Reader) {
	bufR := bufio.NewReader(stderr)
	logger := s.logger.With("stream", "stderr")
	for {
		line, err := bufR.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			continue
		}

		logger.Error(line)
	}
}

func (s *stdioSession) handleServerStdin(stdin io.WriteCloser) {
	defer stdin.Close()
	enc := json.NewEncoder(stdin)
	for message := range s.toServer {
		err := enc.Encode(message)
		if err != nil {
			s.writeResult <- fmt.Errorf("failed to send message: %w", err)
		} else {
			s.writeResult <- nil
		}
	}
}
