package scalars

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/99designs/gqlgen/graphql"
)

// MarshalJSON implements graphql.Marshaler interface
func MarshalJSON(v any) graphql.Marshaler {
	return graphql.WriterFunc(func(w io.Writer) {
		byteData, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		_, err = w.Write(byteData)
		if err != nil {
			panic(err)
		}
	})
}

// UnmarshalJSON implements graphql.Unmarshaler interface
func UnmarshalJSON(v any) (any, error) {
	switch v := v.(type) {
	case string:
		var obj any
		err := json.Unmarshal([]byte(v), &obj)
		return obj, err
	case []byte:
		var obj any
		err := json.Unmarshal(v, &obj)
		return obj, err
	case map[string]any:
		return v, nil
	default:
		return nil, fmt.Errorf("unsupported type: %T", v)
	}
}
