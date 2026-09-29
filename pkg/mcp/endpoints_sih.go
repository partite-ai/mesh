package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/optional"
)

type McpSIHEndpoints struct {
	mux                 *http.ServeMux
	requestStore        QueueRequestStore
	authzChecker        authz.ScopeChecker
	sihRuntimeInfoStore SIHConnectionRuntimeInfoStore
}

func NewMcpSIHEndpoints(
	requestStore QueueRequestStore,
	authzChecker authz.ScopeChecker,
	sihRuntimeInfoStore SIHConnectionRuntimeInfoStore,
) *McpSIHEndpoints {
	mux := http.NewServeMux()

	s := &McpSIHEndpoints{
		mux:                 mux,
		requestStore:        requestStore,
		authzChecker:        authzChecker,
		sihRuntimeInfoStore: sihRuntimeInfoStore,
	}

	mux.Handle("GET /mcp/sih/connections/{connectionID}/initialize", http.HandlerFunc(s.validateAccess(s.handleGetSihInitializeRequest)))
	mux.Handle("POST /mcp/sih/connections/{connectionID}/requests", http.HandlerFunc(s.validateAccess(s.handleGetOutboundRequests)))
	mux.Handle("POST /mcp/sih/connections/{connectionID}/submit", http.HandlerFunc(s.validateAccess(s.handleSubmitInboundRequests)))
	mux.Handle("POST /mcp/sih/connections/{connectionID}/requests/{requestID}/extend", http.HandlerFunc(s.validateAccess(s.handleExtendRequestTimeout)))

	return s
}

