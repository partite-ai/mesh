package mesh

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/runtime/agent"
	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
)

// visibleResourceTools returns the tools that take resources and are visible
// in a conversation holding these resources, with read_resource once there is
// any resource to read.
//
// The set is computed from the conversation's resources, which only ever
// grow, so it only ever grows too. A tool is visible once, for each of its
// resource parameters, the conversation holds a resource a server returned of
// a media type the parameter takes. The tools are ordered by the handle of the
// resource that made each visible, then in the order their connections list
// them, so a tool keeps its place as more become visible.
func visibleResourceTools(tools []*externaltool.Definition, resources []*resource.Resource) []*externaltool.Definition {
	type visible struct {
		def   *externaltool.Definition
		since int
		order int
	}
	var shown []visible
	for order, def := range tools {
		if since, ok := visibleSince(def, resources); ok {
			shown = append(shown, visible{def: def, since: since, order: order})
		}
	}
	if len(resources) > 0 {
		shown = append(shown, visible{def: readResourceDefinition, since: handleNumber(resources[0].Handle), order: len(tools)})
	}
	sort.SliceStable(shown, func(i, j int) bool {
		if shown[i].since != shown[j].since {
			return shown[i].since < shown[j].since
		}
		return shown[i].order < shown[j].order
	})
	defs := make([]*externaltool.Definition, 0, len(shown))
	for _, v := range shown {
		defs = append(defs, v.def)
	}
	return defs
}

// newToolDefinitions returns the definitions of the visible tools a history
// does not define yet.
func newToolDefinitions(history []model.MessagePart, visibleTools []*externaltool.Definition) []model.MessagePart {
	defined := make(map[string]bool)
	for _, part := range history {
		if def, ok := part.(model.ToolDefinitionPart); ok {
			defined[def.Name] = true
		}
	}
	var parts []model.MessagePart
	for _, def := range visibleTools {
		if !defined[def.Name] {
			parts = append(parts, agent.ToolDefinitionPart(def))
		}
	}
	return parts
}

// visibleSince reports whether a tool is visible, and the number of the handle
// of the resource that made it so: the last of the first resources each of its
// parameters takes.
func visibleSince(def *externaltool.Definition, resources []*resource.Resource) (int, bool) {
	since := 0
	for _, mediaTypes := range def.ResourceParameters {
		first := 0
		for _, held := range resources {
			if held.FromServer() && takesAny(mediaTypes, held.MimeType) {
				first = handleNumber(held.Handle)
				break
			}
		}
		if first == 0 {
			return 0, false
		}
		since = max(since, first)
	}
	return since, true
}

func takesAny(mediaTypes []string, actual string) bool {
	for _, mediaType := range mediaTypes {
		if resource.MatchMediaType(mediaType, actual) {
			return true
		}
	}
	return false
}

// handleNumber is the number in a handle such as r12.
func handleNumber(handle string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(handle, "r"))
	return n
}

// readResourceDefinition is read_resource, mesh's own tool for reading a
// resource whose content was not shown.
var readResourceDefinition = func() *externaltool.Definition {
	schema, err := messagetype.MessageTypeFromRawJSONSchema(json.RawMessage(`{
  "type": "object",
  "properties": {
    "handle": {"type": "string", "description": "The handle of the resource to read, such as r1."},
    "offset": {"type": "integer", "minimum": 0, "description": "For text, the character to start at. Leave it out to start at the beginning."},
    "limit": {"type": "integer", "minimum": 1, "description": "For text, how many characters to read. Leave it out to read to the end."}
  },
  "required": ["handle"]
}`))
	if err != nil {
		panic(err)
	}
	return &externaltool.Definition{
		URL:         &url.URL{Scheme: resource.ReadToolScheme, Opaque: "read"},
		Name:        resource.ReadToolName,
		Description: "Read a resource of this conversation by its handle. Text over the size shown inline can be read in parts with offset and limit. A resource with nothing to read answers with an error.",
		MessageType: schema,
		Enabled:     binding.Const(true),
	}
}()

// assetReader reads the assets of a conversation, for the encoders to show
// the content they hold.
func assetReader(convo conversation.Conversation) func(ctx context.Context, id string) (*resource.Content, error) {
	return func(ctx context.Context, id string) (*resource.Content, error) {
		stored, err := convo.GetAsset(ctx, id)
		if err != nil {
			return nil, err
		}
		data, err := asset.ReadAll(ctx, stored)
		if err != nil {
			return nil, err
		}
		content := &resource.Content{MimeType: stored.ContentType()}
		if resource.IsText(content.MimeType) {
			content.Text = string(data)
		} else {
			content.Blob = data
		}
		return content, nil
	}
}
