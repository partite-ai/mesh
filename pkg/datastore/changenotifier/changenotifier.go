package changenotifier

import (
	"context"
	"errors"
)

var ErrDataNotPresent = errors.New("data not present in event")
var ErrWatcherClosed = errors.New("watcher closed")

type ChangeNotifier interface {
	Watch(eventType EventType, table string, filter ...Filter) Watcher
}

type EventType int

const (
	EventTypeInsert EventType = iota
	EventTypeUpdate
	EventTypeDelete
)

type Filter interface {
	Matches(event Event) (bool, error)
}

type Watcher interface {
	Close()
	Wait(ctx context.Context) error
}

type Event interface {
	Type() EventType
	TableName() string
	ScanColumn(name string, dest any) error
}

type Poller[T any] func(ctx context.Context) (T, bool, error)

func Poll[T any](ctx context.Context, w Watcher, poller Poller[T]) (T, error) {
	var zero T

	for {
		result, ok, err := poller(ctx)
		if err != nil {
			return zero, err
		}

		if ok {
			return result, nil
		}

		if err := w.Wait(ctx); err != nil {
			return zero, err
		}
	}
}
