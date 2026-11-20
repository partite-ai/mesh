package trace

import (
	"context"
	"database/sql"
	"fmt"
	"sync"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A MemoryProvider records trace messages and model traces in memory, for
// tests to read back. It keeps the checkpoints of each hop, so a resumed step
// traces on the hop it started on. It needs no trace to be started.
type MemoryProvider struct {
	mu          sync.Mutex
	nextID      int
	checkpoints map[checkpoint.ID]EncodedTraceHopID
	messages    []RecordedMessage
	modelTraces []*ModelTraceRecord
}

// A RecordedMessage is a trace message a MemoryProvider recorded.
type RecordedMessage struct {
	HopID        EncodedTraceHopID
	Role         trace.TraceRole
	Parts        serializable.Value
	IsError      bool
	ErrorMessage optional.Optional[string]
}

func NewMemoryProvider() *MemoryProvider {
	return &MemoryProvider{checkpoints: map[checkpoint.ID]EncodedTraceHopID{}}
}

var _ Provider = (*MemoryProvider)(nil)

// Messages returns the trace messages recorded so far, in the order they
// were recorded.
func (p *MemoryProvider) Messages() []RecordedMessage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]RecordedMessage(nil), p.messages...)
}

// ModelTraces returns the model traces recorded so far, in the order they
// were recorded.
func (p *MemoryProvider) ModelTraces() []*ModelTraceRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*ModelTraceRecord(nil), p.modelTraces...)
}

func (p *MemoryProvider) startTrace(context.Context, string, *MeshSnapshot) error {
	return nil
}

func (p *MemoryProvider) createTraceRequest(context.Context, string, convoruntime.RequestID) (EncodedTraceRequestID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextID++
	return EncodedTraceRequestID(fmt.Sprintf("request-%d", p.nextID)), nil
}

func (p *MemoryProvider) setRequestStatus(context.Context, convoruntime.RequestID, trace.TraceRequestStatus, serializable.Value) error {
	return nil
}

func (p *MemoryProvider) createRootHop(context.Context, EncodedTraceRequestID, string, string) (EncodedTraceHopID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextID++
	return EncodedTraceHopID(fmt.Sprintf("hop-%d", p.nextID)), nil
}

func (p *MemoryProvider) createTraceHop(ctx context.Context, _ EncodedTraceHopID, _ convoruntime.RequestID, linkID, actionID string) (EncodedTraceHopID, error) {
	return p.createRootHop(ctx, "", linkID, actionID)
}

func (p *MemoryProvider) createTraceHopCheckpoint(_ context.Context, hopID EncodedTraceHopID, checkpointID checkpoint.ID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checkpoints[checkpointID] = hopID
	return nil
}

func (p *MemoryProvider) findHopByCheckpoint(_ context.Context, checkpointID checkpoint.ID) (EncodedTraceHopID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	hopID, ok := p.checkpoints[checkpointID]
	if !ok {
		return "", sql.ErrNoRows
	}
	return hopID, nil
}

func (p *MemoryProvider) createTraceMessage(_ context.Context, hopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.messages = append(p.messages, RecordedMessage{HopID: hopID, Role: role, Parts: parts, IsError: isError, ErrorMessage: errorMessage})
	return EncodedTraceMessageID(fmt.Sprintf("message-%d", len(p.messages))), nil
}

func (p *MemoryProvider) createModelTrace(_ context.Context, record *ModelTraceRecord) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.modelTraces = append(p.modelTraces, record)
	return nil
}
