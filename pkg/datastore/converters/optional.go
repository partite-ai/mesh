package converters

import (
	"database/sql"
	"database/sql/driver"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

func OptionalScanner[T any](wrapped *optional.Optional[T], createScanner func(*T) sql.Scanner) *optionalScanner[T] {
	return &optionalScanner[T]{
		wrapped:       wrapped,
		createScanner: createScanner,
	}
}

type optionalScanner[T any] struct {
	wrapped       *optional.Optional[T]
	createScanner func(*T) sql.Scanner
}

func (w *optionalScanner[T]) Scan(src any) error {
	if src == nil {
		*w.wrapped = optional.Nil[T]()
		return nil
	}

	var value T
	if err := w.createScanner(&value).Scan(src); err != nil {
		*w.wrapped = optional.Optional[T]{}
		return err
	}

	*w.wrapped = optional.Of(value)
	return nil
}

func OptionalValuer[T any](wrapped optional.Optional[T], createValuer func(T) driver.Valuer) *optionalValuer[T] {
	return &optionalValuer[T]{
		wrapped:      wrapped,
		createValuer: createValuer,
	}
}

type optionalValuer[T any] struct {
	wrapped      optional.Optional[T]
	createValuer func(T) driver.Valuer
}

func (w *optionalValuer[T]) Value() (driver.Value, error) {
	if !w.wrapped.IsSet() || w.wrapped.IsNil() {
		return nil, nil
	}

	return w.createValuer(w.wrapped.Value()).Value()
}

func (w *optionalValuer[T]) SQLText(mode string) string {
	if !w.wrapped.IsSet() || w.wrapped.IsNil() {
		return ""
	}

	if txtexter, ok := any(w.wrapped.Value()).(common.SQLTexter); ok {
		return txtexter.SQLText(mode)
	}

	return ""
}
