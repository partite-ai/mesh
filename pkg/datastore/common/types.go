package common

import (
	"iter"

	"github.com/partite-ai/optional"
)

type Order int

const (
	OrderAsc Order = iota
	OrderDesc
)

func (o Order) SQLText(mode string) string {
	switch mode {
	case "compare":
		switch o {
		case OrderDesc:
			return "<"
		default:
			return ">"
		}
	default:
		switch o {
		case OrderDesc:
			return "DESC"
		default:
			return "ASC"
		}
	}
}

type SQLTexter interface {
	SQLText(mode string) string
}

type PagedRow[T, C any] struct {
	Row    T    `modelg:"flatten"`
	Cursor C    `db:"__cursor"`
	IsLast bool `db:"__last"`
}

type PagedRowSet[T, C any] []*PagedRow[T, C]

func (p PagedRowSet[T, C]) StartCursor() (C, bool) {
	if len(p) == 0 {
		var empty C
		return empty, false
	}
	return p[0].Cursor, true
}

func (p PagedRowSet[T, C]) EndCursor() (C, bool) {
	if len(p) == 0 {
		var empty C
		return empty, false
	}
	return p[len(p)-1].Cursor, true
}

func (p PagedRowSet[T, C]) IsLast() bool {
	if len(p) == 0 {
		return true
	}
	return p[len(p)-1].IsLast
}

func (p PagedRowSet[T, C]) Rows() iter.Seq[*T] {
	return func(yield func(*T) bool) {
		for _, row := range p {
			if !yield(&row.Row) {
				return
			}
		}
	}
}

type PageParameters[T any] struct {
	Cursor optional.Optional[T]
	Limit  optional.Optional[int]
}

type OrderByDefaultPageParameters[T any] struct {
	Cursor optional.Optional[T]
	Limit  optional.Optional[int]
	Order  Order
}

type OrderByPageParameters[T any, O SQLTexter] struct {
	Cursor  optional.Optional[T]
	Limit   optional.Optional[int]
	Order   Order
	OrderBy optional.Optional[O]
}

type OrderByPageSearchParameters[T any, O SQLTexter] struct {
	Cursor  optional.Optional[T]
	Limit   optional.Optional[int]
	Order   Order
	OrderBy optional.Optional[O]
	Query   optional.Optional[string]
}

type Tag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
