package graph

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"

	perrors "github.com/partite-ai/mesh/pkg/errors"
)

// The limits a GraphQL server applies to one request, so that no caller can
// make it parse, select or hold much more than a client needs.
const (
	// MaxPageSize is the most records one page of a list may ask for.
	MaxPageSize = 1000

	// MaxQueryTokens bounds the tokens of a query document.
	MaxQueryTokens = 15000

	// MaxOperationValues bounds the values one operation outputs, as
	// OperationValueLimit counts them. The largest operations the web UI, the
	// CLI and the Terraform provider send come to about 120,000 at pages of
	// 1000.
	MaxOperationValues = 250_000

	// MaxRequestDuration bounds how long the server works on one request.
	MaxRequestDuration = 60 * time.Second

	// MaxConcurrentRootFields is the most root fields of one operation that
	// run at once.
	MaxConcurrentRootFields = 4

	// maxJSONBodyBytes bounds a request body that is not a multipart upload.
	// gqlgen bounds an upload itself, at 32 MB.
	maxJSONBodyBytes = 4 << 20
)

// CheckPageSize returns an error for a page size below zero or above
// MaxPageSize.
func CheckPageSize(first int) error {
	if first < 0 || first > MaxPageSize {
		return perrors.WithErrorCategory(
			fmt.Errorf("first must be between 0 and %d, not %d", MaxPageSize, first),
			perrors.ErrorCategoryValidation)
	}
	return nil
}

// LimitRequestBody reads a request body that is not a multipart upload into
// memory before next runs, up to maxJSONBodyBytes, and refuses a larger one
// with 413. gqlgen reads such a body whole, with no limit of its own.
func LimitRequestBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType != "multipart/form-data" {
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
			if err != nil {
				if _, ok := perrors.AsT[*http.MaxBytesError](err); ok {
					http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "the request body could not be read", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
		}
		next.ServeHTTP(w, r)
	})
}

// LimitRequestDuration ends a request's context after MaxRequestDuration.
// The transaction of each root field runs in that context, so its database
// work stops with it.
func LimitRequestDuration(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), MaxRequestDuration)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ConcurrentRootFieldLimit is a gqlgen extension that lets at most Limit root
// fields of one operation run at once. The servers give each root field a
// transaction of its own, which holds a database connection, and the root
// fields of a query run concurrently. Without a limit, one query of many
// aliased fields would take as many connections.
//
// It must be added before the extension that opens the transactions, so that a
// root field waits for its turn before it opens one.
type ConcurrentRootFieldLimit struct {
	Limit int
}

var (
	_ graphql.HandlerExtension     = ConcurrentRootFieldLimit{}
	_ graphql.OperationInterceptor = ConcurrentRootFieldLimit{}
	_ graphql.RootFieldInterceptor = ConcurrentRootFieldLimit{}
)

type rootFieldSlotsKey struct{}

func (ConcurrentRootFieldLimit) ExtensionName() string {
	return "ConcurrentRootFieldLimit"
}

func (l ConcurrentRootFieldLimit) Validate(graphql.ExecutableSchema) error {
	if l.Limit < 1 {
		return fmt.Errorf("the limit of concurrent root fields must be at least 1, not %d", l.Limit)
	}
	return nil
}

func (l ConcurrentRootFieldLimit) InterceptOperation(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	return next(context.WithValue(ctx, rootFieldSlotsKey{}, make(chan struct{}, l.Limit)))
}

func (ConcurrentRootFieldLimit) InterceptRootField(ctx context.Context, next graphql.RootResolver) graphql.Marshaler {
	slots, ok := ctx.Value(rootFieldSlotsKey{}).(chan struct{})
	if !ok {
		return next(ctx)
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		graphql.AddError(ctx, gqlerror.Errorf("the request ended before this field ran"))
		return graphql.Null
	}
	defer func() { <-slots }()
	return next(ctx)
}
