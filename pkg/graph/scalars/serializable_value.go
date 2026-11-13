package scalars

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func MarshalSerializableValue(b serializable.Value) graphql.ContextMarshaler {
	return graphql.ContextWriterFunc(func(ctx context.Context, w io.Writer) error {
		if b == nil {
			_, err := w.Write([]byte("null"))
			return err
		}

		return serializable.WriteRawJSON(w, b)
	})
}

func UnmarshalSerializableValue(ctx context.Context, v interface{}) (serializable.Value, error) {
	return serializableFromAny(v)
}

func serializableFromAny(v interface{}) (serializable.Value, error) {
	switch v := v.(type) {
	case map[string]any:
		props := make([]serializable.ObjectProperty, 0, len(v))
		for k, v := range v {
			prop, err := serializableFromAny(v)
			if err != nil {
				return nil, err
			}
			props = append(props, serializable.ObjectProperty{
				Key:   k,
				Value: prop,
			})
		}
		return serializable.NewMap(props...), nil
	case []any:
		items := make([]serializable.Value, 0, len(v))
		for _, v := range v {
			item, err := serializableFromAny(v)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return serializable.NewList(items...), nil
	case string:
		return serializable.VString(v), nil
	case int:
		return serializable.VInt(v), nil
	case float64:
		return serializable.VFloat(v), nil
	case json.Number:
		return serializable.ReadRawDeserializedJSON(v)
	case bool:
		return serializable.VBool(v), nil
	case nil:
		return nil, nil
	default:
		return nil, fmt.Errorf("%T is not a supported type", v)
	}
}
