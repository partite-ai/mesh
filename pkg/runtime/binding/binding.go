package binding

import (
	"reflect"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/interpreter"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type Binding[T any] interface {
	Eval(vars VariableProvider) (T, error)
}

type VariableProvider interface {
	Variable(name string) (any, bool)
}

type ConstBinding[T any] struct {
	val T
}

func Const[T any](v T) Binding[T] {
	return ConstBinding[T]{val: v}
}

func (b ConstBinding[T]) Eval(vars VariableProvider) (T, error) {
	return b.val, nil
}

type CELBinding[T any] struct {
	prg cel.Program
}

func NewCELBinding[T any](expr string, schema *serializable.TMap) (Binding[T], error) {
	env, err := NewCELEnv(schema)
	if err != nil {
		return nil, err
	}
	ast, issues := env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, issues.Err()
	}

	prg, err := env.Program(ast)
	if err != nil {
		return nil, err
	}

	return &CELBinding[T]{prg: prg}, nil
}

// NewCELEnv returns a CEL environment with a variable for each property of
// schema, of the property's type. A property with no type is dyn. Values of the
// variables are serializable values.
func NewCELEnv(schema *serializable.TMap, opts ...cel.EnvOption) (*cel.Env, error) {
	provider, err := newTypeProvider(schema)
	if err != nil {
		return nil, err
	}
	envOpts := []cel.EnvOption{
		cel.CustomTypeProvider(provider),
		cel.CustomTypeAdapter(typeAdapter{}),
	}
	for _, prop := range schema.Properties {
		envOpts = append(envOpts, cel.Variable(prop.Name, celTypeFromSchemaType(prop.Type, "T_"+prop.Name)))
	}
	return cel.NewEnv(append(envOpts, opts...)...)
}

func (b *CELBinding[T]) Eval(vars VariableProvider) (T, error) {
	var empty T

	out, _, err := b.prg.Eval(providerActivation{p: vars})
	if err != nil {
		return empty, err
	}
	v, err := out.ConvertToNative(reflect.TypeFor[T]())
	if err != nil {
		return empty, err
	}
	return v.(T), err
}

type providerActivation struct {
	p VariableProvider
}

func (a providerActivation) ResolveName(name string) (any, bool) {
	return a.p.Variable(name)
}

func (a providerActivation) Parent() interpreter.Activation {
	return nil
}
