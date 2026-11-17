package tx

import (
	"context"
	"database/sql"
	"fmt"
	"iter"
	"sync"

	"github.com/partite-ai/modelg"
)

type DB struct {
	db TxProvider
}

type Opts struct {
	ForceNewTransaction bool
	NestedTransaction   bool
	ReadOnly            bool
	Isolation           sql.IsolationLevel
}

type TxProvider interface {
	BeginTx(ctx context.Context, opts *modelg.TxOpts) (modelg.Tx, error)
	CreateVariablesScope() modelg.QueryVariablesScope
}

func NewDB(db TxProvider) *DB {
	return &DB{db: db}
}

func (p *DB) Query(ctx context.Context, query string, args ...any) iter.Seq2[modelg.Row, error] {
	txInfo, ok := ctx.Value(p).(*txInfo)
	if !ok {
		return func(yield func(modelg.Row, error) bool) {
			yield(nil, fmt.Errorf("no transaction found in context"))
		}
	}

	return func(yield func(modelg.Row, error) bool) {
		txInfo.mu.Lock()
		defer txInfo.mu.Unlock()

		for rs, err := range txInfo.tx.Query(ctx, query, args...) {
			if !yield(rs, err) {
				return
			}
		}
	}
}

func (p *DB) Exec(ctx context.Context, query string, args ...any) (modelg.Result, error) {
	txInfo, ok := ctx.Value(p).(*txInfo)
	if !ok {
		return nil, fmt.Errorf("no transaction found in context")
	}

	txInfo.mu.Lock()
	defer txInfo.mu.Unlock()
	return txInfo.tx.Exec(ctx, query, args...)
}

func (p *DB) CreateVariablesScope() modelg.QueryVariablesScope {
	return p.db.CreateVariablesScope()
}

func (p *DB) TransactionCtx(ctx context.Context, opts *Opts) (context.Context, func() error, context.CancelFunc, error) {
	// If a nested transaction was requested, use that
	if opts != nil && opts.NestedTransaction {
		parentTxi, ok := ctx.Value(p).(*txInfo)
		if !ok {
			return nil, nil, nil, fmt.Errorf("no transaction found in context for nested transaction")
		}

		nestedTx, err := parentTxi.tx.BeginNested(ctx)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to begin nested transaction: %w", err)
		}

		nestedTxi := &txInfo{tx: nestedTx}
		childCtx, cancel := context.WithCancel(context.WithValue(ctx, p, nestedTxi))

		committed := false
		return childCtx, func() error {
				err := nestedTx.Commit(childCtx)
				if err != nil {
					return err
				}
				committed = true
				// What the nested transaction wrote now commits or rolls back
				// with its parent, and so do its callbacks.
				nestedTxi.mu.Lock()
				afterCommit, afterRollback := nestedTxi.afterCommit, nestedTxi.afterRollback
				nestedTxi.mu.Unlock()
				parentTxi.mu.Lock()
				parentTxi.afterCommit = append(parentTxi.afterCommit, afterCommit...)
				parentTxi.afterRollback = append(parentTxi.afterRollback, afterRollback...)
				parentTxi.mu.Unlock()
				return nil
			}, func() {
				if !committed {
					nestedTx.Rollback(childCtx)
					nestedTxi.runAfterRollback()
				}
				cancel()
			}, nil
	}

	// Not nested: use existing unless force new was specified
	if opts == nil || !opts.ForceNewTransaction {
		_, ok := ctx.Value(p).(*txInfo)
		if ok {
			return ctx, func() error {
				return nil
			}, func() {}, nil
		}
	}

	// Not using existing tx, make a new one
	ctx, cancel := context.WithCancel(ctx)
	var modelgTxOpts *modelg.TxOpts
	if opts != nil {
		modelgTxOpts = &modelg.TxOpts{
			ReadOnly:  opts.ReadOnly,
			Isolation: opts.Isolation,
		}
	}
	tx, err := p.db.BeginTx(ctx, modelgTxOpts)
	if err != nil {
		cancel()
		return ctx, nil, func() {}, err
	}

	txi := &txInfo{tx: tx}
	ctx = context.WithValue(ctx, p, txi)
	committed := false
	return ctx, func() error {
			err := tx.Commit(ctx)
			if err != nil {
				return err
			}
			committed = true

			txi.mu.Lock()
			afterCommit := txi.afterCommit
			txi.mu.Unlock()
			for _, callback := range afterCommit {
				callback()
			}

			return nil
		}, func() {
			if !committed {
				tx.Rollback(ctx)
				txi.runAfterRollback()
			}
			cancel()
		}, nil
}

// CallAfterCommit calls callback once the transaction of ctx commits. A nested
// transaction's callback waits for the outermost transaction to commit. It
// fails when ctx has no transaction.
func (p *DB) CallAfterCommit(ctx context.Context, callback func()) error {
	txi, ok := ctx.Value(p).(*txInfo)
	if !ok {
		return fmt.Errorf("no transaction to call back after")
	}
	txi.CallAfterCommit(callback)
	return nil
}

