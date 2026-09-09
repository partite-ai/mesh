package sqlite

import (
	"bytes"
	"context"
	"fmt"
	"sync"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/log"
)

type changeNotifier struct {
	mu       sync.RWMutex
	watchers map[watchKey][]*watcher
}

func newChangeNotifier() *changeNotifier {
	return &changeNotifier{
		watchers: make(map[watchKey][]*watcher),
	}
}

func (cn *changeNotifier) Watch(eventType changenotifier.EventType, table string, filter ...changenotifier.Filter) changenotifier.Watcher {
	cn.mu.Lock()
	defer cn.mu.Unlock()

	key := watchKey{eventType: eventType, table: table}
	w := &watcher{
		notifier: cn,
		key:      key,
		filters:  filter,
		ch:       make(chan struct{}, 1),
		done:     make(chan struct{}),
	}
	cn.watchers[key] = append(cn.watchers[key], w)
	return w
}

func (cn *changeNotifier) prepareMatches(ctx context.Context, conn *sqlite.Conn, sess *sqlite.Session) ([]*watcher, error) {
	matched := make(map[*watcher]bool)
	var matchedList []*watcher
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
		ws := cn.watchers[watchKey{eventType: eventType, table: tableName}]
		if len(ws) == 0 {
			continue // No watchers for this event type and table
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

		for _, w := range ws {
			if matched[w] {
				continue
			}
			if w.matches(ctx, event) {
				matched[w] = true
				matchedList = append(matchedList, w)
			}
		}
	}

	return matchedList, nil
}

type watchKey struct {
	eventType changenotifier.EventType
	table     string
}

type watcher struct {
	notifier  *changeNotifier
	key       watchKey
	filters   []changenotifier.Filter
	ch        chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func (w *watcher) matches(ctx context.Context, event changenotifier.Event) bool {
	for _, filter := range w.filters {
		ok, err := filter.Matches(event)
		if err != nil {
			log.Warn(ctx, "change watcher filter failed; waking watcher", "table", w.key.table, "error", err)
			return true
		}
		if !ok {
			return false
		}
	}
	return true
}

func (w *watcher) wake() {
	select {
	case w.ch <- struct{}{}:
	default:
	}
}

func (w *watcher) Close() {
	w.closeOnce.Do(func() {
		close(w.done)

		w.notifier.mu.Lock()
		defer w.notifier.mu.Unlock()
		keyWatchers := w.notifier.watchers[w.key]
		for i, other := range keyWatchers {
			if other == w {
				keyWatchers = append(keyWatchers[:i], keyWatchers[i+1:]...)
				if len(keyWatchers) == 0 {
					delete(w.notifier.watchers, w.key)
				} else {
					w.notifier.watchers[w.key] = keyWatchers
				}
				return
			}
		}
	})
}

func (w *watcher) Wait(ctx context.Context) error {
	select {
	case <-w.done:
		return changenotifier.ErrWatcherClosed
	default:
	}

	select {
	case <-w.ch:
		return nil
	case <-w.done:
		return changenotifier.ErrWatcherClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}
