package runtime

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	mcpqdb "github.com/partite-ai/mesh/pkg/datastore/mcpqueue"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type McpRequestStore struct {
	db                       *tx.DB
	mcpQueueRequestQueries   mcpqdb.McpQueueRequestQueries
	mcpInboundRequestQueries mcpqdb.McpInboundRequestQueries
	changeNotifier           changenotifier.ChangeNotifier
}

func NewMcpRequestStore(db *tx.DB, changeNotifier changenotifier.ChangeNotifier) *McpRequestStore {
	mcpRequestQueries := mcpqdb.NewMcpQueueRequestQueries(db)
	mcpInboundRequestQueries := mcpqdb.NewMcpInboundRequestQueries(db)
	return &McpRequestStore{
		db:                       db,
		mcpQueueRequestQueries:   mcpRequestQueries,
		mcpInboundRequestQueries: mcpInboundRequestQueries,
		changeNotifier:           changeNotifier,
	}
}

func (s *McpRequestStore) CreateRequest(ctx context.Context, connectionID, requestID string, responseCorrelationKey serializable.Value, message *mcp.QueueRequest) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	_, err = s.mcpQueueRequestQueries.CreateMcpQueueRequest(ctx, &mcpqdb.McpQueueRequestCreateParams{
		RequestType:            mcpqdb.McpRequestTypeRequest,
		ConnectionID:           connectionID,
		Status:                 mcpqdb.McpRequestStatusNew,
		RequestID:              optional.Of(requestID),
		Message:                message,
		ResponseCorrelationKey: responseCorrelationKey,
	})
	if err != nil {
		return err
	}
	return commit()
}

func (s *McpRequestStore) CreateNotification(ctx context.Context, connectionID string, message *mcp.QueueRequest) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	_, err = s.mcpQueueRequestQueries.CreateMcpQueueRequest(ctx, &mcpqdb.McpQueueRequestCreateParams{
		RequestType:  mcpqdb.McpRequestTypeNotification,
		ConnectionID: connectionID,
		Status:       mcpqdb.McpRequestStatusNew,
		Message:      message,
	})
	if err != nil {
		return err
	}
	return commit()
}

func (s *McpRequestStore) CreateSessionTermination(ctx context.Context, connectionID, sessionID string) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	_, err = s.mcpQueueRequestQueries.CreateMcpQueueRequest(ctx, &mcpqdb.McpQueueRequestCreateParams{
		RequestType:  mcpqdb.McpRequestTypeSessionTermination,
		ConnectionID: connectionID,
		Status:       mcpqdb.McpRequestStatusNew,
		Message: &mcp.QueueRequest{
			SessionID: sessionID,
			Message:   nil,
		},
	})
	if err != nil {
		return err
	}
	return commit()
}

func (s *McpRequestStore) TakeOutboundRequest(ctx context.Context, connectionID string, leaseTime optional.Optional[time.Duration]) (string, *mcp.QueueRequest, error) {
	computeRedeliveryTime := func() time.Time {
		redeliverAt := time.Now()
		if leaseTime.HasValue() {
			redeliverAt = redeliverAt.Add(leaseTime.Value())
		} else {
			redeliverAt = redeliverAt.Add(30 * time.Second) // Default lease time if not specified
		}
		return redeliverAt
	}

	sub := s.changeNotifier.Subscribe(changenotifier.EventTypeInsert, "mcp_queue_request", changenotifier.StringEq("connection_id", connectionID))
	defer sub.Close()

	request, err := changenotifier.Poll(ctx, sub, func(ctx context.Context) (*mcpqdb.DeliverMcpQueueRequestForConnectionResult, bool, error) {
		ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
		if err != nil {
			return nil, false, err
		}
		defer done()

		request, err := s.mcpQueueRequestQueries.DeliverMcpQueueRequestForConnection(ctx, connectionID, computeRedeliveryTime())
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, nil // No request available
			}
			return nil, false, err // Some other error
		}

		err = commit()
		if err != nil {
			return nil, false, err
		}
		return request, true, nil // Request found
	})

	if err != nil {
		return "", nil, err
	}

	var requestType string
	switch request.RequestType {
	case mcpqdb.McpRequestTypeRequest:
		requestType = "request"
	case mcpqdb.McpRequestTypeNotification:
		requestType = "notification"
	case mcpqdb.McpRequestTypeSessionTermination:
		requestType = "session_termination"
	}
	return requestType, request.Message, nil
}

