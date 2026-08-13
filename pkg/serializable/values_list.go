package serializable

import (
	"fmt"
	"iter"
)

type simpleList[T Value] []T

var _ VList = simpleList[Value](nil)

func (l simpleList[T]) LengthHint() int {
	return len(l)
}

func (l simpleList[T]) Items(err *error) iter.Seq2[int, Value] {
	return func(yield func(int, Value) bool) {
		for i, item := range l {
			if !yield(i, item) {
				break
			}
		}
	}
}

func (l simpleList[T]) Encode(enc Encoder) {
	enc.List(l)
}

func (l simpleList[T]) Size() int {
	return len(l)
}

func (l simpleList[T]) Get(idx int) Value {
	return l[idx]
}

func NewList[T Value](values ...T) VList {
	return simpleList[T](values)
}

func ListGet(l VList, idx int) (Value, error) {
	if il, ok := l.(IndexableList); ok {
		return il.Get(idx), nil
	}

	var err error
	for i, item := range l.Items(&err) {
		if i == idx {
			return item, nil
		}
	}

	if err != nil {
		return nil, err
	}

	return nil, fmt.Errorf("index out of bounds: %d", idx)
}

func ListSize(l VList) (int, error) {
	if il, ok := l.(IndexableList); ok {
		return il.Size(), nil
	}

	var err error
	count := 0
	for range l.Items(&err) {
		count++
	}
	return count, err
}
