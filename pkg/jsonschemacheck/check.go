// Package jsonschemacheck finds schemas that github.com/google/jsonschema-go
// would validate without end.
package jsonschemacheck

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// maxSchemasPerLocation limits how many schemas apply to one place in a
// value.
const maxSchemasPerLocation = 10000

// The keywords whose schemas apply to the same value as the schema that has
// them. A loop through these alone never goes deeper into the value.
var sameValueKeywords = map[string]bool{
	"allOf": true, "anyOf": true, "oneOf": true, "not": true,
	"if": true, "then": true, "else": true,
	"dependentSchemas": true, "dependencies": true,
}

// The keywords whose value is one schema, a list of schemas, or a map of
// schemas. These are the ones jsonschema-go reads as schemas.
var (
	schemaKeywords = map[string]bool{
		"not": true, "if": true, "then": true, "else": true,
		"items": true, "additionalItems": true, "contains": true, "unevaluatedItems": true,
		"additionalProperties": true, "propertyNames": true, "unevaluatedProperties": true,
		"contentSchema": true,
	}
	schemaListKeywords = map[string]bool{
		"allOf": true, "anyOf": true, "oneOf": true, "prefixItems": true, "items": true,
	}
	schemaMapKeywords = map[string]bool{
		"$defs": true, "definitions": true, "properties": true, "patternProperties": true,
		"dependentSchemas": true, "dependencies": true,
	}
)

// CheckSafeToValidate returns an error for a schema that jsonschema-go would
// validate without end, or with an exponential amount of work.
//
// Validation applies $ref, $dynamicRef, allOf, anyOf, oneOf, not, if, then,
// else and dependent schemas to the same value. A schema that leads back to
// itself through only those keywords recurses until the stack overflows, which
// ends the process. A schema that leads back to itself through properties or
// items is fine, because each step reads a smaller part of the value.
//
// It also refuses a schema in which more than maxSchemasPerLocation schemas
// apply to one place in a value, such as a chain of allOf that each name the
// next schema twice.
//
// A $ref must point into the schema. Without a loader, jsonschema-go refuses
// other refs too.
func CheckSafeToValidate(raw []byte) error {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return fmt.Errorf("failed to read schema: %w", err)
	}
	g := &schemaGraph{
		nodes:          map[string]*schemaNode{},
		resources:      map[string]string{},
		anchors:        map[string]map[string]string{},
		dynamicAnchors: map[string][]string{},
	}
	if m, ok := root.(map[string]any); ok {
		if s, _ := m["$schema"].(string); strings.Contains(s, "draft-07") {
			g.draft7 = true
		}
	}
	g.resources[""] = ""
	g.walk("", root, &url.URL{}, "")
	if err := g.link(); err != nil {
		return err
	}
	return g.check()
}

type schemaNode struct {
	base        *url.URL
	sameValue   []string // pointers of schemas that apply to the same value
	refs        []string
	dynamicRefs []string
	next        []string // sameValue and the resolved refs
}

type schemaGraph struct {
	draft7 bool
	nodes  map[string]*schemaNode
	// resources maps a base URI to the pointer of the schema that set it.
	resources map[string]string
	// anchors maps a base URI and an anchor name to the pointer of a schema.
	anchors        map[string]map[string]string
	dynamicAnchors map[string][]string
}

// walk adds the schema at ptr and every schema under it. resource is the base
// URI the schema's anchors belong to.
func (g *schemaGraph) walk(ptr string, value any, base *url.URL, resource string) {
	m, ok := value.(map[string]any)
	if !ok {
		if _, ok := value.(bool); ok {
			g.nodes[ptr] = &schemaNode{base: base}
		}
		return
	}
	_, hasRef := m["$ref"]
	if id, ok := m["$id"].(string); ok && id != "" && !(g.draft7 && hasRef) {
		if g.draft7 && strings.HasPrefix(id, "#") {
			g.addAnchor(resource, strings.TrimPrefix(id, "#"), ptr)
		} else if u, err := url.Parse(id); err == nil {
			base = base.ResolveReference(u)
			resource = withoutFragment(base)
			g.resources[resource] = ptr
		}
	}
	if !g.draft7 {
		if a, ok := m["$anchor"].(string); ok && a != "" {
			g.addAnchor(resource, a, ptr)
		}
		if a, ok := m["$dynamicAnchor"].(string); ok && a != "" {
			g.addAnchor(resource, a, ptr)
			g.dynamicAnchors[a] = append(g.dynamicAnchors[a], ptr)
		}
	}

	n := &schemaNode{base: base}
	g.nodes[ptr] = n
	if ref, ok := m["$ref"].(string); ok {
		n.refs = append(n.refs, ref)
	}
	if ref, ok := m["$dynamicRef"].(string); ok {
		n.dynamicRefs = append(n.dynamicRefs, ref)
	}
	for key, child := range m {
		childPtr := ptr + "/" + escapeToken(key)
		switch {
		case schemaListKeywords[key] && isList(child):
			for i, item := range child.([]any) {
				itemPtr := childPtr + "/" + strconv.Itoa(i)
				g.walk(itemPtr, item, base, resource)
				if sameValueKeywords[key] {
					n.sameValue = append(n.sameValue, itemPtr)
				}
			}
		case schemaMapKeywords[key]:
			entries, _ := child.(map[string]any)
			for name, entry := range entries {
				entryPtr := childPtr + "/" + escapeToken(name)
				g.walk(entryPtr, entry, base, resource)
				if sameValueKeywords[key] && isSchema(entry) {
					n.sameValue = append(n.sameValue, entryPtr)
				}
			}
		case schemaKeywords[key]:
			g.walk(childPtr, child, base, resource)
			if sameValueKeywords[key] {
				n.sameValue = append(n.sameValue, childPtr)
			}
		}
	}
}

