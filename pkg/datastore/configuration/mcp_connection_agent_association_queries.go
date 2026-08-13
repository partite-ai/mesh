package configuration

import (
	"context"
)

type McpConnectionAgentAssociationCreateParams struct {
	AgentID         AgentID
	McpConnectionID McpConnectionID
	ToolFilter      *McpConnectionToolFilterSpec
}

type McpConnectionAgentVersionAssociationCreateParams struct {
	AgentVersionID  AgentVersionID
	McpConnectionID McpConnectionID
	ToolFilter      *McpConnectionToolFilterSpec
}

func (q McpConnectionAgentAssociationQueries) CreateMcpConnectionAgentAssociation(ctx context.Context, params *McpConnectionAgentAssociationCreateParams) (*McpConnectionAgentAssociation, error) {
	agentVersion, err := q.copyLatestAgentVersion(ctx, params.AgentID)
	if err != nil {
		return nil, err
	}

	return q.createMcpConnectionAgentAssociationForAgentVersion(ctx, agentVersion.ID, &mcpConnectionAgentAssociationCreateParams{
		AgentVersionID:  agentVersion.ID,
		McpConnectionID: params.McpConnectionID,
		ToolFilter:      params.ToolFilter,
	})
}

func (q McpConnectionAgentAssociationQueries) CreateMcpConnectionAgentVersionAssociation(ctx context.Context, params *McpConnectionAgentVersionAssociationCreateParams) (*McpConnectionAgentAssociation, error) {
	return q.createMcpConnectionAgentAssociationForAgentVersion(ctx, params.AgentVersionID, &mcpConnectionAgentAssociationCreateParams{
		AgentVersionID:  params.AgentVersionID,
		McpConnectionID: params.McpConnectionID,
		ToolFilter:      params.ToolFilter,
	})
}

func (q McpConnectionAgentAssociationQueries) DeleteMcpConnectionAgentAssociation(ctx context.Context, agentID AgentID, mcpConnectionID McpConnectionID) error {
	agentVersion, err := q.copyLatestAgentVersion(ctx, agentID)
	if err != nil {
		return err
	}

	return q.deleteMcpConnectionAgentAssociationForAgentVersion(ctx, agentVersion.ID, mcpConnectionID)
}

func (q McpConnectionAgentAssociationQueries) DeleteMcpConnectionAgentVersionAssociation(ctx context.Context, agentVersionID AgentVersionID, mcpConnectionID McpConnectionID) error {
	return q.deleteMcpConnectionAgentAssociationForAgentVersion(ctx, agentVersionID, mcpConnectionID)
}
