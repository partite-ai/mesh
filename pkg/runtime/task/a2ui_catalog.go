package task

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/partite-ai/mesh/pkg/jsonschemacheck"
)

// a2uiBasicCatalogJSON is the A2UI v0.9 basic catalog,
// https://a2ui.org/specification/v0_9/catalogs/basic/catalog.json, linked:
// the $defs of https://a2ui.org/specification/v0_9/common_types.json are
// merged into its $defs, and its refs point at them.
//
//go:embed a2ui_basic_catalog.json
var a2uiBasicCatalogJSON []byte

// a2uiBasicCatalog is the parsed basic catalog.
var a2uiBasicCatalog = sync.OnceValues(func() (*a2uiCatalog, error) {
	return parseA2UICatalog(a2uiBasicCatalogJSON)
})

// a2uiCatalog is an A2UI catalog definition: a JSON Schema for each component
// a surface can have.
type a2uiCatalog struct {
	// document is the catalog definition as decoded JSON. Its refs point into
	// it.
	document map[string]any
	// components are the schemas of the catalog's components, by name.
	components map[string]*jsonschema.Resolved
}

// catalog returns the form's catalog, or the basic catalog when it has none.
func (f *A2UIForm) catalog() (*a2uiCatalog, error) {
	if len(f.Catalog) == 0 {
		return a2uiBasicCatalog()
	}
	c, err := parseA2UICatalog(f.Catalog)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	return c, nil
}

// parseA2UICatalog reads a catalog definition. The catalog must stand alone:
// each of its refs points into it.
func parseA2UICatalog(raw []byte) (*a2uiCatalog, error) {
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("not an A2UI catalog: %w", err)
	}
	if err := checkLocalRefs(document); err != nil {
		return nil, err
	}
	components, ok := document["components"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("no components")
	}

	// jsonschema-go follows a ref only through schema keywords, so the
	// components and functions move into $defs, and the refs to them follow.
	defs := map[string]any{}
	if d, ok := document["$defs"].(map[string]any); ok {
		for name, s := range d {
			defs[name] = s
		}
	}
	for _, section := range []string{"components", "functions"} {
		entries, _ := document[section].(map[string]any)
		for name, s := range entries {
			key := section + ":" + name
			if _, ok := defs[key]; ok {
				return nil, fmt.Errorf("$defs has %q, which mesh uses for %s %q", key, section, name)
			}
			defs[key] = s
		}
	}
	defs = relinkRefs(defs).(map[string]any)
	whole := map[string]any{"$defs": defs}
	if s, ok := document["$schema"]; ok {
		whole["$schema"] = s
	}
	b, err := json.Marshal(whole)
	if err != nil {
		return nil, err
	}
	if err := jsonschemacheck.CheckSafeToValidate(b); err != nil {
		return nil, err
	}

	c := &a2uiCatalog{document: document, components: make(map[string]*jsonschema.Resolved, len(components))}
	for name := range components {
		root := map[string]any{"$defs": defs, "$ref": "#/$defs/" + escapePointerToken("components:"+name)}
		if s, ok := document["$schema"]; ok {
			root["$schema"] = s
		}
		b, err := json.Marshal(root)
		if err != nil {
			return nil, err
		}
		var schema jsonschema.Schema
		if err := json.Unmarshal(b, &schema); err != nil {
			return nil, fmt.Errorf("component %q: %w", name, err)
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			return nil, fmt.Errorf("component %q: %w", name, err)
		}
		c.components[name] = resolved
	}
	return c, nil
}

// checkLocalRefs checks that each ref in a catalog points into the catalog.
func checkLocalRefs(value any) error {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			if ref, ok := child.(string); ok && k == "$ref" && !strings.HasPrefix(ref, "#") {
				return fmt.Errorf("the catalog refers to %q; a catalog must stand alone", ref)
			}
			if err := checkLocalRefs(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range v {
			if err := checkLocalRefs(child); err != nil {
				return err
			}
		}
	}
	return nil
}

// relinkRefs returns a copy of a schema whose refs to #/components/<name> and
// #/functions/<name> point at their places in $defs.
func relinkRefs(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, child := range v {
			if ref, ok := child.(string); ok && k == "$ref" {
				for _, section := range []string{"components", "functions"} {
					if rest, ok := strings.CutPrefix(ref, "#/"+section+"/"); ok {
						name, path, _ := strings.Cut(rest, "/")
						ref = "#/$defs/" + escapePointerToken(section+":"+unescapePointerToken(name))
						if path != "" {
							ref += "/" + path
						}
					}
				}
				out[k] = ref
				continue
			}
			out[k] = relinkRefs(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = relinkRefs(child)
		}
		return out
	}
	return value
}

