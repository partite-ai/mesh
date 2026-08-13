package scalars

import (
	"fmt"
	"io"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

func MarshalModelComplexity(v model.Complexity) graphql.Marshaler {
	return graphql.WriterFunc(func(w io.Writer) {
		switch v {
		case model.ComplexityLow:
			w.Write([]byte(`"LOW"`))
		case model.ComplexityMedium:
			w.Write([]byte(`"MEDIUM"`))
		case model.ComplexityHigh:
			w.Write([]byte(`"HIGH"`))
		default:
			w.Write([]byte(`null`))
		}
	})
}

func UnmarshalModelComplexity(v interface{}) (model.Complexity, error) {
	switch v := v.(type) {
	case string:
		switch v {
		case "LOW":
			return model.ComplexityLow, nil
		case "MEDIUM":
			return model.ComplexityMedium, nil
		case "HIGH":
			return model.ComplexityHigh, nil
		default:
			return 0, fmt.Errorf("invalid value: %s", v)
		}
	case nil:
		return 0, nil
	default:
		return 0, fmt.Errorf("%T is not a string", v)
	}
}
