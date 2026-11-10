// Package preparedoperation is a gqlgen plugin for fields marked
// @preparedOperation. For each one a resolver package implements, it generates
// what makes the field's prepare method typed: the interface the field's
// resolver has to implement, the Resolver's PrepareOperation that the
// directive runs it through, and the getter the resolver reads its result
// with.
package preparedoperation

import (
	_ "embed"
	"fmt"
	"path/filepath"

	"github.com/99designs/gqlgen/codegen"
	"github.com/99designs/gqlgen/codegen/templates"
	"github.com/99designs/gqlgen/plugin"
)

// Directive is the name of the directive that marks a prepared operation.
const Directive = "preparedOperation"

// runtimePackage holds the code prepared operations run with.
const runtimePackage = "github.com/partite-ai/mesh/pkg/graph"

//go:embed prepared_operations.gotpl
var preparedOperationsTemplate string

// Plugin writes prepared_operations.gen.go in the resolver package.
type Plugin struct {
	// Implements reports whether the resolver package implements field, rather
	// than handing it to another package's resolver, which prepares it too.
	// Nil means it implements every field.
	Implements func(data *codegen.Data, field *codegen.Field) bool
}

var _ plugin.CodeGenerator = Plugin{}

func (Plugin) Name() string {
	return "preparedoperation"
}

// object is a root type with the prepared operations among its fields.
type object struct {
	Name   string
	Fields []*codegen.Field
}

type renderData struct {
	// Runtime is how the generated code names runtimePackage: empty inside
	// it, and meshgraph elsewhere.
	Runtime      string
	ResolverType string
	Objects      []object
}

func (p Plugin) GenerateCode(data *codegen.Data) error {
	var objects []object
	seen := map[string]string{}
	for _, o := range data.Objects {
		var fields []*codegen.Field
		for _, f := range o.Fields {
			if f.FieldDefinition.Directives.ForName(Directive) == nil {
				continue
			}
			if p.Implements != nil && !p.Implements(data, f) {
				continue
			}
			if !o.Root {
				return fmt.Errorf("%s.%s: only a field of Query or Mutation can be a prepared operation", o.Name, f.Name)
			}
			// The generated names are the field's, so two roots can't both
			// have a prepared operation of one name.
			if other, ok := seen[f.Name]; ok {
				return fmt.Errorf("%s.%s and %s.%s are both prepared operations of one name", o.Name, f.Name, other, f.Name)
			}
			seen[f.Name] = o.Name
			fields = append(fields, f)
		}
		if len(fields) > 0 {
			objects = append(objects, object{Name: o.Name, Fields: fields})
		}
	}

	render := renderData{ResolverType: data.Config.Resolver.Type, Objects: objects}
	if data.Config.Resolver.ImportPath() != runtimePackage {
		render.Runtime = "meshgraph."
	}
	return templates.Render(templates.Options{
		PackageName:     data.Config.Resolver.Package,
		Filename:        filepath.Join(data.Config.Resolver.Dir(), "prepared_operations.gen.go"),
		Template:        preparedOperationsTemplate,
		Data:            render,
		Packages:        data.Config.Packages,
		GeneratedHeader: true,
	})
}
