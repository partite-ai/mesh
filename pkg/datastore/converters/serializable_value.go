package converters

import (
	"bytes"
	"database/sql/driver"
	"fmt"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func SerializableValueScanner[T serializable.Value](wrapped *T) *serializableValueScanner[T] {
	return &serializableValueScanner[T]{
		wrapped: wrapped,
	}
}

type serializableValueScanner[T serializable.Value] struct {
	wrapped *T
}

func (s *serializableValueScanner[T]) Scan(src any) error {
	if src == nil {
		var empty T
		*s.wrapped = empty
		return nil
	}

	b, err := ensureByteSlice(src)
	if err != nil {
		return err
	}

	v, err := serializable.ReadValueJSON(bytes.NewReader(b))
	if err != nil {
		return err
	}

	switch v := v.(type) {
	case nil:
		var empty T
		*s.wrapped = empty
		return nil
	case T:
		*s.wrapped = v
		return nil
	default:
		return fmt.Errorf("unexpected type: %T", v)
	}
}

func SerializableValueValuer[T serializable.Value](wrapped T) *serializableValueValuer[T] {
	return &serializableValueValuer[T]{
		wrapped: wrapped,
	}
}

type serializableValueValuer[T serializable.Value] struct {
	wrapped T
}

func (v *serializableValueValuer[T]) Value() (driver.Value, error) {
	switch any(v.wrapped).(type) {
	case nil:
		return nil, nil
	}
	return serializable.AppendValueJSON(nil, v.wrapped)
}
