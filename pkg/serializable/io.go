package serializable

type Encoder interface {
	String(v string)
	Bool(v bool)
	Int(v int)
	Float(v float64)
	List(v VList)
	Map(v VMap)
	Reference(v VReference)
}