// CallAfterRollback calls callback if the transaction of ctx ends without
// committing, or a nested transaction it is in rolls back. It fails when ctx
// has no transaction.
func (p *DB) CallAfterRollback(ctx context.Context, callback func()) error {
	txi, ok := ctx.Value(p).(*txInfo)
	if !ok {
		return fmt.Errorf("no transaction to call back after")
	}
	txi.mu.Lock()
	defer txi.mu.Unlock()
	txi.afterRollback = append(txi.afterRollback, callback)
	return nil
}

func (p *DB) Unwrap(target any) bool {
	if uw, ok := p.db.(modelg.Unwrappable); ok {
		return uw.Unwrap(target)
	}
	return false
}

func DoTx[T any](ctx context.Context, db *DB, opts *Opts, fn func(ctx context.Context) (T, error)) (T, error) {
	var zero T

	ctx, commit, done, err := db.TransactionCtx(ctx, opts)
	if err != nil {
		return zero, err
	}
	defer done()

	result, err := fn(ctx)
	if err != nil {
		return zero, err
	}

	err = commit()
	if err != nil {
		return zero, err
	}

	return result, nil
}

type txInfo struct {
	mu            sync.Mutex
	tx            modelg.Tx
	afterCommit   []func()
	afterRollback []func()
}

func (tx *txInfo) CallAfterCommit(callback func()) {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	tx.afterCommit = append(tx.afterCommit, callback)
}

func (tx *txInfo) runAfterRollback() {
	tx.mu.Lock()
	afterRollback := tx.afterRollback
	tx.mu.Unlock()
	for _, callback := range afterRollback {
		callback()
	}
}

// TxDB returns a handle over this database that runs on the transaction of a
// context when there is one, and opens its own when there is not.
//
// A library that takes a [modelg.TxDB] uses it to read and write inside the
// application's transaction, so what the library wrote commits with what the
// application wrote. Commit and Rollback on a transaction it joined do
// nothing, because that transaction belongs to whoever opened it and [DoTx]
// ends it. [DB.TransactionCtx] already behaves this way when it finds a
// transaction to reuse.
func (p *DB) TxDB() modelg.TxDB { return txDB{db: p} }

// A txDB runs on the transaction of a context. A statement that arrives
// outside one gets a transaction of its own, so this is usable before the
// application has opened any.
type txDB struct {
	db *DB
}

func (d txDB) CreateVariablesScope() modelg.QueryVariablesScope {
	return d.db.CreateVariablesScope()
}

func (d txDB) Begin(ctx context.Context, opts *modelg.TxOpts) (modelg.Tx, error) {
	if info, ok := ctx.Value(d.db).(*txInfo); ok {
		return joinedTx{mu: &info.mu, tx: info.tx}, nil
	}
	return d.db.db.BeginTx(ctx, opts)
}

func (d txDB) Exec(ctx context.Context, query string, args ...any) (modelg.Result, error) {
	if _, ok := ctx.Value(d.db).(*txInfo); ok {
		return d.db.Exec(ctx, query, args...)
	}
	tx, err := d.db.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	result, err := tx.Exec(ctx, query, args...)
	if err != nil {
		tx.Rollback(context.WithoutCancel(ctx))
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func (d txDB) Query(ctx context.Context, query string, args ...any) iter.Seq2[modelg.Row, error] {
	if _, ok := ctx.Value(d.db).(*txInfo); ok {
		return d.db.Query(ctx, query, args...)
	}
	return func(yield func(modelg.Row, error) bool) {
		tx, err := d.db.db.BeginTx(ctx, &modelg.TxOpts{ReadOnly: true})
		if err != nil {
			yield(nil, err)
			return
		}
		// The transaction only read, so it is rolled back either way.
		defer tx.Rollback(context.WithoutCancel(ctx))
		for row, err := range tx.Query(ctx, query, args...) {
			if !yield(row, err) {
				return
			}
		}
	}
}

// A joinedTx is the transaction of the context. It takes the same lock as
// [DB.Query] and [DB.Exec], so the library on it and the application cannot use
// the connection at the same time.
type joinedTx struct {
	mu *sync.Mutex
	tx modelg.Tx
}

func (g joinedTx) Exec(ctx context.Context, query string, args ...any) (modelg.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.tx.Exec(ctx, query, args...)
}

func (g joinedTx) Query(ctx context.Context, query string, args ...any) iter.Seq2[modelg.Row, error] {
	return func(yield func(modelg.Row, error) bool) {
		g.mu.Lock()
		defer g.mu.Unlock()

		for rs, err := range g.tx.Query(ctx, query, args...) {
			if !yield(rs, err) {
				return
			}
		}
	}
}

// BeginNested opens a savepoint on this transaction. The caller commits or
// rolls back what it returns.
func (g joinedTx) BeginNested(ctx context.Context) (modelg.Tx, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	nested, err := g.tx.BeginNested(ctx)
	if err != nil {
		return nil, err
	}
	return nestedTx{joinedTx{mu: g.mu, tx: nested}}, nil
}

// Commit and Rollback do nothing. This transaction belongs to whoever opened
// it, and [DoTx] ends it.
func (g joinedTx) Commit(ctx context.Context) error   { return nil }
func (g joinedTx) Rollback(ctx context.Context) error { return nil }

// A nestedTx is a savepoint that the caller opened, so the caller ends it.
type nestedTx struct {
	joinedTx
}

func (g nestedTx) Commit(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.tx.Commit(ctx)
}

func (g nestedTx) Rollback(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.tx.Rollback(ctx)
}
