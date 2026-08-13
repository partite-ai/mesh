package converters

import (
	"database/sql/driver"
	"encoding/json"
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
	if src == nil {
		var empty T
		*w.wrapped = empty
		return nil
	}

	b, err := ensureByteSlice(src)
	if err != nil {
		return err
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
	return json.Marshal(w.wrapped)
}
