package converters

import (
	"database/sql"
	"database/sql/driver"

	"github.com/partite-ai/mesh/pkg/datastore/common"
)

func EntityIDScanner[T any](wrapped *common.EntityID[T], createScanner func(*int64) sql.Scanner) *entityIDScanner[T] {
	return &entityIDScanner[T]{
		wrapped:          wrapped,
		createIntScanner: createScanner,
	}
}

type entityIDScanner[T any] struct {
	wrapped          *common.EntityID[T]
	createIntScanner func(*int64) sql.Scanner
}

func (w *entityIDScanner[T]) Scan(src any) error {
	var target int64
	if err := w.createIntScanner(&target).Scan(src); err != nil {
		return err
	}

	*w.wrapped = (common.EntityID[T])(target)
	return nil
}

func EntityIDValuer[T any](wrapped common.EntityID[T]) *entityIDValuer[T] {
	return &entityIDValuer[T]{
		wrapped: wrapped,
	}
}

type entityIDValuer[T any] struct {
	wrapped common.EntityID[T]
}

func (w *entityIDValuer[T]) Value() (driver.Value, error) {
	return int64(w.wrapped), nil
}
