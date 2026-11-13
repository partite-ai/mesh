package mcp

import (
	"encoding/json"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/runtime/resource"
)

// metaKeyResourceParameters is the key in a tool's _meta that names the
// parameters taking a resource. See mcp_resources.md.
const metaKeyResourceParameters = "com.partite/resources"

// resourceParametersOf reads a tool's com.partite/resources annotation: a map
// from a top-level parameter of its input schema to the media type of the
// resources it takes, or to a list of them. A tool without the annotation has
// none. Each media type is returned as type/subtype in lower case.
func resourceParametersOf(tool *sdk.Tool, inputSchema json.RawMessage) (map[string][]string, error) {
	annotation, ok := tool.Meta[metaKeyResourceParameters]
	if !ok {
		return nil, nil
	}
	// The annotation was read into the any of a map, so it is read again into
	// its shape.
	encoded, err := json.Marshal(annotation)
	if err != nil {
		return nil, err
	}
	var declared map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &declared); err != nil {
		return nil, fmt.Errorf("%s is not an object", metaKeyResourceParameters)
	}

	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(inputSchema, &schema); err != nil {
		return nil, fmt.Errorf("read the input schema: %w", err)
	}

	parameters := make(map[string][]string, len(declared))
	for parameter, raw := range declared {
		if _, ok := schema.Properties[parameter]; !ok {
			return nil, fmt.Errorf("%s names %q, which is not a top-level parameter", metaKeyResourceParameters, parameter)
		}
		var mediaTypes []string
		if err := json.Unmarshal(raw, &mediaTypes); err != nil {
			var mediaType string
			if err := json.Unmarshal(raw, &mediaType); err != nil {
				return nil, fmt.Errorf("%s gives parameter %q neither a media type nor a list of them", metaKeyResourceParameters, parameter)
			}
			mediaTypes = []string{mediaType}
		}
		if len(mediaTypes) == 0 {
			return nil, fmt.Errorf("%s gives parameter %q no media type", metaKeyResourceParameters, parameter)
		}
		for i, mediaType := range mediaTypes {
			normalized, err := resource.NormalizeMediaType(mediaType)
			if err != nil {
				return nil, fmt.Errorf("%s, parameter %q: %w", metaKeyResourceParameters, parameter, err)
			}
			mediaTypes[i] = normalized
		}
		parameters[parameter] = mediaTypes
	}
	return parameters, nil
}
