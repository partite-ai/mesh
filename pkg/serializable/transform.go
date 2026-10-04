package serializable

import (
	"iter"
)

type TransformEncoder struct {
	Lazy               bool
	TransformString    func(string) Value
	TransformBool      func(bool) Value
	TransformInt       func(int) Value
	TransformFloat     func(float64) Value
	TransformList      func(VList) Value
	TransformMap       func(VMap) Value
	TransformReference func(VReference) Value

	Result Value
}

var _ Encoder = (*TransformEncoder)(nil)

func (e *TransformEncoder) String(v string) {
	if e.TransformString != nil {
		e.Result = e.TransformString(v)
	} else {
		e.Result = VString(v)
	}
}

func (e *TransformEncoder) Bool(v bool) {
	if e.TransformBool != nil {
		e.Result = e.TransformBool(v)
	} else {
		e.Result = VBool(v)
	}
}

func (e *TransformEncoder) Int(v int) {
	if e.TransformInt != nil {
		e.Result = e.TransformInt(v)
	} else {
		e.Result = VInt(v)
	}
}

func (e *TransformEncoder) Float(v float64) {
	if e.TransformFloat != nil {
		e.Result = e.TransformFloat(v)
	} else {
		e.Result = VFloat(v)
	}
}

func (e *TransformEncoder) List(v VList) {
	if e.TransformList != nil {
		e.Result = e.TransformList(v)
	} else {
		tl := &TransformedList{
			Original: v,
			TransformElement: func(v Value) Value {
				if v == nil {
					return nil
				}
				elementEnc := *e
				v.Encode(&elementEnc)
				return elementEnc.Result
			},
		}

		if e.Lazy {
			e.Result = tl
		} else {
			materialized := make(simpleList[Value], 0, v.LengthHint())
			for _, item := range tl.Original.Items(nil) {
				materialized = append(materialized, tl.TransformElement(item))
			}
			e.Result = materialized
		}
	}
}

func (e *TransformEncoder) Map(v VMap) {
	if e.TransformMap != nil {
		e.Result = e.TransformMap(v)
	} else {
		tm := &TransformedMap{
			Original: v,
			TransformValue: func(key string, v Value) Value {
				if v == nil {
					return nil
				}
				elementEnc := *e
				v.Encode(&elementEnc)
				return elementEnc.Result
			},
		}

		if e.Lazy {
			e.Result = tm
		} else {
			materialized := newOrderedMap(0)
			for k, v := range tm.Items() {
				materialized.set(k, v)
			}
			e.Result = materialized
		}
	}
}

func (e *TransformEncoder) Reference(v VReference) {
	if e.TransformReference != nil {
		e.Result = e.TransformReference(v)
	} else {
		e.Result = v
	}
}

type TransformedList struct {
	Original         VList
	TransformElement func(Value) Value
}

func (l *TransformedList) Encode(enc Encoder) {
	enc.List(l)
}

func (l *TransformedList) LengthHint() int {
	return l.Original.LengthHint()
}

func (l *TransformedList) Items(err *error) iter.Seq2[int, Value] {
	return func(yield func(int, Value) bool) {
		for i, item := range l.Original.Items(err) {
			if *err != nil {
				return
			}

			if l.TransformElement != nil {
				item = l.TransformElement(item)
			}
			if !yield(i, l.TransformElement(item)) {
				return
			}
		}
	}
}

type TransformedMap struct {
	Original       VMap
	TransformValue func(string, Value) Value
}

func (m *TransformedMap) Encode(enc Encoder) {
	enc.Map(m)
}

func (m *TransformedMap) Get(key string) (Value, bool) {
	if v, ok := m.Original.Get(key); ok {
		if m.TransformValue != nil {
			v = m.TransformValue(key, v)
		}
		return v, true
	}
	return nil, false
}

func (m *TransformedMap) Items() iter.Seq2[string, Value] {
	return func(yield func(string, Value) bool) {
		for k, v := range m.Original.Items() {
			if m.TransformValue != nil {
				v = m.TransformValue(k, v)
			}
			if !yield(k, v) {
				return
			}
		}
	}
}
