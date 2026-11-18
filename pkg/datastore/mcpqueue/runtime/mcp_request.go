package runtime

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	mcpqdb "github.com/partite-ai/mesh/pkg/datastore/mcpqueue"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A McpQueueClaimer claims queued requests for relays.
type McpQueueClaimer interface {
	// ClaimMcpQueueRequest claims the oldest request on the connection that
	// the criteria, tool hashes and capabilities accept, giving it the receipt
	// and the time it is delivered again unless answered. It returns
	// sql.ErrNoRows only when no request is claimable, never because another
	// claimer took the request it picked.
	ClaimMcpQueueRequest(ctx context.Context, connectionID string, criteria mcpqdb.McpQueueTagCriteria, toolHashes mcpqdb.McpQueueToolHashes, capabilities mcpqdb.McpQueueCapabilities, receiptHandle string, redeliverAt time.Time) (*mcpqdb.DeliverMcpQueueRequestForConnectionResult, error)
}

type McpRequestStore struct {
	db                     *tx.DB
	mcpQueueRequestQueries mcpqdb.McpQueueRequestQueries
	claims                 McpQueueClaimer
	changeNotifier         changenotifier.ChangeNotifier
}

func NewMcpRequestStore(db *tx.DB, changeNotifier changenotifier.ChangeNotifier, claims McpQueueClaimer) *McpRequestStore {
	return &McpRequestStore{
		db:                     db,
		mcpQueueRequestQueries: mcpqdb.NewMcpQueueRequestQueries(db),
		claims:                 claims,
		changeNotifier:         changeNotifier,
	}
}

// tagSet renders a request's tags for the column the claim matches against.
//
// The claim tests set containment, and an absent set has to be the empty set rather
// than a JSON null: containment against null is neither true nor false, so an untagged
// request would never be claimed and its tool call would never reach a relay. A nil
// slice marshals to null, so it is replaced here, at the one place the column is
// written.
func tagSet(tags []mcp.Tag) []mcp.Tag {
	if len(tags) == 0 {
		return []mcp.Tag{}
	}
	return tags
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
		Tags:                   tagSet(message.Tags),
		RequiredTool:           optionalString(message.RequiredTool),
		RequiredToolHash:       optionalString(message.RequiredToolHash),
		RequiredCapability:     optionalString(message.RequiredCapability),
		ResponseCorrelationKey: responseCorrelationKey,
	})
	if err != nil {
		return err
	}
	return commit()
}

// SendSynchronousRequest queues a request and waits for the reply.
//
// The enqueue gets a transaction of its own rather than the caller's, because the wait
// that follows is a wait for another process: a relay cannot claim a row the caller has
// not committed, and the caller would be holding open the very transaction hiding it.
// That is why this is one operation and not two.
//
// When the wait ends without a reply, the request is deleted, since nobody will read
// its reply: a relay can no longer claim it, and one already serving it finds its
// receipt matches nothing. The delete is given abandonedRequestDeleteTimeout; a
// request it misses is left queued, which a relay may still serve, but nothing reads
// the reply.
func (s *McpRequestStore) SendSynchronousRequest(
	ctx context.Context,
	connectionID, requestID string,
	message *mcp.QueueRequest,
) (*mcp.QueueRequest, error) {
	if err := s.queueSynchronousRequest(ctx, connectionID, requestID, message); err != nil {
		return nil, err
	}
	response, err := s.awaitResponse(ctx, connectionID, requestID)
	if err != nil {
		deleteCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abandonedRequestDeleteTimeout)
		defer cancel()
		if deleteErr := s.deleteRequest(deleteCtx, connectionID, requestID); deleteErr != nil {
			log.Warn(ctx, "failed to delete a request nobody waits for", "connectionID", connectionID, "requestID", requestID, "error", deleteErr)
		}
		return nil, err
	}
	return response, nil
}

// abandonedRequestDeleteTimeout bounds deleting a request nobody waits for, so a
// caller that gave up is not held long by the cleanup.
const abandonedRequestDeleteTimeout = 2 * time.Second

func (s *McpRequestStore) deleteRequest(ctx context.Context, connectionID, requestID string) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ForceNewTransaction: true})
	if err != nil {
		return err
	}
	defer done()
	if err := s.mcpQueueRequestQueries.DeleteMcpQueueRequest(ctx, connectionID, requestID); err != nil {
		return err
	}
	return commit()
}

func (s *McpRequestStore) queueSynchronousRequest(
	ctx context.Context,
	connectionID, requestID string,
	message *mcp.QueueRequest,
) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ForceNewTransaction: true})
	if err != nil {
		return err
	}
	defer done()

	// No correlation key: nobody is resumed for this reply, so it stays for the caller
	// rather than being passed to the deliverer.
	_, err = s.mcpQueueRequestQueries.CreateMcpQueueRequest(ctx, &mcpqdb.McpQueueRequestCreateParams{
		RequestType:        mcpqdb.McpRequestTypeRequest,
		ConnectionID:       connectionID,
		Status:             mcpqdb.McpRequestStatusNew,
		RequestID:          optional.Of(requestID),
		Message:            message,
		Tags:               tagSet(message.Tags),
		RequiredTool:       optionalString(message.RequiredTool),
		RequiredToolHash:   optionalString(message.RequiredToolHash),
		RequiredCapability: optionalString(message.RequiredCapability),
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
		Tags:         tagSet(message.Tags),
	})
	if err != nil {
		return err
	}
	return commit()
}

