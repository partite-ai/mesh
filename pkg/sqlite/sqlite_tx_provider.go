package sqlite

import (
	"context"
	"fmt"
	"sync"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/modelg"
	"zombiezen.com/go/sqlite"
)

type SqliteTXProvider struct {
	writeMu        sync.Mutex
	db             modelg.TxDB
	changeNotifier *changeNotifier
}

func NewSqliteTXProvider(db modelg.TxDB) *SqliteTXProvider {
	return &SqliteTXProvider{
		db:             db,
		changeNotifier: newChangeNotifier(),
	}
}

func (p *SqliteTXProvider) ChangeNotifier() changenotifier.ChangeNotifier {
	return p.changeNotifier
}

func (p *SqliteTXProvider) Unwrap(target any) bool {
	if uw, ok := p.db.(modelg.Unwrappable); ok {
		return uw.Unwrap(target)
	}
	return false
}

func (p *SqliteTXProvider) BeginTx(ctx context.Context, opts *modelg.TxOpts) (modelg.Tx, error) {
	readonly := opts != nil && opts.ReadOnly

	var done func()
	if !readonly {
		p.writeMu.Lock()
		done = func() {
			p.writeMu.Unlock()
		}
	}

	tx, err := p.db.Begin(ctx, opts)
	if err != nil {
		if done != nil {
			done()
		}
		return nil, err
	}

	var sess *sqlite.Session
	if !readonly {
		if conn, ok := modelg.Unwrap[*sqlite.Conn](tx); ok {
			sess, err = conn.CreateSession("")
			if err != nil {
				if done != nil {
					done()
				}
				tx.Rollback(context.Background())
				return nil, err
			}

			err = sess.Attach("")
			if err != nil {
				if done != nil {
					done()
				}
				tx.Rollback(context.Background())
				return nil, err
			}
		}
	}

	return &sqliteTx{
		Tx:      tx,
		done:    done,
		session: sess,
		notif:   p.changeNotifier,
	}, nil
}

func (p *SqliteTXProvider) CreateVariablesScope() modelg.QueryVariablesScope {
	return p.db.CreateVariablesScope()
}

type sqliteTx struct {
	modelg.Tx
	done    func()
	session *sqlite.Session
	notif   *changeNotifier
}

func (t *sqliteTx) Commit(ctx context.Context) error {
	var notifications []*subscriptionMatch
	if t.session != nil {
		defer t.session.Delete()
		sess := t.session
		t.session = nil
		conn, _ := modelg.Unwrap[*sqlite.Conn](t.Tx)

		var err error
		notifications, err = t.notif.prepareMatches(conn, sess)
		if err != nil {
			return fmt.Errorf("failed to prepare notifications: %w", err)
		}
	}

	err := t.Tx.Commit(ctx)
	if t.done != nil {
		t.done()
		t.done = nil
	}

	if err != nil {
		return err
	}

	for _, match := range notifications {
		for _, sub := range match.subs {
			sub.notifyEvent(match.event)
		}
	}

	return nil
}

func (t *sqliteTx) Rollback(ctx context.Context) error {
	defer func() {
		if t.done != nil {
			t.done()
			t.done = nil
		}

		if t.session != nil {
			t.session.Delete()
			t.session = nil
		}
	}()
	return t.Tx.Rollback(ctx)
}
