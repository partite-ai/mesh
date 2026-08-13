package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync/atomic"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/sse"
)

type legacySSESession struct {
	baseSession
	url     *url.URL
	client  *http.Client
	postURL string
	events  chan any
	cancel  atomic.Pointer[context.CancelFunc]
	valid   atomic.Bool
}

var _ ConnectionSession = (*legacySSESession)(nil)

func newLegacySSESession(
	url *url.URL,
	client *http.Client,
) *legacySSESession {
	return &legacySSESession{
		url:    url,
		client: client,
		events: make(chan any),
	}
}

func (s *legacySSESession) start(ctx context.Context) error {
	connCtx, cancel := context.WithCancel(context.Background())

	// Cancel the start if the original context is cancelled before the session is initiated.
	// We can't use the passed context for the SSE connection context, because the SSE connection
	// can outlive the original context.
	methodDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			cancel()
		case <-methodDone:
		}
	}()
	defer close(methodDone)

	// Create HTTP request for SSE connection
	req, err := http.NewRequestWithContext(connCtx, http.MethodGet, s.url.String(), nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		log.Error(ctx, "failed to send request", "status", resp.Status)
		return fmt.Errorf("failed to send request: %s", resp.Status)
	}

	// Process the SSE stream
	go s.handleEventStream(connCtx, resp.Body)

	// Wait for the endpoint event to be received
waitForEndpoint:
	for {
		var evt any
		select {
		case <-ctx.Done():
			cancel()
			return ctx.Err()
		case evt = <-s.events:
		}

		switch e := evt.(type) {
		case setEndpointRequest:
			s.postURL = string(e)
			u, err := url.Parse(string(e))
			if err != nil {
				return fmt.Errorf("failed to parse endpoint URL: %w", err)
			}
			s.postURL = s.url.ResolveReference(u).String()
			break waitForEndpoint
		case logMessage:
			log.Debug(ctx, string(e))
		case error:
			log.Error(ctx, "error in event stream", "error", e)
			return e
		default:
			return fmt.Errorf("unexpected event type: %T", e)
		}
	}
	s.cancel.Store(&cancel)
	s.valid.Store(true)
	return nil
}

func (s *legacySSESession) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.baseSession.getTools(ctx, s.sendRequest)
}

func (s *legacySSESession) sendRequest(
	ctx context.Context,
	request *jsonRPCRequest,
) (*JSONRPCResponse, error) {
	requestContent, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Create HTTP request
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.postURL, bytes.NewReader(requestContent))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Set headers
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		log.Error(ctx, "failed to send request", "status", resp.Status)
		return nil, &responseStatusError{code: resp.StatusCode}
	}

	for {
		evt := <-s.events
		switch e := evt.(type) {
		case *JSONRPCResponse:
			return e, nil
		case logMessage:
			log.Debug(ctx, string(e))
		case error:
			log.Error(ctx, "error in event stream", "error", e)
			return nil, e
		case *jsonRPCNotification:
			log.Debug(ctx, "received notification", "method", e.Method)
		case *jsonRPCRequest:
			log.Warn(ctx, "received request", "method", e.Method)
		default:
			log.Warn(ctx, "unknown event type", "type", fmt.Sprintf("%T", e))
		}
	}
}

func (s *legacySSESession) sendNotification(
	ctx context.Context,
	notif *jsonRPCNotification,
) error {
	requestContent, err := json.Marshal(notif)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	// Create HTTP request
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.postURL, bytes.NewReader(requestContent))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	// Set headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		log.Error(ctx, "failed to send request", "status", resp.Status)
		return fmt.Errorf("failed to send request: %s", resp.Status)
	}

	return nil
}

func (s *legacySSESession) destroy(ctx context.Context) error {
	if cancel := s.cancel.Swap(nil); cancel != nil {
		(*cancel)()
		s.valid.Store(false)
	}
	return nil
}

func (s *legacySSESession) isValid() bool {
	return s.valid.Load()
}

func (s *legacySSESession) handleEventStream(ctx context.Context, body io.ReadCloser) {
	defer body.Close()
	defer s.valid.Store(false)
eventLoop:
	for event, err := range sse.ReadEventStream(body) {
		if err != nil {
			if ctx.Err() != nil {
				// Context was cancelled, exit the loop
				return
			}
			s.events <- fmt.Errorf("failed to read SSE stream: %w", err)
			return
		}

		switch event.Type {
		case "endpoint":
			s.events <- setEndpointRequest(event.Data)
			continue eventLoop
		case "message":
			var message struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Method  string          `json:"method"`
				Params  json.RawMessage `json:"params"`
				Result  json.RawMessage `json:"result"`
				Error   json.RawMessage `json:"error"`
			}

			if err := json.Unmarshal([]byte(event.Data), &message); err != nil {
				s.events <- fmt.Errorf("failed to unmarshal SSE event: %w", err)
				continue eventLoop
			}
			if message.JSONRPC != "2.0" {
				s.events <- fmt.Errorf("invalid JSON-RPC version: %s", message.JSONRPC)
				continue eventLoop
			}
			if message.Result != nil {
				s.events <- &JSONRPCResponse{
					JSONRPC: message.JSONRPC,
					ID:      string(message.ID),
					Result:  message.Result,
				}
				continue eventLoop
			}

			if message.Error != nil {
				var errResponse jsonRPCError
				if err := json.Unmarshal(message.Error, &errResponse); err != nil {
					s.events <- fmt.Errorf("failed to unmarshal error response: %w", err)
					continue eventLoop
				}
				s.events <- &JSONRPCResponse{
					JSONRPC: message.JSONRPC,
					ID:      string(message.ID),
					Error:   &errResponse,
				}
				continue eventLoop
			}

			if message.Method != "" {
				if message.ID != nil {
					// FUTURE: Handle requests if needed
				} else {
					switch message.Method {
					case "notifications/tools/list_changed":
						s.resetTools()
					}
				}
				continue eventLoop
			}
		default:
			s.events <- logMessage(fmt.Sprintf("unknown SSE event type: %s", event.Type))
		}
	}
}

type setEndpointRequest string
type logMessage string
