package agent

import (
	"context"
)

type HandleRequestFunc func(ctx context.Context, request *Request) (*Response, error)
type Feature interface {
	Wrap(fn HandleRequestFunc) HandleRequestFunc
}