func (s *McpRequestStore) TakeOutboundRequest(
	ctx context.Context,
	connectionID string,
	subscription *mcp.Subscription,
	toolHashes []string,
	capabilities []string,
	leaseTime optional.Optional[time.Duration],
) (*mcp.DeliveredRequest, error) {
	var criteria mcpqdb.McpQueueTagCriteria
	if subscription != nil {
		criteria = mcpqdb.McpQueueTagCriteria(subscription.Criteria)
	}

	w := s.changeNotifier.Watch(changenotifier.EventTypeInsert, "mcp_queue_request", changenotifier.StringEq("connection_id", connectionID))
	defer w.Close()

	// ctx limits the wait for a request, not a claim. A claim always runs to
	// the end, so a wait that ends during one finds the queue as it is rather
	// than an interrupted query, and a wait of zero still takes what is queued.
	return changenotifier.Poll(ctx, w, func(ctx context.Context) (*mcp.DeliveredRequest, bool, error) {
		return s.claim(context.WithoutCancel(ctx), connectionID, criteria, mcpqdb.McpQueueToolHashes(toolHashes), mcpqdb.McpQueueCapabilities(capabilities), redeliverAt(leaseTime))
	})
}

// optionalString drops an empty string, so a message that is not a tool call
// leaves the column null and any relay may take it.
func optionalString(v string) optional.Optional[string] {
	if v == "" {
		return optional.Optional[string]{}
	}
	return optional.Of(v)
}

func redeliverAt(leaseTime optional.Optional[time.Duration]) time.Time {
	lease := 30 * time.Second
	if leaseTime.HasValue() && leaseTime.Value() > 0 {
		lease = leaseTime.Value()
	}
	return time.Now().Add(lease)
}

// claim takes the oldest request the subscription accepts, in one statement.
//
// Matching happens in the query, so a backlog of messages this subscription does
// not accept cannot hide the one behind them, and nothing is read that is not
// claimed.
func (s *McpRequestStore) claim(
	ctx context.Context,
	connectionID string,
	criteria mcpqdb.McpQueueTagCriteria,
	toolHashes mcpqdb.McpQueueToolHashes,
	capabilities mcpqdb.McpQueueCapabilities,
	redeliverAt time.Time,
) (*mcp.DeliveredRequest, bool, error) {
	receipt, err := mcp.GenerateReceipt()
	if err != nil {
		return nil, false, err
	}

	claimed, err := func() (*mcpqdb.DeliverMcpQueueRequestForConnectionResult, error) {
		ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer done()

		claimed, err := s.claims.ClaimMcpQueueRequest(ctx, connectionID, criteria, toolHashes, capabilities, receipt, redeliverAt)
		if err != nil {
			return nil, err
		}
		if err := commit(); err != nil {
			return nil, err
		}
		return claimed, nil
	}()
	// No row means nothing is claimable: a claimer does not report a request
	// another claimer took as none.
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &mcp.DeliveredRequest{
		Receipt: receipt,
		Request: claimed.Message,
	}, true, nil
}

// CompleteRequest records a reply against the receipt the request was delivered
// under.
func (s *McpRequestStore) CompleteRequest(ctx context.Context, receipt string, content *mcp.QueueRequest) error {
	return s.byReceipt(ctx, func(ctx context.Context) error {
		_, err := s.mcpQueueRequestQueries.CompleteMcpQueueRequest(ctx, &mcpqdb.CompleteMcpQueueRequestParams{
			ReceiptHandle: receipt,
			Response:      content,
		})
		return err
	})
}

func (s *McpRequestStore) ExtendRequestLease(ctx context.Context, receipt string, leaseTime optional.Optional[time.Duration]) error {
	return s.byReceipt(ctx, func(ctx context.Context) error {
		_, err := s.mcpQueueRequestQueries.ExtendMcpQueueRequestLease(ctx, receipt, redeliverAt(leaseTime))
		return err
	})
}

func (s *McpRequestStore) ReleaseRequest(ctx context.Context, receipt string) error {
	return s.byReceipt(ctx, func(ctx context.Context) error {
		_, err := s.mcpQueueRequestQueries.ReleaseMcpQueueRequest(ctx, receipt)
		return err
	})
}

// byReceipt runs an update that matches on a receipt, reporting a receipt that
// matched nothing as ErrUnknownReceipt.
//
// Matching nothing is the fence doing its job: the request was already completed,
// released, or handed to another relay when this one's lease expired.
func (s *McpRequestStore) byReceipt(ctx context.Context, fn func(context.Context) error) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	if err := fn(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return mcp.ErrUnknownReceipt
		}
		return err
	}
	return commit()
}

