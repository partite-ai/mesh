package boundary

import (
	"encoding/json"
	"reflect"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
)

// JSONObject is a JSON object that rules read, such as a token's claims or a
// tool call's arguments. Its values can be any JSON, which a field of a CEL
// native type can't hold, so it is a CEL value of its own: a map from string
// to dyn. Reading a key that isn't there is an error.
type JSONObject struct {
	values map[string]any
}

var (
	_ ref.Val       = JSONObject{}
	_ traits.Mapper = JSONObject{}
)

// NewJSONObject returns values as a JSONObject. A nil map reads as empty.
func NewJSONObject(values map[string]any) JSONObject {
	if values == nil {
		values = map[string]any{}
	}
	return JSONObject{values: values}
}

func (o JSONObject) mapper() traits.Mapper {
	if o.values == nil {
		return types.NewDynamicMap(types.DefaultTypeAdapter, map[string]any{})
	}
	return types.NewDynamicMap(types.DefaultTypeAdapter, o.values)
}

func (o JSONObject) MarshalJSON() ([]byte, error) {
	if o.values == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(o.values)
}

func (o JSONObject) Contains(key ref.Val) ref.Val     { return o.mapper().Contains(key) }
func (o JSONObject) Get(key ref.Val) ref.Val          { return o.mapper().Get(key) }
func (o JSONObject) Find(key ref.Val) (ref.Val, bool) { return o.mapper().Find(key) }
func (o JSONObject) Iterator() traits.Iterator        { return o.mapper().Iterator() }
func (o JSONObject) Size() ref.Val                    { return o.mapper().Size() }
func (o JSONObject) Equal(other ref.Val) ref.Val      { return o.mapper().Equal(other) }
func (o JSONObject) Type() ref.Type                   { return cel.MapType(cel.StringType, cel.DynType) }
func (o JSONObject) Value() any                       { return o.values }
func (o JSONObject) ConvertToType(t ref.Type) ref.Val { return o.mapper().ConvertToType(t) }
func (o JSONObject) ConvertToNative(t reflect.Type) (any, error) {
	return o.mapper().ConvertToNative(t)
}
