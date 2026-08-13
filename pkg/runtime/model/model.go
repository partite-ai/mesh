package model

import (
	"context"
)

type Model interface {
	CountTokens(ctx context.Context, input []MessagePart) (int, error)
	HandleRequest(ctx context.Context, input []MessagePart) ([]ModelResponsePart, error)
}