// validateComponent checks a component against the catalog's schema for its
// type.
func (c *a2uiCatalog) validateComponent(component map[string]any) error {
	name, _ := component["component"].(string)
	schema, ok := c.components[name]
	if !ok {
		return fmt.Errorf("the catalog has no component %q", name)
	}
	// The validator does not name a property the schema does not allow.
	if properties, closed := c.componentProperties(name); closed {
		for _, key := range slices.Sorted(maps.Keys(component)) {
			if !properties[key] {
				return fmt.Errorf("%s has no property %q", name, key)
			}
		}
	}
	// The validator wants the JSON numbers as float64, not json.Number.
	b, err := json.Marshal(component)
	if err != nil {
		return err
	}
	var instance map[string]any
	if err := json.Unmarshal(b, &instance); err != nil {
		return err
	}
	if err := schema.Validate(instance); err != nil {
		return schemaError(err)
	}
	return nil
}

// validateRawComponent checks a component in JSON against the catalog.
func validateRawComponent(c *a2uiCatalog, raw json.RawMessage) error {
	var component map[string]any
	if err := json.Unmarshal(raw, &component); err != nil {
		return err
	}
	if err := c.validateComponent(component); err != nil {
		return fmt.Errorf("component %q: %w", component["id"], err)
	}
	return nil
}

// componentProperties returns the properties the catalog gives a component,
// and whether the component can have no others.
func (c *a2uiCatalog) componentProperties(component string) (map[string]bool, bool) {
	schemas := c.schemasAt(component, nil, false)
	if len(schemas) == 0 {
		return nil, false
	}
	closed := schemas[0]["unevaluatedProperties"] == false || schemas[0]["additionalProperties"] == false
	properties := map[string]bool{}
	for _, s := range schemas {
		p, _ := s["properties"].(map[string]any)
		for key := range p {
			properties[key] = true
		}
	}
	return properties, closed
}

// schemaError rewrites a jsonschema-go validation error, which names the
// schema locations it went through, to name the place in the component and
// the reason: "at /text: is not a valid DynamicString".
func schemaError(err error) error {
	rest := strings.TrimPrefix(err.Error(), "validating root: ")
	var path []string
	var previous, definition string
	for {
		after, ok := strings.CutPrefix(rest, "validating ")
		if !ok {
			break
		}
		location, reason, ok := strings.Cut(after, ": ")
		if !ok {
			break
		}
		rest = reason
		step := location
		if strings.HasPrefix(location, previous+"/") {
			step = location[len(previous):]
		} else if name, ok := strings.CutPrefix(location, "/$defs/"); ok && !strings.Contains(name, "/") {
			definition = name
		}
		previous = location
		tokens, _ := pointerTokens(step)
		for i, token := range tokens {
			switch {
			case token == "items":
				path = append(path, "*")
			case token == "properties" && i+1 < len(tokens):
				path = append(path, tokens[i+1])
			}
		}
	}
	reason := rest
	if definition != "" && !strings.HasPrefix(definition, "components:") &&
		(strings.HasPrefix(reason, "oneOf:") || strings.HasPrefix(reason, "anyOf:")) {
		reason = "is not a valid " + definition
	}
	if len(path) == 0 {
		return errors.New(reason)
	}
	return fmt.Errorf("at /%s: %s", strings.Join(path, "/"), reason)
}

// overlayKinds returns the kinds of value the catalog allows at a pointer in a
// component, or false if it does not say.
func (c *a2uiCatalog) overlayKinds(component string, tokens []string) (map[valueKind]bool, bool) {
	kinds := map[valueKind]bool{}
	for _, s := range c.schemasAt(component, tokens, true) {
		for _, kind := range schemaKinds(s) {
			kinds[kind] = true
		}
	}
	return kinds, len(kinds) > 0
}

// overlayRequired reports whether the catalog requires the value at a pointer
// in a component: its parent's schema lists it as required.
func (c *a2uiCatalog) overlayRequired(component string, tokens []string) bool {
	last := tokens[len(tokens)-1]
	for _, s := range c.schemasAt(component, tokens[:len(tokens)-1], false) {
		required, _ := s["required"].([]any)
		if slices.Contains(required, any(last)) {
			return true
		}
	}
	return false
}

