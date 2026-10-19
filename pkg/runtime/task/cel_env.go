package task

import (
	"github.com/google/cel-go/cel"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// newCELEnv returns a CEL environment with a variable for each property of
// schema, of the property's type. A property with no type is dyn. Values of the
// variables are serializable values.
func newCELEnv(schema *serializable.TMap, opts ...cel.EnvOption) (*cel.Env, error) {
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
