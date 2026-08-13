package serializable

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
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

func ReadJSON(r io.Reader) (Value, error) {
	var v jsonValue
	err := json.NewDecoder(r).Decode(&v)
	if err != nil {
		return nil, err
	}
	return v.v, nil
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
		m := make(simpleMap, len(v))
		for k, item := range v {
			val, err := ReadDeserializedJSON(item)
			if err != nil {
				return nil, err
			}
			m[k] = val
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

type jsonValue struct {
	v Value
}

func (v *jsonValue) UnmarshalJSON(b []byte) error {
	if b == nil || string(b) == "null" {
		return nil
	}

	switch b[0] {
	case '"':
		var target VString
		if err := json.Unmarshal(b, &target); err != nil {
			return err
		}
		v.v = target
	case '{':
		target := make(map[string]jsonValue)
		if err := json.Unmarshal(b, &target); err != nil {
			return err
		}
		if ref, ok := target["$ref"]; ok {
			s, ok := ref.v.(VString)
			if ok {
				url, err := url.Parse(string(s))
				if err == nil {
					v.v = &simpleReference{typ: url.Scheme, id: url.Host}
					return nil
				}
			}
		}
		m := make(simpleMap, len(target))
		for k, v := range target {
			m[k] = v.v
		}
		v.v = m
	case '[':
		target := make([]jsonValue, 0)
		if err := json.Unmarshal(b, &target); err != nil {
			return err
		}
		l := make([]Value, len(target))
		for i, v := range target {
			l[i] = v.v
		}
		v.v = simpleList[Value](l)
	case 't', 'f':
		var target VBool
		if err := json.Unmarshal(b, &target); err != nil {
			return err
		}
		v.v = target
	default:
		var target VFloat
		if err := json.Unmarshal(b, &target); err != nil {
			return err
		}
		v.v = target
	}
	return nil
}

type orderedJsonValue struct {
	v Value
}

func readValue(d *json.Decoder) (Value, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}

	switch t := t.(type) {
	case json.Delim:
		switch t {
		case '{':
			return readObject(d)
		case '[':
			return readArray(d)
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

func readObject(d *json.Decoder) (Value, error) {
	var m orderedMap
	for {
		t, err := d.Token()
		if err != nil {
			return nil, err
		}
		if t == json.Delim('}') {
			return m, nil
		}
		k, ok := t.(string)
		if !ok {
			return nil, errors.New("expected key in object")
		}
		mapVal, err := readValue(d)
		if err != nil {
			return nil, err
		}
		m.append(k, mapVal)
	}
}

func readArray(d *json.Decoder) (Value, error) {
	var l simpleList[Value]
	for d.More() {
		itemVal, err := readValue(d)
		if err != nil {
			return nil, err
		}
		l = append(l, itemVal)
	}
	// Consume the closing ']'
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	if t != json.Delim(']') {
		return nil, errors.New("expected closing ']' for array")
	}
	return l, nil
}

func (v *orderedJsonValue) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	val, err := readValue(d)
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
