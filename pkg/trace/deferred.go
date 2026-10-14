package trace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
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
	model   *deferredModelTrace
}

type deferredMessage struct {
	id           EncodedTraceMessageID
	hopID        EncodedTraceHopID
	role         trace.TraceRole
	parts        serializable.Value
	isError      bool
	errorMessage optional.Optional[string]
}

type deferredModelTrace struct {
	providerType   configuration.ModelProviderType
	traceMessageID EncodedTraceMessageID
	timeStart      time.Time
	timeEnd        time.Time
	tokensIn       optional.Optional[int]
	tokensOut      optional.Optional[int]
	modelName      optional.Optional[string]
	config         optional.Optional[json.RawMessage]
	usage          optional.Optional[json.RawMessage]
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
// traced.
func (d *Deferred) Flush(ctx context.Context) error {
	provider, ok := providerFromContext(ctx)
	if !ok || provider == nil {
		return nil
	}
	ids := make(map[EncodedTraceMessageID]EncodedTraceMessageID)
	for _, r := range d.records {
		switch {
		case r.message != nil:
			m := r.message
			id, err := provider.createTraceMessage(ctx, m.hopID, m.role, m.parts, m.isError, m.errorMessage)
			if err != nil {
				return err
			}
			ids[m.id] = id
		case r.model != nil:
			m := r.model
			id, ok := ids[m.traceMessageID]
			if !ok {
				return fmt.Errorf("model trace for unknown message %s", m.traceMessageID)
			}
			err := provider.createModelTrace(ctx, m.providerType, id, m.timeStart, m.timeEnd, m.tokensIn, m.tokensOut, m.modelName, m.config, m.usage)
			if err != nil {
				return err
			}
		}
	}
	d.records = nil
	return nil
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

func (p *deferringProvider) createModelTrace(_ context.Context, providerType configuration.ModelProviderType, traceMessageID EncodedTraceMessageID, timeStart, timeEnd time.Time, tokensIn, tokensOut optional.Optional[int], modelName optional.Optional[string], config optional.Optional[json.RawMessage], usage optional.Optional[json.RawMessage]) error {
	p.deferred.records = append(p.deferred.records, deferredRecord{model: &deferredModelTrace{
		providerType:   providerType,
		traceMessageID: traceMessageID,
		timeStart:      timeStart,
		timeEnd:        timeEnd,
		tokensIn:       tokensIn,
		tokensOut:      tokensOut,
		modelName:      modelName,
		config:         config,
		usage:          usage,
	}})
	return nil
}

func (p *deferringProvider) startTrace(context.Context, string, string) error {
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
