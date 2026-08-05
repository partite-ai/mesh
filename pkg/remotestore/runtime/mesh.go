package runtime

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/agent"
	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type MeshProvider struct {
	rsc                      *remoteStoreClient
	actionDispatcherProvider mesh.ActionDispatcherProvider
	mcpGateway               *mcp.Gateway
	eventHooks               []eventhooks.EventHook

	particleService *particle.Service
	particleLoader  particle.Loader
}

func NewMeshProvider(
	serverURL *url.URL,
	apiKeyID string,
	apiKeySecret string,
	mcpGateway *mcp.Gateway,
	actionDispatcherProvider mesh.ActionDispatcherProvider,
	eventHooks []eventhooks.EventHook,
	particleService *particle.Service,
	particleLoader particle.Loader,
) *MeshProvider {
	rsc := &remoteStoreClient{
		baseURL:      serverURL,
		apiKeyID:     apiKeyID,
		apiKeySecret: apiKeySecret,
	}
	return &MeshProvider{
		rsc:                      rsc,
		mcpGateway:               mcpGateway,
		actionDispatcherProvider: actionDispatcherProvider,
		eventHooks:               eventHooks,
		particleService:          particleService,
		particleLoader:           particleLoader,
	}
}

func (m *MeshProvider) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	query := make(url.Values)
	if meshID.HasValue() {
		query.Set("mesh_id", string(meshID.Value()))

		if meshOrdinal.Value() != 0 {
			query.Set("mesh_version_ordinal", fmt.Sprintf("%d", meshOrdinal.Value()))
		} else if meshVersionLabel.Value() != "" {
			query.Set("mesh_version_label", meshVersionLabel.Value())
		}
	} else if routeID.HasValue() {
		query.Set("route_id", string(routeID.Value()))
	} else {
		return "", nil, "", fmt.Errorf("invalid request, mesh_id or route_id are required.")
	}

	var meshVersionInfo remotestore.MeshVersionInfo
	err := m.rsc.Get(ctx, requestInfo{
		Path:   "/meshversion",
		Query:  query,
		Target: &meshVersionInfo,
	})

	if err != nil {
		return "", nil, "", fmt.Errorf("error fetching mesh version: %w", err)
	}

	m2, err := m.createMeshFromVersion(&meshVersionInfo)
	if err != nil {
		return "", nil, "", fmt.Errorf("error creating mesh from version: %w", err)
	}

	return mesh.ID(meshVersionInfo.MeshID), m2, mesh.VersionID(meshVersionInfo.MeshVersionID), nil
}

func (m *MeshProvider) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
	var meshVersionInfo remotestore.MeshVersionInfo
	query := make(url.Values)
	query.Set("mesh_version_id", string(meshVersionID))
	err := m.rsc.Get(ctx, requestInfo{
		Path:   "/meshversion",
		Query:  query,
		Target: &meshVersionInfo,
	})

	if err != nil {
		return nil, fmt.Errorf("error fetching mesh version: %w", err)
	}

	return m.createMeshFromVersion(&meshVersionInfo)
}