func (s *McpSIHEndpoints) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *McpSIHEndpoints) handleGetSihInitializeRequest(w http.ResponseWriter, r *http.Request) {
	message, err := encodeInitializeRequest("$earlyInit")
	if err != nil {
		log.LogAttrs(r.Context(), log.LevelError, "failed to build initialize request", log.Any("error", err))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(message)
}

func (s *McpSIHEndpoints) handleGetOutboundRequests(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	var leaseTime optional.Optional[time.Duration]
	if leaseParam := r.URL.Query().Get("lease"); leaseParam != "" {
		dur, err := time.ParseDuration(leaseParam)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			respBody, _ := json.Marshal(map[string]string{
				"error": "invalid lease duration",
			})
			http.Error(w, string(respBody), http.StatusBadRequest)
			return
		}
		leaseTime = optional.Of(dur)
	}

	var runtimeInfo struct {
		Initialize *sdk.InitializeResult `json:"initialize,omitempty"`
		Tools      *sdk.ListToolsResult  `json:"tools,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&runtimeInfo); err != nil {
		log.LogAttrs(r.Context(), log.LevelError, "failed to decode runtime info", log.Any("error", err))
		http.Error(w, "invalid request format", http.StatusBadRequest)
		return
	}

	if runtimeInfo.Initialize == nil {
		log.LogAttrs(r.Context(), log.LevelError, "missing initialize response in request body")
		http.Error(w, "missing initialize response", http.StatusBadRequest)
		return
	}

	// The tools wire format is identical across the revisions this gateway
	// speaks, so any version the remote server reports is accepted as-is.
	if runtimeInfo.Initialize.ProtocolVersion == "" {
		log.LogAttrs(r.Context(), log.LevelError, "missing MCP protocol version")
		http.Error(w, "missing MCP protocol version", http.StatusBadRequest)
		return
	}

	if runtimeInfo.Initialize.Capabilities == nil || runtimeInfo.Initialize.Capabilities.Tools == nil {
		log.LogAttrs(r.Context(), log.LevelError, "server does not support tools")
		http.Error(w, "server does not support tools", http.StatusBadRequest)
		return
	}

	var tools []*ToolDefinition
	if runtimeInfo.Tools != nil {
		for _, tool := range runtimeInfo.Tools.Tools {
			definition, err := toolDefinitionFromSDK(tool)
			if err != nil {
				log.LogAttrs(r.Context(), log.LevelError, "invalid tool definition", log.Any("error", err))
				http.Error(w, "invalid tool definition", http.StatusBadRequest)
				return
			}
			if definition == nil {
				continue
			}
			tools = append(tools, definition)
		}
	}

	removeRuntimeInfo, err := s.sihRuntimeInfoStore.AddConnectionRuntimeInfo(r.Context(), r.PathValue("connectionID"), &SIHConnectionRuntimeInfo{
		ProtocolVersion: runtimeInfo.Initialize.ProtocolVersion,
		Tools:           tools,
	})

	if err != nil {
		log.LogAttrs(r.Context(), log.LevelError, "failed to add connection runtime info", log.Any("error", err))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer removeRuntimeInfo()

	w.Header().Set("Content-Type", "text/event-stream")
	connectionID := r.PathValue("connectionID")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)

sendEvents:
	for {
		eventType, req, err := s.getRequestOrKeepAlive(r.Context(), connectionID, leaseTime)
		if err != nil {
			if r.Context().Err() != nil {
				// client disconnected
				return
			}

			log.LogAttrs(r.Context(), log.LevelError, "failed to get queue request", log.Any("error", err))
			_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", `{"error": "internal error"}`)
			rc.Flush()
			return
		}

		switch eventType {
		case "request", "notification":
			message := map[string]any{
				"message": req.Message,
			}
			if req.SessionID != "" {
				message["client_session_id"] = req.SessionID
			}
			eventData, err := json.Marshal(message)

			if err != nil {
				log.LogAttrs(r.Context(), log.LevelError, "failed to marshal request data", log.Any("error", err))
				continue sendEvents
			}

			_, err = fmt.Fprintf(w, "event: message\ndata: %s\n\n", string(eventData))
			if err != nil {
				if r.Context().Err() != nil {
					// client disconnected
					return
				}

				log.LogAttrs(r.Context(), log.LevelError, "failed to write connection request", log.Any("error", err))
				return
			}
		case "session_termination":
			// Session termination event
			_, err = fmt.Fprintf(w, "event: session_termination\ndata: %s\n\n", req.SessionID)
			if err != nil {
				if r.Context().Err() != nil {
					// client disconnected
					return
				}

				log.LogAttrs(r.Context(), log.LevelError, "failed to write session termination event", log.Any("error", err))
				return
			}
		case "keep_alive":
			// Keep-alive event
			_, err = fmt.Fprintf(w, "event: keep_alive\ndata: {}\n\n")
			if err != nil {
				if r.Context().Err() != nil {
					// client disconnected
					return
				}

				log.LogAttrs(r.Context(), log.LevelError, "failed to write keep-alive event", log.Any("error", err))
				return
			}
		}
		err = rc.Flush()
		if err != nil {
			if r.Context().Err() != nil {
				// client disconnected
				return
			}
			log.LogAttrs(r.Context(), log.LevelError, "failed to flush response", log.Any("error", err))
			return
		}
	}
}

func (s *McpSIHEndpoints) getRequestOrKeepAlive(ctx context.Context, connectionID string, leaseTime optional.Optional[time.Duration]) (string, *QueueRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	eventType, req, err := s.requestStore.TakeOutboundRequest(ctx, connectionID, leaseTime)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "keep_alive", nil, nil
		}
		return "", nil, err
	}
	return eventType, req, nil
}

func (s *McpSIHEndpoints) handleSubmitInboundRequests(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")

	connectionID := r.PathValue("connectionID")
	sessionID := r.Header.Get("Mcp-Session-Id")

	rawMessage, err := io.ReadAll(r.Body)
	if err != nil {
		log.LogAttrs(r.Context(), log.LevelError, "failed to read inbound request body", log.Any("error", err))
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}

	message, err := sdkjsonrpc.DecodeMessage(rawMessage)
	if err != nil {
		log.LogAttrs(r.Context(), log.LevelError, "failed to decode inbound request", log.Any("error", err))
		http.Error(w, "invalid request format", http.StatusBadRequest)
		return
	}

	// A request or notification from the server, rather than a reply to us.
	if _, ok := message.(*sdkjsonrpc.Request); ok {
		if sessionID != "" {
			if err := s.requestStore.AddInboundRequest(r.Context(), connectionID, &QueueRequest{
				SessionID: sessionID,
				Message:   rawMessage,
			}); err != nil {
				log.LogAttrs(r.Context(), log.LevelError, "failed to add inbound request", log.Any("error", err))
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}

	response, ok := message.(*sdkjsonrpc.Response)
	if !ok {
		log.LogAttrs(r.Context(), log.LevelError, "unexpected inbound message type")
		http.Error(w, "invalid request format", http.StatusBadRequest)
		return
	}

	requestID, ok := response.ID.Raw().(string)
	if !ok {
		log.LogAttrs(r.Context(), log.LevelError, "inbound response has a non-string id")
		http.Error(w, "invalid request id", http.StatusBadRequest)
		return
	}

	err = s.requestStore.AddInboundResponse(r.Context(), connectionID, requestID, &QueueRequest{
		SessionID: sessionID,
		Message:   rawMessage,
	})
	if err != nil {
		log.LogAttrs(r.Context(), log.LevelError, "failed to add inbound response", log.Any("error", err))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusAccepted)
}

func (s *McpSIHEndpoints) handleExtendRequestTimeout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")

	connectionID := r.PathValue("connectionID")
	requestID := r.PathValue("requestID")

	var leaseTime optional.Optional[time.Duration]
	if leaseParam := r.URL.Query().Get("lease"); leaseParam != "" {
		dur, err := time.ParseDuration(leaseParam)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			respBody, _ := json.Marshal(map[string]string{
				"error": "invalid lease duration",
			})
			http.Error(w, string(respBody), http.StatusBadRequest)
			return
		}
		leaseTime = optional.Of(dur)
	}

	err := s.requestStore.ExtendOutboundRequestLease(r.Context(), connectionID, requestID, leaseTime)
	if err != nil {
		log.LogAttrs(r.Context(), log.LevelError, "failed to extend request lease", log.Any("error", err))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusAccepted)
}

func (s *McpSIHEndpoints) validateAccess(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		connectionID := r.PathValue("connectionID")
		if !s.authzChecker.CheckScope(r.Context(), authz.ScopeMcpConnectionConnect, connectionID) {
			log.LogAttrs(r.Context(), log.LevelError, "unauthorized access to MCP connection", log.String("connectionID", connectionID))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		next(w, r)
	}
}