func (g *schemaGraph) addAnchor(resource, name, ptr string) {
	if g.anchors[resource] == nil {
		g.anchors[resource] = map[string]string{}
	}
	g.anchors[resource][name] = ptr
}

// link resolves every ref to the pointer of the schema it names.
func (g *schemaGraph) link() error {
	for ptr, n := range g.nodes {
		n.next = append(n.next, n.sameValue...)
		for _, ref := range n.refs {
			target, err := g.resolve(n.base, ref)
			if err != nil {
				return fmt.Errorf("$ref %q at %q: %w", ref, displayPointer(ptr), err)
			}
			n.next = append(n.next, target)
		}
		// A $dynamicRef may land on any schema with a matching
		// $dynamicAnchor, depending on how validation reached it.
		for _, ref := range n.dynamicRefs {
			target, err := g.resolve(n.base, ref)
			if err != nil {
				return fmt.Errorf("$dynamicRef %q at %q: %w", ref, displayPointer(ptr), err)
			}
			n.next = append(n.next, target)
			if u, err := url.Parse(ref); err == nil && u.Fragment != "" && !strings.HasPrefix(u.Fragment, "/") {
				n.next = append(n.next, g.dynamicAnchors[u.Fragment]...)
			}
		}
	}
	return nil
}

func (g *schemaGraph) resolve(base *url.URL, ref string) (string, error) {
	u, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	u = base.ResolveReference(u)
	resource := withoutFragment(u)
	root, ok := g.resources[resource]
	if !ok {
		return "", fmt.Errorf("does not point into the schema")
	}
	var target string
	switch frag := u.Fragment; {
	case frag == "":
		target = root
	case strings.HasPrefix(frag, "/"):
		target = root
		for _, token := range strings.Split(frag[1:], "/") {
			target += "/" + escapeToken(unescapeToken(token))
		}
	default:
		target, ok = g.anchors[resource][frag]
		if !ok {
			return "", fmt.Errorf("no anchor %q", frag)
		}
	}
	if _, ok := g.nodes[target]; !ok {
		return "", fmt.Errorf("does not point at a schema")
	}
	return target, nil
}

// check refuses a loop through schemas that apply to the same value, and a
// schema that applies too many schemas to one value.
func (g *schemaGraph) check() error {
	const (
		unvisited = iota
		inProgress
		done
	)
	state := map[string]int{}
	counts := map[string]int{}
	var visit func(ptr string) error
	visit = func(ptr string) error {
		switch state[ptr] {
		case inProgress:
			return fmt.Errorf("the schema at %q applies to the same value again without going into a property or an item", displayPointer(ptr))
		case done:
			return nil
		}
		state[ptr] = inProgress
		count := 1
		for _, next := range g.nodes[ptr].next {
			if err := visit(next); err != nil {
				return err
			}
			count = min(count+counts[next], maxSchemasPerLocation+1)
		}
		if count > maxSchemasPerLocation {
			return fmt.Errorf("the schema at %q applies more than %d schemas to one value", displayPointer(ptr), maxSchemasPerLocation)
		}
		counts[ptr] = count
		state[ptr] = done
		return nil
	}
	for _, ptr := range slices.Sorted(maps.Keys(g.nodes)) {
		if err := visit(ptr); err != nil {
			return err
		}
	}
	return nil
}

func isList(v any) bool {
	_, ok := v.([]any)
	return ok
}

func isSchema(v any) bool {
	switch v.(type) {
	case map[string]any, bool:
		return true
	}
	return false
}

func withoutFragment(u *url.URL) string {
	c := *u
	c.Fragment = ""
	c.RawFragment = ""
	return c.String()
}

func displayPointer(ptr string) string {
	if ptr == "" {
		return "/"
	}
	return ptr
}

func escapeToken(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

func unescapeToken(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
}