// schemasAt returns the schemas the catalog gives the value at a pointer in a
// component. It follows refs and allOf, and with branches, also oneOf and
// anyOf.
func (c *a2uiCatalog) schemasAt(component string, tokens []string, branches bool) []map[string]any {
	components, _ := c.document["components"].(map[string]any)
	s, ok := components[component].(map[string]any)
	if !ok {
		return nil
	}
	schemas := c.expandSchema(s, branches, 0)
	for _, token := range tokens {
		var children []map[string]any
		for _, s := range schemas {
			for _, child := range schemaChildren(s, token) {
				children = append(children, c.expandSchema(child, branches, 0)...)
			}
		}
		schemas = children
	}
	return schemas
}

// maxSchemaDepth bounds how far expandSchema follows refs, for catalogs whose
// refs loop.
const maxSchemaDepth = 32

// expandSchema returns a schema and the schemas it is made of: the targets of
// its refs, its allOf, and with branches, its oneOf and anyOf.
func (c *a2uiCatalog) expandSchema(s map[string]any, branches bool, depth int) []map[string]any {
	if depth > maxSchemaDepth {
		return nil
	}
	out := []map[string]any{s}
	if ref, ok := s["$ref"].(string); ok {
		if target, ok := c.resolveRef(ref); ok {
			out = append(out, c.expandSchema(target, branches, depth+1)...)
		}
	}
	keywords := []string{"allOf"}
	if branches {
		keywords = append(keywords, "oneOf", "anyOf")
	}
	for _, keyword := range keywords {
		members, _ := s[keyword].([]any)
		for _, m := range members {
			if m, ok := m.(map[string]any); ok {
				out = append(out, c.expandSchema(m, branches, depth+1)...)
			}
		}
	}
	return out
}

// resolveRef returns the schema a ref in the catalog points at.
func (c *a2uiCatalog) resolveRef(ref string) (map[string]any, bool) {
	var v any = c.document
	if ref != "#" {
		tokens, ok := pointerTokens(strings.TrimPrefix(ref, "#"))
		if !ok {
			return nil, false
		}
		for _, token := range tokens {
			if v, ok = pointerChild(v, token); !ok {
				return nil, false
			}
		}
	}
	s, ok := v.(map[string]any)
	return s, ok
}

// schemaChildren returns the schemas a schema gives a child of its value: a
// property, or an item of a list.
func schemaChildren(s map[string]any, token string) []map[string]any {
	var out []map[string]any
	add := func(v any) {
		if v, ok := v.(map[string]any); ok {
			out = append(out, v)
		}
	}
	if properties, ok := s["properties"].(map[string]any); ok {
		add(properties[token])
	}
	if _, err := strconv.Atoi(token); err == nil {
		if prefix, ok := s["prefixItems"].([]any); ok {
			if i, _ := strconv.Atoi(token); i < len(prefix) {
				add(prefix[i])
			}
		}
		add(s["items"])
	}
	return out
}

// schemaKinds returns the kinds of value a schema's type, const or enum
// allows.
func schemaKinds(s map[string]any) []valueKind {
	var out []valueKind
	switch t := s["type"].(type) {
	case string:
		out = append(out, kindOfSchemaType(t))
	case []any:
		for _, t := range t {
			if t, ok := t.(string); ok {
				out = append(out, kindOfSchemaType(t))
			}
		}
	}
	if v, ok := s["const"]; ok {
		out = append(out, kindOfJSONValue(v))
	}
	if values, ok := s["enum"].([]any); ok {
		for _, v := range values {
			out = append(out, kindOfJSONValue(v))
		}
	}
	return slices.DeleteFunc(out, func(k valueKind) bool { return k == kindUnknown })
}

func kindOfSchemaType(t string) valueKind {
	if t == "integer" {
		return kindNumber
	}
	return kindOfReturnType(t)
}

func kindOfJSONValue(v any) valueKind {
	switch v.(type) {
	case string:
		return kindString
	case float64, json.Number:
		return kindNumber
	case bool:
		return kindBool
	case []any:
		return kindList
	case map[string]any:
		return kindMap
	}
	return kindUnknown
}

func escapePointerToken(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

func unescapePointerToken(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
}