func (m *MeshProvider) createMeshFromVersion(meshVersionInfo *remotestore.MeshVersionInfo) (*mesh.Mesh, error) {
	var builder mesh.Builder

	agentVersionsByID := make(map[string]*remotestore.AgentVersionInfo, len(meshVersionInfo.Agents))
	for _, agentVersionInfo := range meshVersionInfo.Agents {
		agentVersionsByID[agentVersionInfo.AgentVersionID] = agentVersionInfo
	}

	agentNodeBuilders := make(map[string]*mesh.AgentNodeBuilder)
	taskDefUnion := make(map[string]task.TaskDefinition)
	addAgentVersion := func(agentVersionInfo *remotestore.AgentVersionInfo) (*mesh.AgentNodeBuilder, error) {
		if b, ok := agentNodeBuilders[agentVersionInfo.AgentVersionID]; ok {
			return b, nil
		}

		msInfos := agentVersionInfo.MemorySlots

		mss := make([]*agent.MemorySlot, 0, len(msInfos))
		for _, msInfo := range msInfos {
			var props serializable.TProperties = make([]serializable.TProperty, 0, len(msInfos)-1)
			for _, otherMS := range msInfos {
				if otherMS.Name == msInfo.Name {
					continue
				}

				st, err := serializable.TypeFromJsonSchema(bytes.NewReader(otherMS.MessageType))
				if err != nil {
					return nil, fmt.Errorf("error parsing memory slot type for %q: %w", otherMS.Name, err)
				}

				props = append(props, serializable.TProperty{
					Name:        otherMS.Name,
					Description: otherMS.Description,
					Type:        st,
				})
			}

			var err error
			var canRead, canWrite binding.Binding[bool]

			if msInfo.CanRead != "" {
				canRead, err = binding.NewCELBinding[bool](msInfo.CanRead, &serializable.TMap{
					Properties: props,
				})

				if err != nil {
					return nil, err
				}
			} else {
				canRead = binding.Const(true)
			}

			if msInfo.CanWrite != "" {
				canWrite, err = binding.NewCELBinding[bool](msInfo.CanWrite, &serializable.TMap{
					Properties: props,
				})

				if err != nil {
					return nil, err
				}
			} else {
				canWrite = binding.Const(true)
			}

			msist, err := serializable.TypeFromJsonSchema(bytes.NewReader(msInfo.MessageType))
			if err != nil {
				return nil, fmt.Errorf("error parsing memory slot type for %q: %w", msInfo.Name, err)
			}
			mss = append(mss, &agent.MemorySlot{
				Name:          msInfo.Name,
				Scope:         msInfo.Scope.ToMemoryScope(),
				Description:   msInfo.Description,
				Type:          msist,
				AgentCanRead:  canRead,
				AgentCanWrite: canWrite,
			})
		}

		selectors := make([]mcp.ConnectionToolSelector, 0, len(agentVersionInfo.McpConnections))
		for _, conn := range agentVersionInfo.McpConnections {
			selectors = append(selectors, &mcpConnectionAssociationSelector{assoc: conn})
		}
		toolProvider := mesh.MultiToolProvider{
			mcp.NewAgentToolsProvider(m.mcpGateway, selectors),
		}

		if len(agentVersionInfo.Particles) > 0 && m.particleLoader != nil {
			toolProvider = append(toolProvider, particle.NewAgentToolsProvider(m.particleLoader, remoteParticleAssociations(agentVersionInfo.Particles)))
		}

		if len(agentVersionInfo.Tasks) > 0 {
			defs := make([]task.TaskDefinition, 0, len(agentVersionInfo.Tasks))
			for _, ti := range agentVersionInfo.Tasks {
				td, err := taskDefinitionFromInfo(ti)
				if err != nil {
					return nil, fmt.Errorf("error parsing task %q: %w", ti.Name, err)
				}
				defs = append(defs, td)
				taskDefUnion[td.Name] = td
			}
			toolProvider = append(toolProvider, task.NewConfiguredToolsProvider(defs))
		}

		agent := agent.NewAgent(
			agentVersionInfo.Identity,
			agentVersionInfo.TaskInstructions,
			mss,
			agentVersionInfo.Tags,
			agentVersionInfo.ModelComplexity.ToModelComplexity(),
		)

		aimt, err := serializable.TypeFromJsonSchema(bytes.NewReader(agentVersionInfo.InputMessageType))
		if err != nil {
			return nil, fmt.Errorf("error parsing agent input message type: %w", err)
		}
		aimtm, ok := aimt.(*serializable.TMap)
		if !ok {
			return nil, fmt.Errorf("agent input message type must be a map, got %T", aimt)
		}

		b := builder.AddAgentNode(fmt.Sprintf("agent_version:%v", agentVersionInfo.AgentVersionID), aimtm, agent, toolProvider)
		b.SetSendThinkingToUser(agentVersionInfo.SendThinkingToUser.Value())
		b.SetSendMessagesToUser(agentVersionInfo.SendMessagesToUser.Value())
		b.SetPreserveConversationHistory(agentVersionInfo.PreserveConversationHistory.Value())
		agentNodeBuilders[agentVersionInfo.AgentVersionID] = b
		return b, nil
	}

	for _, input := range meshVersionInfo.Inputs {
		ab, err := addAgentVersion(agentVersionsByID[input.TargetAgent])
		if err != nil {
			return nil, err
		}

		if len(input.Responses) == 0 {
			return nil, fmt.Errorf("mesh input %q has no responses", input.Name)
		}

		inputResponses := make([]*mesh.ResponseDescription, 0, len(input.Responses))
		for _, inputResponse := range input.Responses {
			rmt, err := serializable.TypeFromJsonSchema(bytes.NewReader(inputResponse.MessageType))
			if err != nil {
				return nil, fmt.Errorf("error parsing input response message type for %q: %w", inputResponse.Name, err)
			}
			rmtm, ok := rmt.(*serializable.TMap)
			if !ok {
				return nil, fmt.Errorf("input response message type must be a map, got %T", rmt)
			}
			inputResponses = append(inputResponses, &mesh.ResponseDescription{
				Name:        inputResponse.Name,
				Description: inputResponse.Description,
				MessageType: rmtm,
			})
		}
		inputResponse := inputResponses[0]
		ib := builder.AddInput(fmt.Sprintf("input:%v", input.InputID), input.Name, ab, inputResponse)
		for _, inputResponse := range inputResponses[1:] {
			ib.AddResponse(inputResponse.Name, inputResponse)
		}
	}

	for _, link := range meshVersionInfo.Links {
		from, err := addAgentVersion(agentVersionsByID[link.SourceAgent])
		if err != nil {
			return nil, err
		}

		to, err := addAgentVersion(agentVersionsByID[link.TargetAgent])
		if err != nil {
			return nil, err
		}

		if link.TransfersControl {
			from.AddTransferLink(fmt.Sprintf("link:%v", link.LinkID), link.Name, link.Description, to)
		} else {

			linkResponses := make([]*mesh.ResponseDescription, 0, len(link.Responses))
			for _, lr := range link.Responses {
				lmt, err := serializable.TypeFromJsonSchema(bytes.NewReader(lr.MessageType))
				if err != nil {
					return nil, fmt.Errorf("error parsing link response message type for %q: %w", lr.Name, err)
				}
				lmtm, ok := lmt.(*serializable.TMap)
				if !ok {
					return nil, fmt.Errorf("link response message type must be a map, got %T", lmt)
				}
				linkResponses = append(linkResponses, &mesh.ResponseDescription{
					Name:        lr.Name,
					Description: lr.Description,
					MessageType: lmtm,
				})
			}

			linkResponse := linkResponses[0]
			rlb := from.AddResponseLink(fmt.Sprintf("link:%v", link.LinkID), link.Name, link.Description, to, linkResponse)

			for _, linkResponse := range linkResponses[1:] {
				rlb.AddResponse(linkResponse.Name, linkResponse)
			}
		}
	}

	taskDefs := make([]task.TaskDefinition, 0, len(taskDefUnion))
	for _, td := range taskDefUnion {
		taskDefs = append(taskDefs, td)
	}
	toolExecutors := map[string]externaltool.ToolExecutor{
		"mcp":          m.mcpGateway,
		"mcp-artifact": m.mcpGateway,
		"task":         task.NewToolHandler(taskDefs),
	}
	if m.particleService != nil {
		toolExecutors["particle"] = particle.NewToolExecutor(m.particleService)
	}
	toolHandler := externaltool.NewSchemeToolExecutor(toolExecutors)

	mesh, err := builder.Build(&modelSet{meshVersionInfo.ModelSelectionRules}, toolHandler, m.actionDispatcherProvider, m.eventHooks)
	if err != nil {
		return nil, err
	}
	return mesh, nil
}

