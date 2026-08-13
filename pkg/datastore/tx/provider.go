package tx

import (
	"context"

	"github.com/partite-ai/modelg"
)

type ModelgTxProvider struct {
	db modelg.TxDB
}

func NewTxProvider(db modelg.TxDB) *ModelgTxProvider {
	return &ModelgTxProvider{
		db: db,
	}
}

func (p *ModelgTxProvider) Unwrap(target any) bool {
	if uw, ok := p.db.(modelg.Unwrappable); ok {
		return uw.Unwrap(target)
	}
	return false
}

func (p *ModelgTxProvider) BeginTx(ctx context.Context, opts *modelg.TxOpts) (modelg.Tx, error) {
	return p.db.Begin(ctx, opts)
}

func (p *ModelgTxProvider) CreateVariablesScope() modelg.QueryVariablesScope {
	return p.db.CreateVariablesScope()
}
