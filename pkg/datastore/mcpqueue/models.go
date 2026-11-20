package conversation

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

//go:generate go run github.com/partite-ai/modelg/cmd/modelg

type McpQueueRequestID = common.EntityID[McpQueueRequest]

type EncodedMcpQueueRequestID = common.EncodedID[McpQueueRequest]

func init() {
	common.RegisterIDType[McpQueueRequest]("qreq")
}

type McpQueueRequest struct {
	ID           McpQueueRequestID         `modelg:"pk,computed"`
	RequestType  McpRequestType            `modelg:"immutable"`
	ConnectionID string                    `modelg:"immutable"`
	RequestID    optional.Optional[string] `modelg:"immutable"`
	Status       McpRequestStatus          `modelg:"immutable"`
	Message      *mcp.QueueRequest         `modelg:"immutable,converter:json"`

	// Tags are the tags of the conversation that produced this request, copied
	// here when it is queued. A subscription's criteria are matched against them
	// in the statement that claims the request.
	Tags McpQueueTags `modelg:"immutable,converter:json"`

	// RequiredTool is the tool this request calls, and RequiredToolHash the hash
	// of the definition it was built from. Both are unset for anything that is
	// not a tool call.
	//
	// The hash is what the claim matches on: only a relay declaring that exact
	// definition may serve the call, so a relay running an older schema cannot
	// take arguments shaped for a newer one. The name is carried alongside it for
	// logs and for the sweep that fails calls no attached relay can serve.
	RequiredTool     optional.Optional[string] `modelg:"immutable"`
	RequiredToolHash optional.Optional[string] `modelg:"immutable"`

	// RequiredCapability is the server capability a relay must have declared to
	// serve this request, such as resources for a resources/read. It is unset
	// for a tool call, which the hash routes.
	RequiredCapability optional.Optional[string] `modelg:"immutable"`

	ResponseCorrelationKey serializable.Value `modelg:"immutable"`
	Response               *mcp.QueueRequest  `modelg:"converter:json"`

	// ReceiptHandle is minted when the request is delivered. Completing,
	// extending or releasing it presents the handle, which fences out a relay
	// whose lease expired and authorizes the submission by itself.
	ReceiptHandle optional.Optional[string]

	RedeliverAt optional.Optional[time.Time]

	// ReplyAttempts counts the times a reply failed to resume its run, and
	// ReplyRetryAt is when it is tried again.
	ReplyAttempts int
	ReplyRetryAt  optional.Optional[time.Time]

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type DeliverMcpQueueRequestForConnectionResult struct {
	RequestType McpRequestType
	Message     *mcp.QueueRequest `modelg:"converter:json"`
}

// StalledMcpQueueRequest is a queued tool call or resource read that has not
// been claimed, and what the sweep needs to decide whether anything can still
// serve it.
type StalledMcpQueueRequest struct {
	ID                 McpQueueRequestID
	ConnectionID       string
	RequestID          optional.Optional[string]
	Tags               McpQueueTags `modelg:"converter:json"`
	RequiredTool       optional.Optional[string]
	RequiredToolHash   optional.Optional[string]
	RequiredCapability optional.Optional[string]
	CreatedAt          time.Time
}

// ClaimedAsyncResponse is a reply claimed to resume its run.
type ClaimedAsyncResponse struct {
	ID                     McpQueueRequestID
	Response               *mcp.QueueRequest `modelg:"converter:json"`
	ResponseCorrelationKey serializable.Value
	ReplyAttempts          int
}

type GetQueueResponseResult struct {
	Response               *mcp.QueueRequest `modelg:"converter:json"`
	ResponseCorrelationKey serializable.Value
}

type CompleteMcpQueueRequestParams struct {
	ReceiptHandle string
	Response      *mcp.QueueRequest `modelg:"converter:json"`
}

type FailMcpQueueRequestParams struct {
	ID       McpQueueRequestID
	Response *mcp.QueueRequest `modelg:"converter:json"`
}

type mcpQueueRequestQueries interface {
	// Delivery is one statement: matching and claiming together.
	ClaimMcpQueueRequest(ctx context.Context, connectionID string, criteria McpQueueTagCriteria, toolHashes McpQueueToolHashes, capabilities McpQueueCapabilities, receiptHandle string, redeliverAt time.Time) (*DeliverMcpQueueRequestForConnectionResult, error)

	// The three ways a delivered request ends, all keyed by its receipt.
	CompleteMcpQueueRequest(ctx context.Context, params *CompleteMcpQueueRequestParams) (McpQueueRequestID, error)
	ExtendMcpQueueRequestLease(ctx context.Context, receiptHandle string, redeliverAt time.Time) (McpQueueRequestID, error)
	ReleaseMcpQueueRequest(ctx context.Context, receiptHandle string) (McpQueueRequestID, error)

	// LocateMcpQueueRequest reads the request a receipt was minted for, for a caller
	// that has to find the delivery before it is in a position to act on it. The three
	// statements above match on the receipt without reading the row.
	LocateMcpQueueRequest(ctx context.Context, receiptHandle string) (*McpQueueRequest, error)

	FindStalledMcpQueueRequests(ctx context.Context, stalledBefore time.Time, after McpQueueRequestID) ([]*StalledMcpQueueRequest, error)
	FailMcpQueueRequest(ctx context.Context, params *FailMcpQueueRequestParams) (McpQueueRequestID, error)
	DeleteMcpQueueRequest(ctx context.Context, connectionID, requestID string) error
	DeleteUnreadMcpQueueResponses(ctx context.Context, answeredBefore time.Time) ([]McpQueueRequestID, error)

	GetIDForConnectionRequest(ctx context.Context, connectionID, requestID string) (McpQueueRequestID, error)
	TakeQueueRequestResponse(ctx context.Context, connectionID, requestID string) (*GetQueueResponseResult, error)
	TakeDueAsyncResponse(ctx context.Context, now time.Time) (*ClaimedAsyncResponse, error)
	RetryAsyncResponse(ctx context.Context, id McpQueueRequestID, retryAt time.Time) error
	NextAsyncResponseRetry(ctx context.Context) (optional.Optional[time.Time], error)
}

// McpQueueTags is a message's tags as they are stored: a flat array of
// `name=value` strings rather than of objects.
//
// Flat is what makes the column worth indexing — one hash per tag rather than one
// per object path — and it is what the claim's containment test compares.
type McpQueueTags []mcp.Tag

func (t McpQueueTags) MarshalJSON() ([]byte, error) {
	return json.Marshal(mcp.TagStrings(t))
}

func (t *McpQueueTags) UnmarshalJSON(raw []byte) error {
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("reading stored tags: %w", err)
	}
	*t = mcp.TagsFromStrings(values)
	return nil
}

