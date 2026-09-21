package model

import (
	"context"
)

// Request is one call to a model: the message parts that make up the prompt,
// and optionally the shape the answer must hold.
type Request struct {
	// Parts are the message parts of the prompt, in order.
	Parts []MessagePart

	// OutputSchema, when set, holds the model to an answer in this shape. The
	// model then returns exactly one ModelResponsePartStructured and calls no
	// tool, so a request that sets it should define no tools.
	//
	// A nil OutputSchema leaves the model free to answer with text and tool
	// calls, which is what the agent loop asks for.
	OutputSchema ToolSchema
}

// NewRequest returns a request over message parts, with no output schema.
func NewRequest(parts ...MessagePart) *Request {
	return &Request{Parts: parts}
}

type Model interface {
	CountTokens(ctx context.Context, input []MessagePart) (int, error)
	HandleRequest(ctx context.Context, req *Request) ([]ModelResponsePart, error)
}
