package graph

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"sync/atomic"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/errcode"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// OperationValueLimit is a gqlgen extension that stops an operation once it
// has output more than Limit values. It counts each value as it is output,
// before the field that gives it runs: a field counts 1, or the weight its
// @cost directive gives, and a list of scalars or enums also counts each
// item, which has no fields of its own to count. An object in a list counts
// through its fields. So an operation pays for what it outputs, however it
// pages, nests, repeats or aliases its fields.
//
// Once over the limit, no further field runs, and the response is the limit's
// error alone. The root fields' transactions see the error, so nothing the
// operation wrote is committed.
type OperationValueLimit struct {
	Limit int64
}

var (
	_ graphql.HandlerExtension     = OperationValueLimit{}
	_ graphql.OperationInterceptor = OperationValueLimit{}
	_ graphql.FieldInterceptor     = OperationValueLimit{}
	_ graphql.ResponseInterceptor  = OperationValueLimit{}
)

// operationValues counts the values one operation has output.
type operationValues struct {
	counted   atomic.Int64
	overLimit atomic.Bool
}

type operationValuesKey struct{}

// errTooManyValues stops a field once its operation is over the limit. The
// response carries the limit's own error in place of these.
var errTooManyValues = errors.New("the operation outputs too many values")

func (OperationValueLimit) ExtensionName() string {
	return "OperationValueLimit"
}

func (l OperationValueLimit) Validate(graphql.ExecutableSchema) error {
	if l.Limit < 1 {
		return errors.New("the limit of values an operation outputs must be at least 1")
	}
	return nil
}

func (OperationValueLimit) InterceptOperation(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	return next(context.WithValue(ctx, operationValuesKey{}, &operationValues{}))
}

func (l OperationValueLimit) InterceptField(ctx context.Context, next graphql.Resolver) (any, error) {
	values, ok := ctx.Value(operationValuesKey{}).(*operationValues)
	if !ok {
		return next(ctx)
	}
	field := graphql.GetFieldContext(ctx)
	if !values.count(fieldWeight(field), l.Limit) {
		return nil, errTooManyValues
	}
	result, err := next(ctx)
	if err != nil {
		return result, err
	}
	if !values.count(scalarItems(field, result), l.Limit) {
		return nil, errTooManyValues
	}
	return result, nil
}

func (l OperationValueLimit) InterceptResponse(ctx context.Context, next graphql.ResponseHandler) *graphql.Response {
	response := next(ctx)
	values, ok := ctx.Value(operationValuesKey{}).(*operationValues)
	if !ok || !values.overLimit.Load() {
		return response
	}
	err := gqlerror.Errorf("the operation outputs more than %d values; ask for smaller pages or fewer fields", l.Limit)
	errcode.Set(err, "OPERATION_VALUE_LIMIT_EXCEEDED")
	return &graphql.Response{Errors: gqlerror.List{err}}
}

// count adds n values, and reports false once the operation is over limit.
func (v *operationValues) count(n, limit int64) bool {
	if v.overLimit.Load() {
		return false
	}
	if v.counted.Add(n) > limit {
		v.overLimit.Store(true)
		return false
	}
	return true
}

// fieldWeight is how many values a field counts as: the weight its @cost
// directive gives, or 1.
func fieldWeight(field *graphql.FieldContext) int64 {
	if field == nil || field.Field.Definition == nil {
		return 1
	}
	cost := field.Field.Definition.Directives.ForName("cost")
	if cost == nil {
		return 1
	}
	if arg := cost.Arguments.ForName("weight"); arg != nil {
		if weight, err := strconv.ParseInt(arg.Value.Raw, 10, 64); err == nil && weight > 0 {
			return weight
		}
	}
	return 1
}

// scalarItems is how many items a field's list of scalars or enums holds,
// and 0 for any other field: those items have no fields of their own to be
// counted by.
func scalarItems(field *graphql.FieldContext, result any) int64 {
	if field == nil || field.Field.Definition == nil || field.Field.Definition.Type.Elem == nil || len(field.Field.Selections) > 0 {
		return 0
	}
	list := reflect.ValueOf(result)
	for list.Kind() == reflect.Pointer && !list.IsNil() {
		list = list.Elem()
	}
	if list.Kind() != reflect.Slice && list.Kind() != reflect.Array {
		return 0
	}
	return int64(list.Len())
}
