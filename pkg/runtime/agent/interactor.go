package agent

import "context"

type Interactor interface {
	SendMessage(ctx context.Context, message string) error
	SendThinking(ctx context.Context, thinking string) error

	// SendProgressMessages reports whether a message the agent writes next to
	// a tool call reaches the user. The agent is asked to write one only when
	// it does.
	SendProgressMessages() bool
}