func (s *McpRequestStore) ExtendOutboundRequestLease(ctx context.Context, connectionID, requestID string, leaseTime optional.Optional[time.Duration]) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	redeliverAt := time.Now()
	if leaseTime.HasValue() {
		redeliverAt = redeliverAt.Add(leaseTime.Value())
	} else {
		redeliverAt = redeliverAt.Add(30 * time.Second) // Default lease time if not specified
	}

	err = s.mcpQueueRequestQueries.UpdateMcpQueueRequestRedeliverAt(ctx, connectionID, requestID, redeliverAt)
	if err != nil {
		return err
	}
	return commit()
}

func (s *McpRequestStore) AddInboundResponse(ctx context.Context, connectionID, requestID string, content *mcp.QueueRequest) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	err = s.mcpQueueRequestQueries.DeliverMcpQueueResponseForConnectionRequestID(ctx, &mcpqdb.DeliverMcpQueueResponseParams{
		ConnectionID: connectionID,
		RequestID:    requestID,
		Response:     content,
	})
	if err != nil {
		return err
	}

	return commit()
}

func (s *McpRequestStore) AwaitResponse(ctx context.Context, connectionID, requestID string) (*mcp.QueueRequest, error) {
	reqID, err := func() (mcpqdb.McpQueueRequestID, error) {
		ctx, _, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
		if err != nil {
			return 0, err
		}
		defer done()
		return s.mcpQueueRequestQueries.GetIDForConnectionRequest(ctx, connectionID, requestID)
	}()
	if err != nil {
		return nil, err
	}

	sub := s.changeNotifier.Subscribe(changenotifier.EventTypeUpdate, "mcp_queue_request", changenotifier.IdEq(reqID), changenotifier.IntEq("status", int64(mcpqdb.McpRequestStatusResponseDelivered)))
	defer sub.Close()
	return changenotifier.Poll(ctx, sub, func(ctx context.Context) (*mcp.QueueRequest, bool, error) {
		ctx, _, done, err := s.db.TransactionCtx(ctx, nil)
		if err != nil {
			return nil, false, err
		}
		defer done()
		resp, err := s.mcpQueueRequestQueries.GetQueueRequestResponse(ctx, connectionID, requestID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, nil // No response yet
			}
			return nil, false, err // Some other error
		}

		return resp.Response, true, nil // Response found
	})
}

func (s *McpRequestStore) AddInboundRequest(ctx context.Context, connectionID string, content *mcp.QueueRequest) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	_, err = s.mcpInboundRequestQueries.CreateMcpInboundRequest(ctx, &mcpqdb.McpInboundRequestCreateParams{
		ConnectionID: connectionID,
		SessionID:    content.SessionID,
		Message:      content,
	})
	if err != nil {
		return err
	}

	return commit()
}

func (s *McpRequestStore) TakeInboundRequest(ctx context.Context, connectionID, sessionID string) (*mcp.QueueRequest, error) {
	sub := s.changeNotifier.Subscribe(changenotifier.EventTypeInsert, "mcp_inbound_request", changenotifier.StringEq("connection_id", connectionID), changenotifier.StringEq("session_id", sessionID))
	defer sub.Close()
	return changenotifier.Poll(ctx, sub, func(ctx context.Context) (*mcp.QueueRequest, bool, error) {
		ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
		if err != nil {
			return nil, false, err
		}
		defer done()
		result, err := s.mcpInboundRequestQueries.DeliverMcpInboundRequestForConnection(ctx, connectionID, sessionID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, nil // No inbound request available
			}
			return nil, false, err // Some other error
		}
		err = commit()
		if err != nil {
			return nil, false, err
		}
		return result.Message, true, nil // Inbound request found
	})
}

func (s *McpRequestStore) TakeAsyncResponse(ctx context.Context) (*mcp.QueueRequest, serializable.Value, func(), error) {
	var completeResponse func()
	sub := s.changeNotifier.Subscribe(changenotifier.EventTypeUpdate, "mcp_queue_request", changenotifier.IntEq("status", int64(mcpqdb.McpRequestStatusAsyncResponseReceived)))
	defer sub.Close()
	resp, err := changenotifier.Poll(ctx, sub, func(ctx context.Context) (*mcpqdb.GetQueueResponseResult, bool, error) {
		ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
		if err != nil {
			return nil, false, err
		}

		result, err := s.mcpQueueRequestQueries.DeliverAsyncResponse(ctx)
		if err != nil {
			done()
			if errors.Is(err, sql.ErrNoRows) {
				return nil, false, nil // No async response available
			}
			return nil, false, err // Some other error
		}

		completeResponse = func() {
			defer done()
			if err := commit(); err != nil {
				log.Error(ctx, "failed to commit transaction for async response", "error", err)
			}
		}

		return result, true, nil // Async response found
	})

	if err != nil {
		return nil, nil, nil, err
	}
	return resp.Response, resp.ResponseCorrelationKey, completeResponse, nil
}
