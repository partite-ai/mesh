package scalars

import (
	"encoding/json"
	"fmt"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/mesh/pkg/datastore/common"
)

func MarshalTag(v common.Tag) graphql.Marshaler {
	return graphql.MarshalAny(v)
}

func UnmarshalTag(v interface{}) (common.Tag, error) {
	t := common.Tag{}

	switch v := v.(type) {
	case map[string]interface{}:
		if _, ok := v["name"]; !ok {
			return t, fmt.Errorf("missing 'name' field in Tag")
		}
		if _, ok := v["value"]; !ok {
			return t, fmt.Errorf("missing 'value' field in Tag")
		}

		if name, ok := v["name"].(string); ok {
			t.Name = name
		}
		if value, ok := v["value"].(string); ok {
			t.Value = value
		}
		return t, nil
	case string:
		if err := json.Unmarshal([]byte(v), &t); err != nil {
			return t, fmt.Errorf("failed to unmarshal Tag: %w", err)
		}
	default:
		return t, fmt.Errorf("cannot unmarshal %T into common.Tag", v)
	}

	return t, nil
}