func (s *McpRequestStore) awaitResponse(ctx context.Context, connectionID, requestID string) (*mcp.QueueRequest, error) {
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

	w := s.changeNotifier.Watch(changenotifier.EventTypeUpdate, "mcp_queue_request", changenotifier.IdEq(reqID), changenotifier.IntEq("status", int64(mcpqdb.McpRequestStatusResponseDelivered)))
	defer w.Close()
	// The answer is deleted as it is read: nothing else reads it.
	return changenotifier.Poll(ctx, w, func(ctx context.Context) (*mcp.QueueRequest, bool, error) {
		ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
		if err != nil {
			return nil, false, err
		}
		defer done()
		resp, err := s.mcpQueueRequestQueries.TakeQueueRequestResponse(ctx, connectionID, requestID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if err := commit(); err != nil {
			return nil, false, err
		}
		return resp.Response, true, nil
	})
}

func (s *McpRequestStore) ClaimAsyncResponse(ctx context.Context, now time.Time) (*mcp.AsyncResponse, bool, error) {
	result, err := s.mcpQueueRequestQueries.TakeDueAsyncResponse(ctx, now)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &mcp.AsyncResponse{
		ID:             result.ID.ExternalRepresentation(),
		Response:       result.Response,
		CorrelationKey: result.ResponseCorrelationKey,
		Attempts:       result.ReplyAttempts,
	}, true, nil
}

func (s *McpRequestStore) RetryAsyncResponse(ctx context.Context, id string, retryAt time.Time) error {
	requestID, err := common.ParseID[mcpqdb.McpQueueRequest](id)
	if err != nil {
		return err
	}
	return s.mcpQueueRequestQueries.RetryAsyncResponse(ctx, requestID, retryAt)
}

func (s *McpRequestStore) NextAsyncResponseRetry(ctx context.Context) (time.Time, bool, error) {
	next, err := s.mcpQueueRequestQueries.NextAsyncResponseRetry(ctx)
	if err != nil {
		return time.Time{}, false, err
	}
	return next.Value(), next.HasValue(), nil
}

func (s *McpRequestStore) WatchAsyncResponses() mcp.ResponseWatcher {
	return s.changeNotifier.Watch(changenotifier.EventTypeUpdate, "mcp_queue_request", changenotifier.IntEq("status", int64(mcpqdb.McpRequestStatusAsyncResponseReceived)))
}

func (s *McpRequestStore) FindStalledRequests(ctx context.Context, stalledBefore time.Time, after string) ([]*mcp.StalledRequest, error) {
	var afterID mcpqdb.McpQueueRequestID
	if after != "" {
		var err error
		if afterID, err = common.ParseID[mcpqdb.McpQueueRequest](after); err != nil {
			return nil, err
		}
	}

	ctx, _, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer done()

	stalled, err := s.mcpQueueRequestQueries.FindStalledMcpQueueRequests(ctx, stalledBefore, afterID)
	if err != nil {
		return nil, err
	}

	out := make([]*mcp.StalledRequest, 0, len(stalled))
	for _, row := range stalled {
		out = append(out, &mcp.StalledRequest{
			ID:                 row.ID.ExternalRepresentation(),
			ConnectionID:       row.ConnectionID,
			RequestID:          row.RequestID.Value(),
			Tags:               row.Tags,
			RequiredTool:       row.RequiredTool.Value(),
			RequiredToolHash:   row.RequiredToolHash.Value(),
			RequiredCapability: row.RequiredCapability.Value(),
			CreatedAt:          row.CreatedAt,
		})
	}
	return out, nil
}

// DeleteUnreadResponses deletes the answers to requests answered before
// answeredBefore, a batch at a time, and returns how many it deleted.
func (s *McpRequestStore) DeleteUnreadResponses(ctx context.Context, answeredBefore time.Time) (int, error) {
	deleted := 0
	for {
		batch, err := tx.DoTx(ctx, s.db, nil, func(ctx context.Context) ([]mcpqdb.McpQueueRequestID, error) {
			return s.mcpQueueRequestQueries.DeleteUnreadMcpQueueResponses(ctx, answeredBefore)
		})
		deleted += len(batch)
		if err != nil || len(batch) == 0 {
			return deleted, err
		}
	}
}

// FailRequest answers a request that was never delivered, so the run waiting on
// it resumes with an error rather than waiting for a relay that cannot serve it.
func (s *McpRequestStore) FailRequest(ctx context.Context, id string, content *mcp.QueueRequest) error {
	requestID, err := common.ParseID[mcpqdb.McpQueueRequest](id)
	if err != nil {
		return err
	}

	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	if _, err := s.mcpQueueRequestQueries.FailMcpQueueRequest(ctx, &mcpqdb.FailMcpQueueRequestParams{ID: requestID, Response: content}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Another node got there first, or it was claimed in the meantime.
			return nil
		}
		return err
	}
	return commit()
}
