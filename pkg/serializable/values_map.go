package serializable

import (
	"iter"
	"maps"
	"slices"

	orderedmap "github.com/wk8/go-ordered-map/v2"
)

type ObjectProperty struct {
	Key   string
	Value Value
}

// orderedMap is a VMap that keeps its keys in the order they were added, so
// encoding the same map twice writes the same bytes.
type orderedMap struct {
	pairs *orderedmap.OrderedMap[string, Value]
}

var _ VMap = orderedMap{}

func newOrderedMap(capacity int) orderedMap {
	return orderedMap{pairs: orderedmap.New[string, Value](capacity)}
}

func (m orderedMap) Get(key string) (Value, bool) {
	if m.pairs == nil {
		return nil, false
	}
	return m.pairs.Get(key)
}

// set replaces the value of a key in place, or adds the key at the end.
func (m orderedMap) set(key string, value Value) {
	m.pairs.Set(key, value)
}

func (m orderedMap) Items() iter.Seq2[string, Value] {
	return func(yield func(string, Value) bool) {
		if m.pairs == nil {
			return
		}
		for pair := m.pairs.Oldest(); pair != nil; pair = pair.Next() {
			if !yield(pair.Key, pair.Value) {
				return
			}
		}
	}
}

func (m orderedMap) Encode(enc Encoder) {
	enc.Map(m)
}

// MarshalJSON lets encoding/json write the map, for callers that marshal a
// value directly instead of calling AppendRawJSON.
func (m orderedMap) MarshalJSON() ([]byte, error) {
	return AppendRawJSON(nil, m)
}

// AsVMap returns a VMap over a Go map. A Go map has no order, so the keys are
// sorted.
func AsVMap(m map[string]Value) VMap {
	om := newOrderedMap(len(m))
	for _, key := range slices.Sorted(maps.Keys(m)) {
		om.set(key, m[key])
	}
	return om
}

func NewMap(values ...ObjectProperty) VMap {
	m := newOrderedMap(len(values))
	for _, item := range values {
		if _, ok := m.Get(item.Key); ok {
			panic("duplicate key " + item.Key)
		}
		m.set(item.Key, item.Value)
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
