package serializable

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// JSON is written and read in one of two forms.
//
// The raw form is plain JSON, for clients, models and tools. A reference is
// written as {"$ref":"<type>://<id>"}, and reading makes no reference: every
// object is a map with all its keys. Only a schema makes a reference of what
// was read, where it says one can be.
//
// The value form keeps a value exactly, for mesh to read back what it wrote,
// as storage does. A reference is written as
// {"$partite":{"type":"reference","value":"<type>://<id>"}}, and a map with a
// "$partite" key of its own is written as
// {"$partite":{"type":"raw","value":<the map>}}, so that reading tells the
// two apart. The keys of the wrapped map are its own, and its values are in
// the value form.

// partiteKey is the key of an object the value form wrote in place of a
// reference or of a map that has the key itself.
const partiteKey = "$partite"

func WriteRawJSON(w io.Writer, v Value) error {
	return writeJSON(w, v, false)
}

func WriteValueJSON(w io.Writer, v Value) error {
	return writeJSON(w, v, true)
}

func writeJSON(w io.Writer, v Value, valueForm bool) error {
	e := &jsonStreamEncoder{w: w, valueForm: valueForm}
	if v == nil {
		_, e.err = w.Write([]byte("null"))
		return e.err
	}
	v.Encode(e)
	return e.err
}

func AppendRawJSON(b []byte, v Value) ([]byte, error) {
	buf := bytes.NewBuffer(b)
	err := writeJSON(buf, v, false)
	return buf.Bytes(), err
}

func AppendValueJSON(b []byte, v Value) ([]byte, error) {
	buf := bytes.NewBuffer(b)
	err := writeJSON(buf, v, true)
	return buf.Bytes(), err
}

func ToRawDeserializedJSON(v Value) (any, error) {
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

// ReadRawJSON reads one JSON value in the raw form. Objects keep their keys in
// the order they were written, and numbers are read as VFloat.
func ReadRawJSON(r io.Reader) (Value, error) {
	return jsonReader{d: json.NewDecoder(r)}.value()
}

// ReadValueJSON reads one JSON value in the value form, as WriteValueJSON and
// AppendValueJSON write it.
func ReadValueJSON(r io.Reader) (Value, error) {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	return jsonReader{d: d, valueForm: true}.value()
}

// ReadRawDeserializedJSON reads a value that encoding/json decoded, in the raw
// form.
func ReadRawDeserializedJSON(v any) (Value, error) {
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
			val, err := ReadRawDeserializedJSON(item)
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
			val, err := ReadRawDeserializedJSON(v[k])
			if err != nil {
				return nil, err
			}
			m.set(k, val)
		}
		return m, nil
	case json.RawMessage:
		return ReadRawJSON(bytes.NewReader(v))
	case JsonMarshaller:
		return v.Value, nil
	default:
		return nil, fmt.Errorf("unexpected type %T in JSON deserialization", v)
	}
}

type jsonStreamEncoder struct {
	w   io.Writer
	err error

	// valueForm writes the value form rather than the raw form.
	valueForm bool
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
	if _, escaped := v.Get(partiteKey); escaped && e.valueForm {
		_, e.err = e.w.Write([]byte(`{"` + partiteKey + `":{"type":"raw","value":`))
		e.mapKeys(v)
		if e.err == nil {
			_, e.err = e.w.Write([]byte("}}"))
		}
		return
	}
	e.mapKeys(v)
}

// mapKeys writes a map as the object of its keys.
func (e *jsonStreamEncoder) mapKeys(v VMap) {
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

	if e.valueForm {
		_, e.err = e.w.Write([]byte(`{"` + partiteKey + `":{"type":"reference","value":`))
	} else {
		_, e.err = e.w.Write([]byte(`{"$ref":`))
	}
	if e.err != nil {
		return
	}
	e.String(ref.Type() + "://" + ref.ID())
	if e.err != nil {
		return
	}
	if e.valueForm {
		_, e.err = e.w.Write([]byte("}}"))
	} else {
		_, e.err = e.w.Write([]byte("}"))
	}
}

// parseReference reads a reference from its "<type>://<id>" form. The form is
// not checked: text with no "://" is an ID with no type.
func parseReference(text string) VReference {
	typ, id, found := strings.Cut(text, "://")
	if !found {
		return &simpleReference{id: text}
	}
	return &simpleReference{typ: typ, id: id}
}

// jsonReader reads JSON token by token, so objects keep the order of their
// keys.
type jsonReader struct {
	d *json.Decoder

	// valueForm reads the value form rather than the raw form.
	valueForm bool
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
			return r.object(r.valueForm)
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

// object reads the keys of an object whose '{' was read. With partiteKeys,
// an object with a "$partite" key is read as what the value form wrote it in
// place of.
func (r jsonReader) object(partiteKeys bool) (Value, error) {
	m := newOrderedMap(0)
	keys := 0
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
		if partiteKeys && k == partiteKey {
			if keys > 0 {
				return nil, fmt.Errorf("an object has a %s key and others", partiteKey)
			}
			return r.partite()
		}
		keys++
		mapVal, err := r.value()
		if err != nil {
			return nil, err
		}
		m.set(k, mapVal)
	}
	return m, nil
}

// partite reads the value of a "$partite" key, which must be the only key of
// its object, and returns what it stands for.
func (r jsonReader) partite() (Value, error) {
	var stored struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	}
	if err := r.d.Decode(&stored); err != nil {
		return nil, fmt.Errorf("read a %s object: %w", partiteKey, err)
	}

	var v Value
	switch stored.Type {
	case "reference":
		var text string
		if err := json.Unmarshal(stored.Value, &text); err != nil {
			return nil, fmt.Errorf("read a %s reference: %w", partiteKey, err)
		}
		v = parseReference(text)
	case "raw":
		d := json.NewDecoder(bytes.NewReader(stored.Value))
		d.DisallowUnknownFields()
		raw := jsonReader{d: d, valueForm: true}
		t, err := raw.d.Token()
		if err != nil {
			return nil, fmt.Errorf("read a %s map: %w", partiteKey, err)
		}
		if t != json.Delim('{') {
			return nil, fmt.Errorf("a %s map is not an object", partiteKey)
		}
		// The keys are the map's own. Its values are in the value form.
		if v, err = raw.object(false); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("a %s object of unknown type %q", partiteKey, stored.Type)
	}

	t, err := r.d.Token()
	if err != nil {
		return nil, err
	}
	if t != json.Delim('}') {
		return nil, fmt.Errorf("an object has a %s key and others", partiteKey)
	}
	return v, nil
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

	e.v = map[string]any{
		"$ref": ref.Type() + "://" + ref.ID(),
	}
}

type JsonMarshaller struct {
	Value
}

func (j JsonMarshaller) MarshalJSON() ([]byte, error) {
	if j.Value == nil {
		return []byte("null"), nil
	}
	return AppendRawJSON(nil, j.Value)
}
