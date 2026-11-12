package task

import (
	"fmt"
	"reflect"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type listValue struct {
	adapter types.Adapter
	value   serializable.VList
}

var _ ref.Val = &listValue{}
var _ traits.Adder = &listValue{}
var _ traits.Container = &listValue{}
var _ traits.Indexer = &listValue{}
var _ traits.Iterable = &listValue{}
var _ traits.Sizer = &listValue{}

func (lv *listValue) ConvertToNative(target reflect.Type) (any, error) {
	if reflect.TypeFor[serializable.VList]().AssignableTo(target) {
		return lv.value, nil
	}

	return nil, fmt.Errorf("type conversion error from list to '%v'", target)
}

func (lv *listValue) ConvertToType(target ref.Type) ref.Val {
	switch target {
	case types.ListType:
		return lv
	case types.TypeType:
		return types.ListType
	}
	return types.NewErr("unsupported type conversion from 'list' to '%v'", target)
}

// Equal compares the list's items with another list's, as CEL compares
// lists.
func (lv *listValue) Equal(other ref.Val) ref.Val {
	var err error
	var items []ref.Val
	for _, v := range lv.value.Items(&err) {
		items = append(items, lv.adapter.NativeToValue(v))
	}
	if err != nil {
		return types.NewErr("%s", err.Error())
	}
	return types.NewRefValList(lv.adapter, items).Equal(other)
}

func (lv *listValue) Type() ref.Type {
	return types.ListType
}

func (lv *listValue) Value() interface{} {
	return lv.value
}

func (lv *listValue) Add(other ref.Val) ref.Val {
	ml := types.NewMutableList(lv.adapter)
	return ml.Add(lv).(traits.Adder).Add(other)
}

func (lv *listValue) Contains(val ref.Val) ref.Val {
	var err error
	for _, v := range lv.value.Items(&err) {
		item := lv.adapter.NativeToValue(v)
		cmp := item.Equal(val)
		b, ok := cmp.(types.Bool)
		if ok && b == types.True {
			return types.True
		}
	}
	if err != nil {
		return types.NewErr("%s", err.Error())
	}

	return types.False
}

func (lv *listValue) Get(index ref.Val) ref.Val {
	i, err := types.IndexOrError(index)
	if err != nil {
		return types.ValOrErr(index, "%s", err.Error())
	}
	v, err := serializable.ListGet(lv.value, i)
	if err != nil {
		return types.NewErr("%s", err.Error())
	}
	return lv.adapter.NativeToValue(v)
}

func (lv *listValue) Iterator() traits.Iterator {
	li := &listIterator{
		Val:     lv,
		adapter: lv.adapter,
		items:   make([]serializable.Value, 0, lv.value.LengthHint()),
	}
	for _, v := range lv.value.Items(&li.err) {
		li.items = append(li.items, v)
	}
	return li
}

func (lv *listValue) Size() ref.Val {
	n, err := serializable.ListSize(lv.value)
	if err != nil {
		return types.NewErr("%s", err.Error())
	}
	return types.Int(n)
}

// listIterator iterates over the values of a list, read when the iteration
// started. CEL stops iterating without saying so, as exists() does once it has
// its answer, so a sequence pulled one value at a time would never finish.
type listIterator struct {
	ref.Val

	adapter types.Adapter
	items   []serializable.Value

	// err is the error reading the list stopped at, reported after items.
	err error
}

func (li *listIterator) HasNext() ref.Val {
	if len(li.items) > 0 {
		return types.True
	}
	if li.err != nil {
		return types.NewErr("%s", li.err.Error())
	}
	return types.False
}

func (li *listIterator) Next() ref.Val {
	n := li.HasNext()
	switch n {
	case types.True:
		v := li.items[0]
		li.items = li.items[1:]
		return li.adapter.NativeToValue(v)
	case types.False:
		return nil
	default:
		return n
	}
}
