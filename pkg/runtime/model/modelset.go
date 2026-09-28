package model

import "context"

type Set interface {
	ModelFor(ctx context.Context, c Complexity, tags map[string]string) Model
}
