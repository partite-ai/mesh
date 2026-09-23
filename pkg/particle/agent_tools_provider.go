package particle

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	prt "github.com/partite-ai/particles/runtime"
)

// AgentToolsProvider exposes particle tools to an agent. Constructed with the
// agent's pre-resolved list of particle associations (mirroring the MCP
// equivalent which holds a pre-resolved list of connection selectors).
//
// Per call, for each association the provider:
//  1. Asks the Loader for the install's active manifest.
//  2. Applies the association's tool filter.
//  3. Emits a particle:// tool URL per surviving tool.
type AgentToolsProvider struct {
	loader       Loader
	associations []*Association
}

func NewAgentToolsProvider(
	loader Loader,
	associations []*Association,
) *AgentToolsProvider {
	return &AgentToolsProvider{
		loader:       loader,
		associations: associations,
	}
}

func (p *AgentToolsProvider) GetAgentToolDefinitions(
	ctx context.Context, _ conversation.Conversation, _ conversation.Request,
) ([]*externaltool.Definition, error) {
	out := make([]*externaltool.Definition, 0)
	for _, a := range p.associations {
		manifest, err := p.loader.Manifest(ctx, a.InstalledParticleID)
		if err != nil {
			return nil, err
		}
		if manifest == nil {
			continue
		}
		for _, tool := range filterTools(manifest.Tools, a.ToolFilter) {
			schema, err := toolInputSchema(tool)
			if err != nil {
				continue
			}
			mt, err := messagetype.MessageTypeFromJSONSchema(schema)
			if err != nil {
				continue
			}
			host := string(a.InstalledParticleID)
			out = append(out, &externaltool.Definition{
				URL: &url.URL{
					Scheme:  URLScheme,
					Host:    host,
					Path:    "/" + tool.Name,
					RawPath: "/" + url.PathEscape(tool.Name),
				},
				Name:        tool.Name,
				Description: tool.Description,
				MessageType: mt,
				Enabled:     binding.Const(true),
			})
		}
	}
	return out, nil
}

func filterTools(tools []prt.ManifestTool, spec *configuration.InstalledParticleToolFilterSpec) []prt.ManifestTool {
	if spec == nil || spec.FilterType == configuration.InstalledParticleToolFilterTypeNone {
		return tools
	}
	switch spec.FilterType {
	case configuration.InstalledParticleToolFilterTypeList:
		allow := map[string]bool{}
		for _, n := range spec.ToolList {
			allow[n] = true
		}
		out := make([]prt.ManifestTool, 0, len(tools))
		for _, t := range tools {
			if allow[t.Name] {
				out = append(out, t)
			}
		}
		return out
	case configuration.InstalledParticleToolFilterTypePattern:
		re, err := regexp.Compile(spec.ToolPattern)
		if err != nil {
			return nil
		}
		out := make([]prt.ManifestTool, 0, len(tools))
		for _, t := range tools {
			if re.MatchString(t.Name) {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

// toolInputSchema unmarshals the manifest tool's input schema into a generic
// map. Defaults to {"type":"object"} if the field is empty.
func toolInputSchema(tool prt.ManifestTool) (map[string]any, error) {
	if len(tool.InputSchema) == 0 {
		return map[string]any{"type": "object"}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(tool.InputSchema, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{"type": "object"}
	}
	return m, nil
}

// GetAgentContextParts contributes nothing to an agent's prompt. This
// provider contributes tools alone.
func (*AgentToolsProvider) GetAgentContextParts(context.Context, conversation.Conversation, conversation.Request, serializable.Value) ([]model.MessagePart, error) {
	return nil, nil
}
