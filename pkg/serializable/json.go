package serializable

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"strings"
)

func WriteJSON(w io.Writer, v Value) error {
	e := &jsonStreamEncoder{w: w}
	if v == nil {
		_, e.err = w.Write([]byte("null"))
		return e.err
	}
	v.Encode(e)
	return e.err
}

func AppendJSON(b []byte, v Value) ([]byte, error) {
	buf := bytes.NewBuffer(b)
	e := &jsonStreamEncoder{w: buf}
	if v == nil {
		buf.WriteString("null")
	} else {
		v.Encode(e)
	}
	return buf.Bytes(), e.err
}

func ToDeserializedJSON(v Value) (any, error) {
	var e deserializedJsonEncoder
	if v == nil {
		return nil, nil
	}
	v.Encode(&e)
	if e.err != nil {
		return nil, fmt.Errorf("failed to encode value to JSON: %w", e.err)
	}
	return e.v, nil
}

// ReadJSON reads one JSON value. Objects keep their keys in the order they were
// written. Numbers are read as VFloat, and an object holding a "$ref" URL is
// read as a reference.
func ReadJSON(r io.Reader) (Value, error) {
	reader := jsonReader{d: json.NewDecoder(r), readReferences: true}
	return reader.value()
}

func ReadDeserializedJSON(v any) (Value, error) {
	switch v := v.(type) {
	case nil:
		return nil, nil
	case int:
		return VInt(v), nil
	case int8:
		return VInt(int(v)), nil
	case int16:
		return VInt(int(v)), nil
	case int32:
		return VInt(int(v)), nil
	case int64:
		return VInt(int(v)), nil
	case string:
		return VString(v), nil
	case bool:
		return VBool(v), nil
	case float64:
		return VFloat(v), nil
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return nil, err
		}
		return VFloat(f), nil
	case []any:
		list := make([]Value, len(v))
		for i, item := range v {
			val, err := ReadDeserializedJSON(item)
			if err != nil {
				return nil, err
			}
			list[i] = val
		}
		return simpleList[Value](list), nil
	case map[string]any:
		// A Go map has no order, so the keys are sorted.
		m := newOrderedMap(len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			val, err := ReadDeserializedJSON(v[k])
			if err != nil {
				return nil, err
			}
			m.set(k, val)
		}
		return m, nil
	case json.RawMessage:
		return ReadJSON(bytes.NewReader(v))
	case JsonMarshaller:
		return v.Value, nil
	default:
		return nil, fmt.Errorf("unexpected type %T in JSON deserialization", v)
	}
}

type jsonStreamEncoder struct {
	w   io.Writer
	err error
}

func (e *jsonStreamEncoder) String(v string) {
	if e.err != nil {
		return
	}
	b, _ := json.Marshal(v)
	_, e.err = e.w.Write(b)
}

func (e *jsonStreamEncoder) Bool(v bool) {
	if e.err != nil {
		return
	}
	b, _ := json.Marshal(v)
	_, e.err = e.w.Write(b)
}

func (e *jsonStreamEncoder) Int(v int) {
	if e.err != nil {
		return
	}
	b, _ := json.Marshal(v)
	_, e.err = e.w.Write(b)
}

func (e *jsonStreamEncoder) Float(v float64) {
	if e.err != nil {
		return
	}
	b, _ := json.Marshal(v)
	_, e.err = e.w.Write(b)
}

func (e *jsonStreamEncoder) List(v VList) {
	if e.err != nil {
		return
	}
	_, e.err = e.w.Write([]byte{'['})
	if e.err != nil {
		return
	}

	for i, item := range v.Items(&e.err) {
		if e.err != nil {
			return
		}
		if i > 0 {
			_, e.err = e.w.Write([]byte{','})
			if e.err != nil {
				return
			}
		}
		if item == nil {
			_, e.err = e.w.Write([]byte("null"))
			if e.err != nil {
				return
			}
			continue
		}
		item.Encode(e)
	}

	if e.err != nil {
		return
	}

	_, e.err = e.w.Write([]byte{']'})
}

func (e *jsonStreamEncoder) Map(v VMap) {
	if e.err != nil {
		return
	}
	_, e.err = e.w.Write([]byte{'{'})
	if e.err != nil {
		return
	}

	first := true
	for k, v := range v.Items() {
		if !first {
			_, e.err = e.w.Write([]byte{','})
			if e.err != nil {
				return
			}
		}
		first = false

		b, _ := json.Marshal(k)
		_, e.err = e.w.Write(b)
		if e.err != nil {
			return
		}

		_, e.err = e.w.Write([]byte{':'})
		if e.err != nil {
			return
		}

		if v == nil {
			_, e.err = e.w.Write([]byte("null"))
			if e.err != nil {
				return
			}
			continue
		}

		v.Encode(e)
	}

	if e.err != nil {
		return
	}

	_, e.err = e.w.Write([]byte{'}'})
}

