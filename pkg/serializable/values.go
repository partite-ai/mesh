package serializable

import (
	"iter"
)

type Value interface {
	Encode(enc Encoder)
}

type NumericValue interface {
	Value
	VInt | VFloat
}

type VString string

func (v VString) Encode(enc Encoder) {
	enc.String(string(v))
}

type VInt int

func (v VInt) Encode(enc Encoder) {
	enc.Int(int(v))
}

type VFloat float64

func (v VFloat) Encode(enc Encoder) {
	enc.Float(float64(v))
}

type VBool bool

func (v VBool) Encode(enc Encoder) {
	enc.Bool(bool(v))
}

type VMap interface {
	Value
	Get(key string) (Value, bool)
	Items() iter.Seq2[string, Value]
}

type VList interface {
	Value
	LengthHint() int
	Items(err *error) iter.Seq2[int, Value]
}

type IndexableList interface {
	VList
	Size() int
	Get(idx int) Value
}

type VReference interface {
	Value
	Type() string
	ID() string
}

type simpleReference struct {
	typ string
	id  string
}

func (r *simpleReference) Type() string {
	return r.typ
}

func (r *simpleReference) ID() string {
	return r.id
}

func (r *simpleReference) Encode(enc Encoder) {
	enc.Reference(r)
}

func NewReference[T ~string](typ string, id T) VReference {
	return &simpleReference{typ, string(id)}
}
