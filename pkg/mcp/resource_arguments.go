package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// resourceQueryKey is the query key of a tool URL that names a parameter
// taking a resource, as name=type,type. The call reads it back, so it knows
// which arguments are handles to resolve.
const resourceQueryKey = "resource"

// canTakeResources reports whether the conversation holds, for each of a
// tool's resource parameters, a resource the parameter takes. heldMediaTypes
// are those of the resources a tool can be handed. A tool that can't take them
// yet isn't offered.
func canTakeResources(parameters map[string][]string, heldMediaTypes []string) bool {
	for _, mediaTypes := range parameters {
		if !slices.ContainsFunc(heldMediaTypes, func(held string) bool { return takesMediaType(mediaTypes, held) }) {
			return false
		}
	}
	return true
}

// resourceArgumentURI returns the URI a tool is handed in place of a handle, for a
// parameter that takes these media types: the URI of a resource things outside
// mesh can resolve, of a media type the parameter takes. A resource only for
// the user is never handed over, since the agent never saw it.
func resourceArgumentURI(h resource.Handle, mediaTypes []string) (string, bool) {
	addressable, ok := h.Resource().(resource.Addressable)
	if !ok || addressable.UserOnly() || !takesMediaType(mediaTypes, addressable.Summary().MediaType) {
		return "", false
	}
	return addressable.URI(), true
}

// addResourceParameters names a tool's resource parameters in the query of
// its URL.
func addResourceParameters(query url.Values, parameters map[string][]string) {
	for name, mediaTypes := range parameters {
		query.Add(resourceQueryKey, name+"="+strings.Join(mediaTypes, ","))
	}
}

// resourceParametersFromURL reads the resource parameters a tool URL names.
func resourceParametersFromURL(toolURL *url.URL) map[string][]string {
	values := toolURL.Query()[resourceQueryKey]
	if len(values) == 0 {
		return nil
	}
	parameters := make(map[string][]string, len(values))
	for _, value := range values {
		name, mediaTypes, _ := strings.Cut(value, "=")
		parameters[name] = strings.Split(mediaTypes, ",")
	}
	return parameters
}

// resolveResourceArguments checks each argument that takes a resource, and
// replaces the handle the agent passed with the resource's URI. The handle
// must name a resource of the conversation with a URI things outside mesh can
// resolve, of a media type the parameter takes. A call that fails is refused
// with the handles the parameter takes, so the model can correct itself.
func resolveResourceArguments(ctx context.Context, convo conversation.Conversation, parameters map[string][]string, args serializable.VMap) (serializable.VMap, error) {
	var named []string
	for name, value := range args.Items() {
		if handle, ok := value.(serializable.VString); ok && parameters[name] != nil {
			named = append(named, string(handle))
		}
	}
	resources, err := convo.ResourcesByHandle(ctx, named...)
	if err != nil {
		return nil, err
	}

	properties := make([]serializable.ObjectProperty, 0)
	for name, value := range args.Items() {
		mediaTypes, takesResource := parameters[name]
		if !takesResource {
			properties = append(properties, serializable.ObjectProperty{Key: name, Value: value})
			continue
		}
		handle, _ := value.(serializable.VString)
		uri, ok := "", false
		if found, exists := resource.Find(resources, string(handle)); exists {
			uri, ok = resourceArgumentURI(found, mediaTypes)
		}
		if !ok {
			// The refusal names every handle the parameter takes, so the
			// model can correct itself.
			all, err := convo.Resources(ctx)
			if err != nil {
				return nil, err
			}
			message := refusedHandle(all, name, string(handle), mediaTypes)
			return nil, errors.Enhanced(errors.New(message)).WithUserMessage(message)
		}
		properties = append(properties, serializable.ObjectProperty{Key: name, Value: serializable.VString(uri)})
	}
	return serializable.NewMap(properties...), nil
}

func takesMediaType(declared []string, actual string) bool {
	for _, mediaType := range declared {
		if resource.MatchMediaType(mediaType, actual) {
			return true
		}
	}
	return false
}

