package model

import (
	"context"
)

// Request is one call to a model: the message parts that make up the prompt,
// and optionally the shape the answer must hold.
type Request struct {
	// Parts are the message parts of the prompt, in order.
	Parts []MessagePart

	// OutputSchema, when set, holds the model's answer to this shape. The
	// request may still define tools. A reply then either calls tools, and
	// comes back as it would without a schema, or answers, and comes back as
	// exactly one ModelResponsePartStructured.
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