func (e *jsonStreamEncoder) Reference(ref VReference) {
	if e.err != nil {
		return
	}

	refURI := &url.URL{
		Scheme: ref.Type(),
		Path:   ref.ID(),
	}

	_, e.err = e.w.Write([]byte("{\"$ref\":"))
	if e.err != nil {
		return
	}
	e.String(refURI.String())
	_, e.err = e.w.Write([]byte("}"))
}

// jsonReader reads JSON token by token, so objects keep the order of their
// keys.
type jsonReader struct {
	d *json.Decoder

	// readReferences reads an object holding a "$ref" URL as a reference.
	// A JSON schema uses "$ref" for its own meaning, so it is read without.
	readReferences bool
}

func (r jsonReader) value() (Value, error) {
	t, err := r.d.Token()
	if err != nil {
		return nil, err
	}

	switch t := t.(type) {
	case json.Delim:
		switch t {
		case '{':
			return r.object()
		case '[':
			return r.array()
		default:
			return nil, errors.New("unexpected delimiter")
		}
	case string:
		return VString(t), nil
	case bool:
		return VBool(t), nil
	case float64:
		return VFloat(t), nil
	case json.Number:
		if strings.Contains(t.String(), ".") {
			f, err := t.Float64()
			if err != nil {
				return nil, err
			}
			return VFloat(f), nil
		}
		i, err := t.Int64()
		if err != nil {
			return nil, err
		}
		return VInt(i), nil
	case nil:
		return nil, nil
	default:
		return nil, errors.New("unexpected token type")
	}
}

func (r jsonReader) object() (Value, error) {
	m := newOrderedMap(0)
	for {
		t, err := r.d.Token()
		if err != nil {
			return nil, err
		}
		if t == json.Delim('}') {
			break
		}
		k, ok := t.(string)
		if !ok {
			return nil, errors.New("expected key in object")
		}
		mapVal, err := r.value()
		if err != nil {
			return nil, err
		}
		m.set(k, mapVal)
	}

	if r.readReferences {
		if ref, ok := m.Get("$ref"); ok {
			if s, ok := ref.(VString); ok {
				if refURL, err := url.Parse(string(s)); err == nil {
					return &simpleReference{typ: refURL.Scheme, id: refURL.Host}, nil
				}
			}
		}
	}
	return m, nil
}

func (r jsonReader) array() (Value, error) {
	l := simpleList[Value]{}
	for r.d.More() {
		itemVal, err := r.value()
		if err != nil {
			return nil, err
		}
		l = append(l, itemVal)
	}
	// Consume the closing ']'
	t, err := r.d.Token()
	if err != nil {
		return nil, err
	}
	if t != json.Delim(']') {
		return nil, errors.New("expected closing ']' for array")
	}
	return l, nil
}

type orderedJsonValue struct {
	v Value
}

func (v *orderedJsonValue) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	val, err := jsonReader{d: d}.value()
	if err != nil {
		return err
	}
	v.v = val
	return nil
}

type deserializedJsonEncoder struct {
	v   any
	err error
}

func (e *deserializedJsonEncoder) String(v string) {
	if e.err != nil {
		return
	}
	e.v = v
}

func (e *deserializedJsonEncoder) Bool(v bool) {
	if e.err != nil {
		return
	}
	e.v = v
}

func (e *deserializedJsonEncoder) Int(v int) {
	if e.err != nil {
		return
	}
	e.v = float64(v)
}

func (e *deserializedJsonEncoder) Float(v float64) {
	if e.err != nil {
		return
	}
	e.v = v
}

func (e *deserializedJsonEncoder) List(v VList) {
	if e.err != nil {
		return
	}

	lst := make([]any, 0, v.LengthHint())
	for _, item := range v.Items(&e.err) {
		if e.err != nil {
			return
		}
		if item == nil {
			lst = append(lst, nil)
			continue
		}
		var itemE deserializedJsonEncoder
		item.Encode(&itemE)
		if itemE.err != nil {
			e.err = itemE.err
			return
		}
		lst = append(lst, itemE.v)
	}

	if e.err != nil {
		return
	}

	e.v = lst
}

func (e *deserializedJsonEncoder) Map(v VMap) {
	if e.err != nil {
		return
	}

	m := make(map[string]any)
	for k, v := range v.Items() {
		if v == nil {
			m[k] = nil
			continue
		}

		var itemE deserializedJsonEncoder
		v.Encode(&itemE)
		if itemE.err != nil {
			e.err = itemE.err
			return
		}
		m[k] = itemE.v
	}

	if e.err != nil {
		return
	}

	e.v = m
}

func (e *deserializedJsonEncoder) Reference(ref VReference) {
	if e.err != nil {
		return
	}

	refURI := &url.URL{
		Scheme: ref.Type(),
		Path:   ref.ID(),
	}

	e.v = map[string]any{
		"$ref": refURI.String(),
	}
}

type JsonMarshaller struct {
	Value
}

func (j JsonMarshaller) MarshalJSON() ([]byte, error) {
	if j.Value == nil {
		return []byte("null"), nil
	}
	return AppendJSON(nil, j.Value)
}