// McpQueueToolHashes is the set of tool definitions a relay declared, compared
// against a request's required hash.
type McpQueueToolHashes []string

// Value renders the hashes as the JSON the containment test expects.
func (h McpQueueToolHashes) Value() (driver.Value, error) {
	if len(h) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal([]string(h))
	if err != nil {
		return nil, fmt.Errorf("encoding relay tool hashes: %w", err)
	}
	return string(raw), nil
}

// McpQueueCapabilities is the set of server capabilities a relay declared,
// compared against a request's required capability.
type McpQueueCapabilities []string

// Value renders the capabilities as the JSON the containment test expects.
func (c McpQueueCapabilities) Value() (driver.Value, error) {
	if len(c) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal([]string(c))
	if err != nil {
		return nil, fmt.Errorf("encoding relay capabilities: %w", err)
	}
	return string(raw), nil
}

// McpQueueTagCriteria is a subscription's criteria, compared against a request's
// tags with jsonb_contains.
type McpQueueTagCriteria []mcp.Tag

// Value renders the criteria in the same flat form the tags column holds. An
// empty set becomes an empty array, which is contained in anything, so a
// subscription with no criteria matches every message without a separate query.
func (c McpQueueTagCriteria) Value() (driver.Value, error) {
	if len(c) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(mcp.TagStrings(c))
	if err != nil {
		return nil, fmt.Errorf("encoding subscription criteria: %w", err)
	}
	return string(raw), nil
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
)
