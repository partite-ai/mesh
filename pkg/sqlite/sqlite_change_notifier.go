package sqlite

import (
	"bytes"
	"context"
	"fmt"
	"sync"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
)

type changeNotifier struct {
	mu   sync.RWMutex
	subs map[subscriptionKey][]*subscription
}

func newChangeNotifier() *changeNotifier {
	return &changeNotifier{
		subs: make(map[subscriptionKey][]*subscription),
	}
}

func (cn *changeNotifier) Subscribe(eventType changenotifier.EventType, table string, filter ...changenotifier.Filter) changenotifier.Subscription {
	cn.mu.Lock()
	defer cn.mu.Unlock()

	key := subscriptionKey{eventType: eventType, table: table}
	sub := &subscription{
		notifier: cn,
		key:      key,
		filters:  filter,
		ch:       make(chan changenotifier.Event, 100),
	}
	cn.subs[key] = append(cn.subs[key], sub)
	return sub
}

func (cn *changeNotifier) prepareMatches(conn *sqlite.Conn, sess *sqlite.Session) ([]*subscriptionMatch, error) {
	cn.mu.RLock()
	defer cn.mu.RUnlock()

	var returnedMatches []*subscriptionMatch
	tableColumnInfo := make(map[string]map[string]int)
	var buf bytes.Buffer
	err := sess.WriteChangeset(&buf)
	if err != nil {
		return nil, fmt.Errorf("failed to write changeset: %w", err)
	}

	itr, err := sqlite.NewChangesetIterator(&buf)
	if err != nil {
		return nil, fmt.Errorf("failed to create changeset iterator: %w", err)
	}
	defer itr.Close()
	for {
		change, err := itr.Next()
		if err != nil {
			return nil, fmt.Errorf("failed to iterate changeset: %w", err)
		}
		if !change {
			break
		}
		op, err := itr.Operation()
		if err != nil {
			return nil, fmt.Errorf("failed to get operation from changeset: %w", err)
		}

		var eventType changenotifier.EventType
		switch op.Type {
		case sqlite.OpInsert:
			eventType = changenotifier.EventTypeInsert
		case sqlite.OpUpdate:
			eventType = changenotifier.EventTypeUpdate
		case sqlite.OpDelete:
			eventType = changenotifier.EventTypeDelete
		default:
			continue // Skip unsupported operation types
		}

		tableName := op.TableName
		subs := cn.subs[subscriptionKey{eventType: eventType, table: tableName}]
		if len(subs) == 0 {
			continue // No subscribers for this event type and table
		}

		colInfo, ok := tableColumnInfo[tableName]
		if !ok {
			colInfo = make(map[string]int)
			err = sqlitex.Execute(conn, fmt.Sprintf("PRAGMA table_info('%s');", tableName), &sqlitex.ExecOptions{
				ResultFunc: func(stmt *sqlite.Stmt) error {
					name := stmt.GetText("name")
					cid := stmt.GetInt64("cid")
					colInfo[name] = int(cid)
					return nil
				},
			})
			if err != nil {
				return nil, fmt.Errorf("failed to get column info for table %s: %w", tableName, err)
			}
			tableColumnInfo[tableName] = colInfo
		}

		event := &iteratorEvent{
			eventType: eventType,
			tableName: tableName,
			itr:       itr,
			columnMap: colInfo,
		}

		var match subscriptionMatch

		for _, sub := range subs {
			matchAll := true
			for _, filter := range sub.filters {
				matches, err := filter.Matches(event)
				if err != nil {
					return nil, fmt.Errorf("failed to apply filter: %w", err)
				}
				if !matches {
					matchAll = false
					break
				}
			}

			if !matchAll {
				continue // Skip this subscription if any filter does not match
			}

			materializedEvent, err := event.materialize()
			if err != nil {
				return nil, fmt.Errorf("failed to materialize event: %w", err)
			}

			match.event = materializedEvent
			match.subs = append(match.subs, sub)
		}

		if len(match.subs) > 0 {
			returnedMatches = append(returnedMatches, &match)
		}
	}

	return returnedMatches, nil
}

type subscriptionMatch struct {
	event *materializedEvent
	subs  []*subscription
}

type subscriptionKey struct {
	eventType changenotifier.EventType
	table     string
}

type subscription struct {
	mu       sync.Mutex
	notifier *changeNotifier
	key      subscriptionKey
	filters  []changenotifier.Filter
	ch       chan changenotifier.Event
	dropped  bool
}

func (s *subscription) notifyEvent(event changenotifier.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ch == nil {
		return
	}
	select {
	case s.ch <- event:
	default:
		s.dropped = true
	}
}

func (s *subscription) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ch == nil {
		return // Already closed
	}
	close(s.ch)
	s.ch = nil

	s.notifier.mu.Lock()
	defer s.notifier.mu.Unlock()
	keySubs := s.notifier.subs[s.key]
	for i, sub := range keySubs {
		if sub == s {
			keySubs = append(keySubs[:i], keySubs[i+1:]...)
			if len(keySubs) == 0 {
				delete(s.notifier.subs, s.key)
			} else {
				s.notifier.subs[s.key] = keySubs
			}
			return
		}
	}
}

func (s *subscription) WaitForEvent(ctx context.Context) (changenotifier.Event, error) {
	s.mu.Lock()
	dropped := s.dropped
	s.mu.Unlock()
	if dropped {
		select {
		case evt := <-s.ch:
			return evt, nil
		default:
			return nil, fmt.Errorf("events were dropped for this subscription")
		}
	}

	select {
	case evt := <-s.ch:
		return evt, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
