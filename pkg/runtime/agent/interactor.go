package agent

import "context"

type Interactor interface {
	SendMessage(ctx context.Context, message string) error
	SendThinking(ctx context.Context, thinking string) error
}
