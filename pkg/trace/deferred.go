package trace

import (
	"context"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A Deferred holds what was traced while no transaction was open, such as
// during a call to a model, until it is written with the work it belongs to.
type Deferred struct {
	enabled bool
	hopID   EncodedTraceHopID
	hasHop  bool
	records []deferredRecord
}

type deferredRecord struct {
	message *deferredMessage
	model   *ModelTraceRecord
}

type deferredMessage struct {
	id           EncodedTraceMessageID
	hopID        EncodedTraceHopID
	role         trace.TraceRole
	parts        serializable.Value
	isError      bool
	errorMessage optional.Optional[string]
}

// Defer captures the trace hop of ctx, so what is traced later under
// Deferred.Context belongs to it.
func Defer(ctx context.Context) *Deferred {
	d := &Deferred{}
	if p, ok := providerFromContext(ctx); ok && p != nil {
		d.enabled = true
	}
	d.hopID, d.hasHop = HopIDFromContext(ctx)
	return d
}

// Context returns ctx with a provider that keeps what is traced instead of
// writing it.
func (d *Deferred) Context(ctx context.Context) context.Context {
	if !d.enabled {
		return ctx
	}
	ctx = WithProvider(ctx, &deferringProvider{deferred: d})
	if d.hasHop {
		ctx = WithHopID(ctx, d.hopID)
	}
	return ctx
}

// Flush writes what was kept through the provider of ctx, in the order it was
// traced. As with the rest of tracing, a failure to write is logged and does
// not fail the work being traced. A model trace whose message failed is
// skipped.
func (d *Deferred) Flush(ctx context.Context) {
	provider, ok := providerFromContext(ctx)
	if !ok || provider == nil {
		return
	}
	ids := make(map[EncodedTraceMessageID]EncodedTraceMessageID)
	for _, r := range d.records {
		switch {
		case r.message != nil:
			m := r.message
			id, err := provider.createTraceMessage(ctx, m.hopID, m.role, m.parts, m.isError, m.errorMessage)
			if err != nil {
				log.Error(ctx, "failed to write a trace message", "error", err)
				continue
			}
			ids[m.id] = id
		case r.model != nil:
			m := r.model
			id, ok := ids[m.TraceMessageID]
			if !ok {
				continue
			}
			record := *m
			record.TraceMessageID = id
			if err := provider.createModelTrace(ctx, &record); err != nil {
				log.Error(ctx, "failed to write a model trace", "error", err)
			}
		}
	}
	d.records = nil
}

var errDeferredRead = errors.New("trace: reads are not available while tracing is deferred")

// deferringProvider keeps the messages and model traces of a call to a model.
// Nothing else is traced while no transaction is open.
type deferringProvider struct {
	deferred *Deferred
}

func (p *deferringProvider) createTraceMessage(_ context.Context, hopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error) {
	id := EncodedTraceMessageID(fmt.Sprintf("deferred:%d", len(p.deferred.records)))
	p.deferred.records = append(p.deferred.records, deferredRecord{message: &deferredMessage{
		id:           id,
		hopID:        hopID,
		role:         role,
		parts:        parts,
		isError:      isError,
		errorMessage: errorMessage,
	}})
	return id, nil
}

func (p *deferringProvider) createModelTrace(_ context.Context, record *ModelTraceRecord) error {
	if record == nil {
		return errors.New("trace: missing model trace record")
	}
	snapshot := *record
	p.deferred.records = append(p.deferred.records, deferredRecord{model: &snapshot})
	return nil
}

func (p *deferringProvider) startTrace(context.Context, string, *MeshSnapshot) error {
	return errDeferredRead
}

func (p *deferringProvider) createTraceRequest(context.Context, string, convoruntime.RequestID) (EncodedTraceRequestID, error) {
	return "", errDeferredRead
}

func (p *deferringProvider) setRequestStatus(context.Context, convoruntime.RequestID, trace.TraceRequestStatus, serializable.Value) error {
	return errDeferredRead
}

func (p *deferringProvider) createRootHop(context.Context, EncodedTraceRequestID, string, string) (EncodedTraceHopID, error) {
	return "", errDeferredRead
}

func (p *deferringProvider) createTraceHop(context.Context, EncodedTraceHopID, convoruntime.RequestID, string, string) (EncodedTraceHopID, error) {
	return "", errDeferredRead
}

func (p *deferringProvider) createTraceHopCheckpoint(context.Context, EncodedTraceHopID, checkpoint.ID) error {
	return errDeferredRead
}

func (p *deferringProvider) findHopByCheckpoint(context.Context, checkpoint.ID) (EncodedTraceHopID, error) {
	return "", errDeferredRead
}
