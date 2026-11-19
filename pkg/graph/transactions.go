package graph

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// readTransaction is the transaction a field with no transaction of its own
// reads the configuration in, before it waits on anything outside the mesh.
var readTransaction = &tx.Opts{ReadOnly: true}

// RootFieldTransactions is the transaction hook of a GraphQL server. Each root
// field runs in a transaction of its own, read-only for a query, which the
// hook commits after the field and its child fields when the response has no
// errors, and rolls back otherwise. Two directives change that, and they can
// be used together:
//
//   - A field marked @noTransaction gets none. Its resolver opens what it
//     needs.
//   - An introspection field, such as __schema, gets none: it reads the
//     schema, not the database, so a caller with no organization can make it.
//   - A field marked @preparedOperation runs its prepare method first, with no
//     transaction open. The field's directive then opens the field's
//     transaction, unless the field is also marked @noTransaction, and the
//     hook finishes it as it finishes its own.
func RootFieldTransactions(db *tx.DB) graphql.RootFieldMiddleware {
	return func(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
		var directives ast.DirectiveList
		if field := graphql.GetRootFieldContext(ctx).Field; field.Field != nil && field.Definition != nil {
			directives = field.Definition.Directives
		}

		switch {
		case strings.HasPrefix(graphql.GetRootFieldContext(ctx).Field.Name, "__"):
			return next(ctx)
		case directives.ForName("preparedOperation") != nil:
			opened := &preparedOperationTransaction{}
			result := next(context.WithValue(ctx, preparedOperationTransactionKey{}, opened))
			if opened.commit == nil {
				// The field has no transaction, or failed before it opened.
				return result
			}
			return finishRootFieldTransaction(ctx, result, opened.commit, opened.done)
		case directives.ForName("noTransaction") != nil:
			return next(ctx)
		}

		ctx, commit, done, err := db.TransactionCtx(ctx, rootFieldTransaction(ctx))
		if err != nil {
			graphql.AddError(ctx, err)
			return graphql.Null
		}
		return finishRootFieldTransaction(ctx, next(ctx), commit, done)
	}
}

// rootFieldTransaction is the transaction a root field runs in: read-only for
// a query, and a write for a mutation.
func rootFieldTransaction(ctx context.Context) *tx.Opts {
	return &tx.Opts{ReadOnly: graphql.GetOperationContext(ctx).Operation.Operation == ast.Query}
}

func finishRootFieldTransaction(ctx context.Context, result graphql.Marshaler, commit func() error, done context.CancelFunc) graphql.Marshaler {
	defer done()
	if graphql.GetErrors(ctx) != nil {
		return result
	}
	if err := commit(); err != nil {
		graphql.AddError(ctx, err)
		return graphql.Null
	}
	return result
}

// preparedOperationTransaction is the transaction a prepared operation's
// directive opened, for the root field hook to finish.
type preparedOperationTransaction struct {
	commit func() error
	done   context.CancelFunc
}

type preparedOperationTransactionKey struct{}

// preparedResultKey holds what a prepared operation's prepare method returned.
type preparedResultKey struct{}

// PreparedResult is what the prepare method of the prepared operation running
// in ctx returned. Each prepared operation's generated <field>PreparedFrom
// reads it with its type.
func PreparedResult[T any](ctx context.Context) T {
	return ctx.Value(preparedResultKey{}).(T)
}

// A PrepareOperation finds the prepare method of the prepared operation fc is,
// and runs it. It reports known false for a field it has no prepare method
// for. The plugin in preparedoperation generates one for each resolver
// package, as the package's Resolver.PrepareOperation.
type PrepareOperation func(ctx context.Context, fc *graphql.FieldContext) (prepared any, known bool, err error)

// PreparedOperationDirective implements @preparedOperation, with prepare
// finding each field's prepare method. It runs the method with no transaction
// open; the method opens what it needs itself. It then opens the field's
// transaction, hands it to the root field hook to finish, and runs the
// resolver in it with what prepare returned. The child fields resolve in the
// same transaction. A field also marked @noTransaction gets none, and its
// resolver runs with only what prepare returned.
func PreparedOperationDirective(db *tx.DB, prepare PrepareOperation) func(ctx context.Context, obj any, next graphql.Resolver) (any, error) {
	return func(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
		opened, ok := ctx.Value(preparedOperationTransactionKey{}).(*preparedOperationTransaction)
		if !ok {
			return nil, errors.New("a prepared operation runs only under RootFieldTransactions")
		}
		fc := graphql.GetFieldContext(ctx)
		prepared, known, err := prepare(ctx, fc)
		if err != nil {
			return nil, err
		}
		if !known {
			return nil, fmt.Errorf("%s.%s has no prepare method", fc.Object, fc.Field.Name)
		}
		if fc.Field.Definition.Directives.ForName("noTransaction") != nil {
			return next(context.WithValue(ctx, preparedResultKey{}, prepared))
		}
		ctx, commit, done, err := db.TransactionCtx(ctx, rootFieldTransaction(ctx))
		if err != nil {
			return nil, err
		}
		opened.commit, opened.done = commit, done
		return next(context.WithValue(ctx, preparedResultKey{}, prepared))
	}
}