func refusedHandle(resources []resource.Handle, parameter, handle string, mediaTypes []string) string {
	var valid []string
	for _, h := range resources {
		if _, ok := resourceArgumentURI(h, mediaTypes); ok {
			valid = append(valid, h.ID())
		}
	}
	if len(valid) == 0 {
		return fmt.Sprintf("%q is not a handle parameter %s takes, and no resource in this conversation is one", handle, parameter)
	}
	return fmt.Sprintf("%q is not a handle parameter %s takes. It takes: %s", handle, parameter, strings.Join(valid, ", "))
}

// notedMessageType is a tool's input type as the model is offered it, with a
// note on each parameter that takes a resource saying which. The note depends
// only on the tool, so the schema the model sees is the same whatever
// resources are in the conversation. Routing hashes the server's own schema,
// not this one.
type notedMessageType struct {
	messagetype.MessageType
	parameters map[string][]string
	notedProps serializable.Value
	hasNoted   bool
}

func newNotedMessageType(base messagetype.MessageType, parameters map[string][]string) notedMessageType {
	notedProps, hasNoted := buildNotedProperties(base, parameters)
	return notedMessageType{
		MessageType: base,
		parameters:  parameters,
		notedProps:  notedProps,
		hasNoted:    hasNoted,
	}
}

func buildNotedProperties(base messagetype.MessageType, parameters map[string][]string) (serializable.Value, bool) {
	encoded := base.EncodeJSONSchema()
	raw, ok := encoded["properties"]
	if !ok {
		return nil, false
	}
	propertiesJSON, err := json.Marshal(raw)
	if err != nil {
		return nil, false
	}
	properties, err := serializable.ReadRawJSON(strings.NewReader(string(propertiesJSON)))
	if err != nil {
		return nil, false
	}
	propertiesMap, ok := properties.(serializable.VMap)
	if !ok {
		return nil, false
	}

	noted := make([]serializable.ObjectProperty, 0)
	for name, property := range propertiesMap.Items() {
		if mediaTypes, ok := parameters[name]; ok {
			property = withNote(property, resourceParameterNote(mediaTypes))
		}
		noted = append(noted, serializable.ObjectProperty{Key: name, Value: property})
	}
	return serializable.NewMap(noted...), true
}

func (n notedMessageType) EncodeJSONSchema() map[string]any {
	encoded := n.MessageType.EncodeJSONSchema()
	notedProps, hasNoted := n.notedProps, n.hasNoted
	if !hasNoted {
		notedProps, hasNoted = buildNotedProperties(n.MessageType, n.parameters)
		if !hasNoted {
			return encoded
		}
	}
	out := make(map[string]any, len(encoded))
	for key, value := range encoded {
		out[key] = value
	}
	out["properties"] = serializable.JsonMarshaller{Value: notedProps}
	return out
}

func resourceParameterNote(mediaTypes []string) string {
	if len(mediaTypes) == 1 {
		return "Takes the handle of a resource of type " + mediaTypes[0] + "."
	}
	return "Takes the handle of a resource of one of these types: " + strings.Join(mediaTypes, ", ") + "."
}

// withNote adds a note to the end of a property's description, keeping the
// order of its keys.
func withNote(property serializable.Value, note string) serializable.Value {
	m, ok := property.(serializable.VMap)
	if !ok {
		return property
	}
	described := false
	keys := make([]serializable.ObjectProperty, 0)
	for key, value := range m.Items() {
		if key == "description" {
			described = true
			if text, ok := value.(serializable.VString); ok && text != "" {
				value = serializable.VString(string(text) + " " + note)
			} else {
				value = serializable.VString(note)
			}
		}
		keys = append(keys, serializable.ObjectProperty{Key: key, Value: value})
	}
	if !described {
		keys = append(keys, serializable.ObjectProperty{Key: "description", Value: serializable.VString(note)})
	}
	return serializable.NewMap(keys...)
}
