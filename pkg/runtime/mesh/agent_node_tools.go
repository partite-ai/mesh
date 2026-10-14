package mesh

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A selectedAction is a tool call the model made that is valid: its input fits
// the tool, and any resource it names is one the tool takes.
type selectedAction struct {
	callID      string
	toolURL     *url.URL
	input       serializable.VMap
	messageType messagetype.MessageType
}

// selectTool checks a call the model made to a tool and turns it into the
// action to take.
func selectTool(def *externaltool.Definition, resources *model.Resources, callID string, args serializable.VMap) (*selectedAction, error) {
	var inputMessage serializable.VMap

	if def.MessageType == nil {
		if args != nil {
			nArgs := 0
			for range args.Items() {
				nArgs++
			}
			if nArgs > 0 {
				return nil, fmt.Errorf("invalid input message for link %s: expected empty arguments", def.Name)
			}
		}
	} else {
		err := def.MessageType.Validate(args)
		if err != nil {
			return nil, fmt.Errorf("invalid input message for link %s: %w", def.Name, err)
		}
		inputMessage = args
	}

	if len(def.ResourceParameters) > 0 && inputMessage != nil {
		resolved, err := resolveResourceArguments(resources, def.ResourceParameters, inputMessage)
		if err != nil {
			return nil, err
		}
		inputMessage = resolved
	}

	return &selectedAction{
		callID:      callID,
		toolURL:     def.URL,
		input:       inputMessage,
		messageType: def.MessageType,
	}, nil
}

// resolveResourceArguments checks each argument that takes a resource, and
// replaces the handle the agent passed with the resource's URI. The handle
// must name a resource of this conversation that a server returned, of a media
// type the parameter takes. A call that fails is refused with the handles the
// parameter takes, so the model can correct itself.
func resolveResourceArguments(resources *model.Resources, parameters map[string][]string, args serializable.VMap) (serializable.VMap, error) {
	properties := make([]serializable.ObjectProperty, 0)
	for name, value := range args.Items() {
		mediaTypes, takesResource := parameters[name]
		if !takesResource {
			properties = append(properties, serializable.ObjectProperty{Key: name, Value: value})
			continue
		}
		handle, _ := value.(serializable.VString)
		held, ok := resources.Resource(string(handle))
		if !ok || !held.FromServer() || !takesMediaType(mediaTypes, held.MimeType) {
			return nil, refusedHandle(resources, name, string(handle), mediaTypes)
		}
		properties = append(properties, serializable.ObjectProperty{Key: name, Value: serializable.VString(held.URI)})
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

func refusedHandle(resources *model.Resources, parameter, handle string, mediaTypes []string) error {
	var valid []string
	for _, held := range resources.All() {
		if held.FromServer() && takesMediaType(mediaTypes, held.MimeType) {
			valid = append(valid, held.Handle)
		}
	}
	if len(valid) == 0 {
		return fmt.Errorf("%q is not a handle parameter %s takes, and no resource in this conversation is one", handle, parameter)
	}
	return fmt.Errorf("%q is not a handle parameter %s takes. It takes: %s", handle, parameter, strings.Join(valid, ", "))
}

// ToolDefinitionPart is a tool as the model is offered it, with a note on
// each parameter that takes a resource.
func ToolDefinitionPart(def *externaltool.Definition) model.ToolDefinitionPart {
	var schema model.ToolSchema = def.MessageType
	if len(def.ResourceParameters) > 0 && def.MessageType != nil {
		schema = notedSchema{schema: def.MessageType, parameters: def.ResourceParameters}
	}
	return model.NewToolDefinitionPart(def.Name, def.Description, schema)
}

// notedSchema is a tool's schema as the model sees it, with a note on each
// parameter that takes a resource saying which. The note depends only on the
// tool, so the schema the model sees is the same whatever resources are in the
// conversation. Routing hashes the server's own schema, not this one.
type notedSchema struct {
	schema     model.ToolSchema
	parameters map[string][]string
}

func (n notedSchema) EncodeJSONSchema() map[string]any {
	encoded := n.schema.EncodeJSONSchema()
	raw, ok := encoded["properties"]
	if !ok {
		return encoded
	}
	propertiesJSON, err := json.Marshal(raw)
	if err != nil {
		return encoded
	}
	properties, err := serializable.ReadJSON(strings.NewReader(string(propertiesJSON)))
	if err != nil {
		return encoded
	}
	propertiesMap, ok := properties.(serializable.VMap)
	if !ok {
		return encoded
	}

	noted := make([]serializable.ObjectProperty, 0)
	for name, property := range propertiesMap.Items() {
		if mediaTypes, ok := n.parameters[name]; ok {
			property = withNote(property, resourceParameterNote(mediaTypes))
		}
		noted = append(noted, serializable.ObjectProperty{Key: name, Value: property})
	}
	out := make(map[string]any, len(encoded))
	for key, value := range encoded {
		out[key] = value
	}
	out["properties"] = serializable.JsonMarshaller{Value: serializable.NewMap(noted...)}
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
