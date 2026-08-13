package scalars

import (
	"context"
	"fmt"
	"io"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"
)

func MarshalOptionalString(v optional.Optional[string]) graphql.ContextMarshaler {
	return MarshalOptional(v)
}

func UnmarshalOptionalString(ctx context.Context, v interface{}) (optional.Optional[string], error) {
	return UnmarshalOptional[string](ctx, v)
}

func MarshalOptionalFloat(v optional.Optional[float64]) graphql.ContextMarshaler {
	return MarshalOptional(v)
}

func UnmarshalOptionalFloat(ctx context.Context, v interface{}) (optional.Optional[float64], error) {
	return UnmarshalOptional[float64](ctx, v)
}

func MarshalOptionalInt(v optional.Optional[int]) graphql.ContextMarshaler {
	return MarshalOptional(v)
}

func UnmarshalOptionalInt(ctx context.Context, v interface{}) (optional.Optional[int], error) {
	return UnmarshalOptional[int](ctx, v)
}

func MarshalOptional[T any](v optional.Optional[T]) graphql.ContextMarshaler {
	return graphql.ContextWriterFunc(func(ctx context.Context, w io.Writer) error {
		if !v.HasValue() {
			_, err := w.Write([]byte("null"))
			return err
		}
		graphql.MarshalAny(v.Value()).MarshalGQL(w)
		return nil
	})
}

func UnmarshalOptional[T any](ctx context.Context, v interface{}) (optional.Optional[T], error) {
	if v == nil {
		return optional.Nil[T](), nil
	}
	cnv, ok := v.(T)
	if !ok {
		return optional.Optional[T]{}, fmt.Errorf("unexpected type: %T", v)
	}

	return optional.Of(cnv), nil
}
