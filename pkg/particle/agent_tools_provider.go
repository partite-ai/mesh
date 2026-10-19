package particle

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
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

// PrepareAllowedContext gives the tools of the agent's particles that
// allowed reports true for.
func (p *AgentToolsProvider) PrepareAllowedContext(ctx context.Context, _ conversation.Conversation, _ conversation.RequestID, allowed func(boundary.Injection) bool) (agentcontext.Context, error) {
	tools, err := p.toolDefinitions(ctx, allowed)
	if err != nil {
		return nil, err
	}
	return agentcontext.Static{Tools: tools}, nil
}

// DescribeTool says what particle tool a particle:// URL calls, as boundary
// rules see it.
func DescribeTool(toolURL *url.URL) (boundary.Tool, error) {
	return boundary.ParticleTool{InstalledParticleID: toolURL.Host, Name: strings.TrimPrefix(toolURL.Path, "/")}.Tool(), nil
}

func (p *AgentToolsProvider) toolDefinitions(ctx context.Context, allowed func(boundary.Injection) bool) ([]*externaltool.Definition, error) {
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
			if !allowed(boundary.ParticleTool{InstalledParticleID: string(a.InstalledParticleID), Name: tool.Name}.Injection()) {
				continue
			}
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
