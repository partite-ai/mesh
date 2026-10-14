package graph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/partite-ai/optional"
	"math"
)

func traceUsageGraphCount(value optional.Optional[int]) (*int, error) {
	if !value.HasValue() {
		return nil, nil
	}
	count := value.Value()
	if count < 0 || count > math.MaxInt32 {
		return nil, fmt.Errorf("trace usage count outside GraphQL Int range: %d", count)
	}
	return &count, nil
}

func traceUsageGraphJSON(value optional.Optional[json.RawMessage]) (any, error) {
	if !value.HasValue() {
		return nil, nil
	}
	if !json.Valid(value.Value()) {
		return nil, fmt.Errorf("invalid trace JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(value.Value()))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil, fmt.Errorf("invalid trace JSON object: %w", err)
	}
	return object, nil
}
