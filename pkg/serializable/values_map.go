package serializable

import (
	"iter"
)

type settableMap interface {
	VMap
	set(key string, value Value)
}

type simpleMap map[string]Value

var _ VMap = simpleMap(nil)

func (m simpleMap) Get(key string) (Value, bool) {
	v, ok := m[key]
	return v, ok
}

func (m simpleMap) set(key string, value Value) {
	m[key] = value
}

func (m simpleMap) Keys() iter.Seq[string] {
	return func(yield func(string) bool) {
		for key := range m {
			if !yield(key) {
				break
			}
		}
	}
}

func (m simpleMap) Items() iter.Seq2[string, Value] {
	return func(yield func(string, Value) bool) {
		for key, value := range m {
			if !yield(key, value) {
				break
			}
		}
	}
}

func (m simpleMap) Encode(enc Encoder) {
	enc.Map(m)
}

type ObjectProperty struct {
	Key   string
	Value Value
}

type orderedMap []ObjectProperty

var _ VMap = orderedMap(nil)

func (m orderedMap) Get(key string) (Value, bool) {
	for _, item := range m {
		if item.Key == key {
			return item.Value, true
		}
	}
	return nil, false
}

func (m *orderedMap) set(key string, value Value) {
	for i, item := range *m {
		if item.Key == key {
			(*m)[i].Value = value
			return
		}
	}
	*m = append(*m, ObjectProperty{Key: key, Value: value})
}

func (m *orderedMap) append(key string, value Value) {
	*m = append(*m, ObjectProperty{Key: key, Value: value})
}

func (m orderedMap) Items() iter.Seq2[string, Value] {
	return func(yield func(string, Value) bool) {
		for _, item := range m {
			if !yield(item.Key, item.Value) {
				break
			}
		}
	}
}

func (m orderedMap) Encode(enc Encoder) {
	enc.Map(m)
}

func AsVMap(m map[string]Value) VMap {
	return simpleMap(m)
}

func NewMap(values ...ObjectProperty) VMap {
	dedup := make(map[string]struct{}, len(values))

	m := make(orderedMap, len(values))
	for i, item := range values {
		if _, ok := dedup[item.Key]; ok {
			panic("duplicate key " + item.Key)
		}
		m[i] = item
		dedup[item.Key] = struct{}{}
	}
	return m
}

func GetMapValue[T any](m Value, key string) (T, bool) {
	var t T
	if m, ok := m.(VMap); ok {
		item, ok := m.Get(key)
		if !ok {
			return t, false
		}

		return as[T](item)
	}
	return t, false
}
