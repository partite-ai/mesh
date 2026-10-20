package boundary

import (
	"maps"
	"reflect"
	"slices"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"

	"github.com/partite-ai/mesh/pkg/datastore/common"
)

// Tags are tags as rules see them, a map from a name to the values held under
// it. A name can hold more than one value, so a rule asks
// "support" in mesh.tags["team"] rather than comparing one value. A name that
// no tag holds reads as an empty list rather than failing, so that rule is
// false for a mesh with no team tag. has(mesh.tags.team) and
// "team" in mesh.tags tell whether a name is set.
//
// Tags are not a traits.Mapper: CEL reads a mapper's keys and tests their
// presence with the same Find, so a missing name couldn't both read as empty
// and test as unset. An indexer that is a field tester is read with Get and
// tested with IsSet.
type Tags map[string][]string

var (
	_ traits.Indexer     = Tags(nil)
	_ traits.FieldTester = Tags(nil)
	_ traits.Container   = Tags(nil)
	_ traits.Iterable    = Tags(nil)
	_ traits.Sizer       = Tags(nil)
)

// TagMap returns tags as rules see them, with each name's values in the order
// given.
func TagMap(tags []*common.Tag) Tags {
	m := make(Tags, len(tags))
	for _, tag := range tags {
		if tag != nil {
			m[tag.Name] = append(m[tag.Name], tag.Value)
		}
	}
	return m
}

// List returns the tags as a list, by name, with each name's values in their
// order.
func (t Tags) List() []*common.Tag {
	list := make([]*common.Tag, 0, len(t))
	for _, name := range slices.Sorted(maps.Keys(t)) {
		for _, value := range t[name] {
			list = append(list, &common.Tag{Name: name, Value: value})
		}
	}
	return list
}

func (t Tags) mapper() traits.Mapper {
	return types.DefaultTypeAdapter.NativeToValue(map[string][]string(t)).(traits.Mapper)
}

// Get reads the values of a name, an empty list when no tag holds it.
func (t Tags) Get(key ref.Val) ref.Val {
	name, ok := key.(types.String)
	if !ok {
		return types.MaybeNoSuchOverloadErr(key)
	}
	values := t[string(name)]
	if values == nil {
		values = []string{}
	}
	return types.DefaultTypeAdapter.NativeToValue(values)
}

// IsSet tells whether a tag holds the name.
func (t Tags) IsSet(key ref.Val) ref.Val {
	name, ok := key.(types.String)
	if !ok {
		return types.MaybeNoSuchOverloadErr(key)
	}
	_, set := t[string(name)]
	return types.Bool(set)
}

func (t Tags) Contains(key ref.Val) ref.Val { return t.mapper().Contains(key) }
func (t Tags) Iterator() traits.Iterator    { return t.mapper().Iterator() }
func (t Tags) Size() ref.Val                { return t.mapper().Size() }
func (t Tags) Equal(other ref.Val) ref.Val  { return t.mapper().Equal(other) }
func (t Tags) Type() ref.Type               { return types.MapType }
func (t Tags) Value() any                   { return map[string][]string(t) }

func (t Tags) ConvertToNative(typeDesc reflect.Type) (any, error) {
	return t.mapper().ConvertToNative(typeDesc)
}

func (t Tags) ConvertToType(typeValue ref.Type) ref.Val {
	return t.mapper().ConvertToType(typeValue)
}
