package scalars

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func MarshalSerializableTMap(v *serializable.TMap) graphql.ContextMarshaler {
	return MarshalSerializableType(v)
}

func UnmarshalSerializableTMap(ctx context.Context, v any) (*serializable.TMap, error) {
	value, err := UnmarshalSerializableType(ctx, v)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, nil
	}
	t, ok := value.(*serializable.TMap)
	if !ok {
		return nil, fmt.Errorf("unexpected type: %T", value)
	}
	return t, nil
}

func MarshalSerializableType(v serializable.Type) graphql.ContextMarshaler {
	return graphql.ContextWriterFunc(func(ctx context.Context, w io.Writer) error {
		if v == nil {
			_, err := w.Write([]byte("null"))
			return err
		}

		jsonSchema := serializable.JsonSchemaFromType(v)
		b, err := json.Marshal(jsonSchema)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
}

func UnmarshalSerializableType(ctx context.Context, v any) (serializable.Type, error) {
	switch v := v.(type) {
	case nil:
		return nil, nil
	case map[string]any:
		return serializable.TypeFromJsonSchemaMap(v)
	case string:
		return serializable.TypeFromJsonSchema(strings.NewReader(v))
	default:
		return nil, fmt.Errorf("%T is not an object", v)
	}
}
