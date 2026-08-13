package conversation

import (
	"context"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

//go:generate go run github.com/partite-ai/modelg/cmd/modelg

type McpQueueRequestID = common.EntityID[McpQueueRequest]
type McpInboundRequestID = common.EntityID[McpInboundRequest]

func init() {
	common.RegisterIDType[McpQueueRequest]("qreq")
	common.RegisterIDType[McpInboundRequest]("qirq")
}

type McpQueueRequest struct {
	ID                     McpQueueRequestID         `modelg:"pk,computed"`
	RequestType            McpRequestType            `modelg:"immutable"`
	ConnectionID           string                    `modelg:"immutable"`
	RequestID              optional.Optional[string] `modelg:"immutable"`
	Status                 McpRequestStatus          `modelg:"immutable"`
	Message                *mcp.QueueRequest         `modelg:"immutable,converter:json"`
	ResponseCorrelationKey serializable.Value        `modelg:"immutable"`
	Response               *mcp.QueueRequest         `modelg:"converter:json"`
	RedeliverAt            optional.Optional[time.Time]
	CreatedAt              time.Time `modelg:"computed"`
	UpdatedAt              time.Time `modelg:"computed"`
}

type DeliverMcpQueueRequestForConnectionResult struct {
	RequestType McpRequestType
	Message     *mcp.QueueRequest `modelg:"converter:json"`
}

type GetQueueResponseResult struct {
	Response               *mcp.QueueRequest `modelg:"converter:json"`
	ResponseCorrelationKey serializable.Value
}

type DeliverMcpQueueResponseParams struct {
	ConnectionID string
	RequestID    string
	Response     *mcp.QueueRequest `modelg:"converter:json"`
}

type mcpQueueRequestQueries interface {
	UpdateMcpQueueRequestRedeliverAt(ctx context.Context, connectionID, requestID string, redeliverAt time.Time) error
	DeliverMcpQueueResponseForConnectionRequestID(ctx context.Context, params *DeliverMcpQueueResponseParams) error
	DeliverMcpQueueRequestForConnection(ctx context.Context, connectionID string, redeliverAt time.Time) (*DeliverMcpQueueRequestForConnectionResult, error)
	GetIDForConnectionRequest(ctx context.Context, connectionID, requestID string) (McpQueueRequestID, error)
	GetQueueRequestResponse(ctx context.Context, connectionID, requestID string) (*GetQueueResponseResult, error)
	DeliverAsyncResponse(ctx context.Context) (*GetQueueResponseResult, error)
}

type McpRequestStatus int

const (
	McpRequestStatusNew McpRequestStatus = iota
	McpRequestStatusRequestDelivered
	McpRequestStatusResponseDelivered
	McpRequestStatusAsyncResponseReceived
)

type McpRequestType int

const (
	McpRequestTypeRequest McpRequestType = iota
	McpRequestTypeNotification
	McpRequestTypeSessionTermination
)

type McpInboundRequest struct {
	ID           McpInboundRequestID `modelg:"pk,computed"`
	ConnectionID string              `modelg:"immutable"`
	SessionID    string              `modelg:"immutable"`
	Message      *mcp.QueueRequest   `modelg:"immutable,converter:json"`
	CreatedAt    time.Time           `modelg:"computed"`
}

type DeliverMcpInboundRequestForConnectionResult struct {
	Message *mcp.QueueRequest `modelg:"converter:json"`
}

type mcpInboundRequestQueries interface {
	DeliverMcpInboundRequestForConnection(ctx context.Context, connectionID, sessionID string) (*DeliverMcpInboundRequestForConnectionResult, error)
}
