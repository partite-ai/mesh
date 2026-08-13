package converters

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func SerializableTypeScanner[T serializable.Type](wrapped *T) *serializableTypeScanner[T] {
	return &serializableTypeScanner[T]{
		wrapped: wrapped,
	}
}

type serializableTypeScanner[T serializable.Type] struct {
	wrapped *T
}

func (w *serializableTypeScanner[T]) Scan(src any) error {
	if src == nil {
		var nilValue T
		*w.wrapped = nilValue
		return nil
	}

	b, err := ensureByteSlice(src)
	if err != nil {
		return err
	}

	st, err := serializable.TypeFromJsonSchema(bytes.NewReader(b))
	if err != nil {
		return err
	}

	switch t := st.(type) {
	case T:
		*w.wrapped = t
		return nil
	default:
		return fmt.Errorf("unexpected type: %T", t)
	}
}

func SerializableTypeValuer[T serializable.Type](wrapped T) *serializableTypeValuer[T] {
	return &serializableTypeValuer[T]{
		wrapped: wrapped,
	}
}

type serializableTypeValuer[T serializable.Type] struct {
	wrapped T
}

func (c *serializableTypeValuer[T]) Value() (driver.Value, error) {
	if reflect.ValueOf(c.wrapped).IsNil() {
		return nil, nil
	}
	jsonSchema := serializable.JsonSchemaFromType(c.wrapped)
	return json.Marshal(jsonSchema)
}
