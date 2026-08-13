package converters

import "fmt"

func ensureByteSlice(src any) ([]byte, error) {
	switch src := src.(type) {
	case []byte:
		return src, nil
	case string:
		return []byte(src), nil
	default:
		return nil, fmt.Errorf("converters: expected []byte or string, got %T", src)
	}
}
