package converters

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/partite-ai/optional"
)

func JSONScanner[T any](wrapped *T) *jsonScanner[T] {
	return &jsonScanner[T]{
		wrapped: wrapped,
	}
}

type jsonScanner[T any] struct {
	wrapped *T
}

func (w *jsonScanner[T]) Scan(src any) error {
	if wrapped, ok := any(w.wrapped).(*optional.Optional[json.RawMessage]); ok {
		if src == nil {
			*wrapped = optional.Nil[json.RawMessage]()
			return nil
		}
		var raw json.RawMessage
		if err := JSONScanner(&raw).Scan(src); err != nil {
			return err
		}
		*wrapped = optional.Of(raw)
		return nil
	}
	if src == nil {
		var empty T
		*w.wrapped = empty
		return nil
	}

	b, err := ensureByteSlice(src)
	if err != nil {
		return err
	}
	if raw, ok := any(w.wrapped).(*json.RawMessage); ok {
		if !json.Valid(b) {
			return fmt.Errorf("invalid raw JSON")
		}
		*raw = slices.Clone(b)
		return nil
	}
	return json.Unmarshal(b, w.wrapped)
}

func JSONValuer[T any](wrapped T) *jsonValuer[T] {
	return &jsonValuer[T]{
		wrapped: wrapped,
	}
}

type jsonValuer[T any] struct {
	wrapped T
}

func (w *jsonValuer[T]) Value() (driver.Value, error) {
	if wrapped, ok := any(w.wrapped).(optional.Optional[json.RawMessage]); ok {
		if !wrapped.HasValue() {
			return nil, nil
		}
		return JSONValuer(wrapped.Value()).Value()
	}
	if raw, ok := any(w.wrapped).(json.RawMessage); ok {
		if raw == nil {
			return []byte("null"), nil
		}
		if !json.Valid(raw) {
			return nil, fmt.Errorf("invalid raw JSON")
		}
		return []byte(slices.Clone(raw)), nil
	}
	return json.Marshal(w.wrapped)
}
