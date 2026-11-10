package model

import (
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// The requests of a trace are loaded as a tree, with one query for each level
// the query selects, by the resolver of a trace's requests. A level that is not
// selected is not loaded.

// TraceRequest is a request of a trace.
type TraceRequest struct {
	*trace.TraceRequest

	Status     *RequestStatus
	StatusData serializable.Value
	Hops       []*TraceHop
}

// TraceHop is a hop of a request of a trace.
type TraceHop struct {
	*trace.TraceHop

	Messages []*TraceMessage
}

// TraceMessage is a message of a hop of a trace.
type TraceMessage struct {
	*trace.TraceMessage

	ModelTrace *trace.TraceModel
}