// taskDefinitionFromInfo unmarshals the wire shape into the runtime task
// definition. Both schemas are stored as JSON-Schema bytes; the input is
// wrapped as a MessageType for use as the tool's argument schema, the output
// is kept as a serializable.Type for completion validation.
func taskDefinitionFromInfo(info *remotestore.TaskDefinitionInfo) (task.TaskDefinition, error) {
	inputType, err := serializable.TypeFromJsonSchema(bytes.NewReader(info.InputMessageType))
	if err != nil {
		return task.TaskDefinition{}, fmt.Errorf("input schema: %w", err)
	}
	outputType, err := serializable.TypeFromJsonSchema(bytes.NewReader(info.OutputMessageType))
	if err != nil {
		return task.TaskDefinition{}, fmt.Errorf("output schema: %w", err)
	}
	return task.TaskDefinition{
		Name:             info.Name,
		Description:      info.Description,
		InputMessageType: messagetype.MessageTypeFromSerializableType(inputType),
		OutputType:       outputType,
	}, nil
}

// remoteParticleAssociations rewraps the wire DTO into the opaque-ID shape
// the particle runtime consumes. The install id flows through as a
// particle.ID without parsing — in cloud mode the mesh holds no key for
// decoding it.
func remoteParticleAssociations(infos []*remotestore.ParticleAgentAssociationInfo) []*particle.Association {
	out := make([]*particle.Association, 0, len(infos))
	for _, info := range infos {
		var filter *configuration.InstalledParticleToolFilterSpec
		switch info.FilterType {
		case configuration.InstalledParticleToolFilterTypeList:
			filter = &configuration.InstalledParticleToolFilterSpec{
				FilterType: configuration.InstalledParticleToolFilterTypeList,
				ToolList:   info.ToolNames,
			}
		case configuration.InstalledParticleToolFilterTypePattern:
			filter = &configuration.InstalledParticleToolFilterSpec{
				FilterType:  configuration.InstalledParticleToolFilterTypePattern,
				ToolPattern: info.ToolNamePattern,
			}
		}
		out = append(out, &particle.Association{
			InstalledParticleID: particle.ID(info.InstalledParticleID),
			ToolFilter:          filter,
			KVScope:             info.KVScope,
		})
	}
	return out
}

type mcpConnectionAssociationSelector struct {
	assoc *remotestore.McpConnectionAssociationInfo
}

func (m *mcpConnectionAssociationSelector) ConnectionID() string {
	return m.assoc.McpConnectionID
}

func (m *mcpConnectionAssociationSelector) SelectTools(tools []*mcp.ToolDefinition) []*mcp.ToolDefinition {
	switch m.assoc.FilterType {
	case configuration.McpConnectionToolFilterTypeNone:
		return tools
	case configuration.McpConnectionToolFilterTypeList:
		filtered := make([]*mcp.ToolDefinition, 0, len(m.assoc.ToolNames))
		for _, tool := range tools {
			if slices.Contains(m.assoc.ToolNames, tool.Name) {
				filtered = append(filtered, tool)
			}
		}
		return filtered
	case configuration.McpConnectionToolFilterTypePattern:
		pattern, err := regexp.Compile(m.assoc.ToolNamePattern)
		if err != nil {
			return nil
		}
		filtered := make([]*mcp.ToolDefinition, 0, len(tools))
		for _, tool := range tools {
			if pattern.MatchString(tool.Name) {
				filtered = append(filtered, tool)
			}
		}
		return filtered
	default:
		return nil
	}
}
