package changenotifier

import (
	"context"
	"errors"
)

var ErrDataNotPresent = errors.New("data not present in event")
var ErrEventsDropped = errors.New("events dropped")

type ChangeNotifier interface {
	Subscribe(eventType EventType, table string, filter ...Filter) Subscription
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

type Subscription interface {
	Close()
	WaitForEvent(ctx context.Context) (Event, error)
}

type Event interface {
	Type() EventType
	TableName() string
	ScanColumn(name string, dest any) error
}

type Poller[T any] func(ctx context.Context) (T, bool, error)

func Poll[T any](ctx context.Context, sub Subscription, poller Poller[T]) (T, error) {
	var zero T

	for {
		// Poll for the event
		result, ok, err := poller(ctx)
		if err != nil {
			return zero, err
		}

		if ok {
			return result, nil
		}

		_, err = sub.WaitForEvent(ctx)
		if err != nil {
			if errors.Is(err, ErrEventsDropped) {
				continue
			}
			return zero, err
		}
	}
}
