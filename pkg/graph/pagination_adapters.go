package graph

import (
	"context"
	"strconv"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

type agentPaginatedQueryAdapter struct {
	q       configuration.AgentQueries
	orderBy model.AgentOrderBy
	order   model.Order
	query   optional.Optional[string]
}

func (a *agentPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllAgentsCount(ctx, a.query)
}

func (a *agentPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.Agent, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.AgentOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.AgentOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllAgents(ctx, op)
}

func (a *agentPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *agentPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.Agent, string]) *model.AgentEdge {
	return &model.AgentEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type agentVersionPaginatedQueryAdapter struct {
	q       configuration.AgentVersionQueries
	agentID configuration.AgentID
	order   model.Order
	query   optional.Optional[string]
}

func (a *agentVersionPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllAgentVersionsCount(ctx, a.agentID, a.query)
}

func (a *agentVersionPaginatedQueryAdapter) List(ctx context.Context, pp *common.OrderByDefaultPageParameters[int]) (common.PagedRowSet[configuration.AgentVersion, int], error) {
	return a.q.FindAllAgentVersions(ctx, a.agentID, pp, a.query)
}

func (a *agentVersionPaginatedQueryAdapter) CursorToPageInfo(cursor int) string {
	return strconv.Itoa(cursor)
}

func (a *agentVersionPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.AgentVersion, int]) *model.AgentVersionEdge {
	return &model.AgentVersionEdge{
		Node:   &row.Row,
		Cursor: strconv.Itoa(row.Cursor),
	}
}

type meshPaginatedQueryAdapter struct {
	q       configuration.MeshQueries
	order   model.Order
	orderBy model.MeshOrderBy
	query   optional.Optional[string]
}

func (a *meshPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllMeshesCount(ctx, a.query)
}

func (a *meshPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.Mesh, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.MeshOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.MeshOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllMeshes(ctx, op)
}

func (a *meshPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *meshPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.Mesh, string]) *model.MeshEdge {
	return &model.MeshEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type meshVersionPaginatedQueryAdapter struct {
	q      configuration.MeshVersionQueries
	order  model.Order
	meshID configuration.MeshID
	query  optional.Optional[string]
}

func (a *meshVersionPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllMeshVersionsCount(ctx, a.meshID, a.query)
}

func (a *meshVersionPaginatedQueryAdapter) List(ctx context.Context, pp *common.OrderByDefaultPageParameters[int]) (common.PagedRowSet[configuration.MeshVersion, int], error) {
	return a.q.FindAllMeshVersions(ctx, a.meshID, pp, a.query)
}

func (a *meshVersionPaginatedQueryAdapter) CursorToPageInfo(cursor int) string {
	return strconv.Itoa(cursor)
}

func (a *meshVersionPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.MeshVersion, int]) *model.MeshVersionEdge {
	return &model.MeshVersionEdge{
		Node:   &row.Row,
		Cursor: strconv.Itoa(row.Cursor),
	}
}

type mcpConnectionPaginatedQueryAdapter struct {
	q       configuration.McpConnectionQueries
	order   model.Order
	orderBy model.McpConnectionOrderBy
	query   optional.Optional[string]
}

func (a *mcpConnectionPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllMcpConnectionsCount(ctx, a.query)
}

func (a *mcpConnectionPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.McpConnection, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.McpConnectionOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.McpConnectionOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllMcpConnections(ctx, op)
}

func (a *mcpConnectionPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *mcpConnectionPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.McpConnection, string]) *model.McpConnectionEdge {
	return &model.McpConnectionEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type apiKeysPaginatedQueryAdapter struct {
	q       configuration.ApiKeyQueries
	order   model.Order
	orderBy model.APIKeyOrderBy
	query   optional.Optional[string]
}

func (a *apiKeysPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllApiKeysCount(ctx, a.query)
}

func (a *apiKeysPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.ApiKey, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.APIKeyOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.APIKeyOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllApiKeys(ctx, op)
}

func (a *apiKeysPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *apiKeysPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.ApiKey, string]) *model.APIKeyEdge {
	return &model.APIKeyEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type webhookDestinationsPaginatedQueryAdapter struct {
	q       configuration.WebhookDestinationQueries
	order   model.Order
	orderBy model.WebhookDestinationOrderBy
	query   optional.Optional[string]
}

func (a *webhookDestinationsPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllWebhookDestinationsCount(ctx, a.query)
}

func (a *webhookDestinationsPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.WebhookDestination, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.WebhookDestinationOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.WebhookDestinationOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllWebhookDestinations(ctx, op)
}

func (a *webhookDestinationsPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *webhookDestinationsPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.WebhookDestination, string]) *model.WebhookDestinationEdge {
	return &model.WebhookDestinationEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type modelProviderPaginatedQueryAdapter struct {
	q       configuration.ModelProviderQueries
	order   model.Order
	orderBy model.ModelProviderOrderBy
	query   optional.Optional[string]
}

func (a *modelProviderPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllModelProvidersCount(ctx, a.query)
}

func (a *modelProviderPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.ModelProvider, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.ModelProviderOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.ModelProviderOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllModelProviders(ctx, op)
}

func (a *modelProviderPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *modelProviderPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.ModelProvider, string]) *model.ModelProviderEdge {
	return &model.ModelProviderEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type modelProfileSummaryPaginatedQueryAdapter struct {
	q       configuration.ModelProfileQueries
	order   model.Order
	orderBy model.ModelProfileSummaryOrderBy
	query   optional.Optional[string]
}

func (a *modelProfileSummaryPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllModelProfileSummariesCount(ctx, a.query)
}

func (a *modelProfileSummaryPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.ModelProfileSummary, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.ModelProfileSortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.ModelProfileSummaryOrderByName:
		op.OrderBy = optional.Of(configuration.ModelProfileSortColumnName)
	}
	return a.q.FindAllModelProfileSummaries(ctx, op)
}

func (a *modelProfileSummaryPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *modelProfileSummaryPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.ModelProfileSummary, string]) *model.ModelProfileSummaryEdge {
	return &model.ModelProfileSummaryEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type modelSetPaginatedQueryAdapter struct {
	q       configuration.ModelSetQueries
	order   model.Order
	orderBy model.ModelSetOrderBy
	query   optional.Optional[string]
}

func (a *modelSetPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllModelSetsCount(ctx, a.query)
}

func (a *modelSetPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.ModelSet, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.ModelSetOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.ModelSetOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllModelSets(ctx, op)
}

func (a *modelSetPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *modelSetPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.ModelSet, string]) *model.ModelSetEdge {
	return &model.ModelSetEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type installedParticlePaginatedQueryAdapter struct {
	q       configuration.InstalledParticleQueries
	order   model.Order
	orderBy model.InstalledParticleOrderBy
	query   optional.Optional[string]
}

func (a *installedParticlePaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllInstalledParticlesCount(ctx, a.query)
}

func (a *installedParticlePaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.InstalledParticle, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.InstalledParticleOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.InstalledParticleOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllInstalledParticles(ctx, op)
}

func (a *installedParticlePaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *installedParticlePaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.InstalledParticle, string]) *model.InstalledParticleEdge {
	return &model.InstalledParticleEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type routePaginatedQueryAdapter struct {
	q       configuration.RouteQueries
	meshID  optional.Optional[configuration.MeshID]
	order   model.Order
	orderBy model.RouteOrderBy
	query   optional.Optional[string]
}

func (a *routePaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllCount(ctx, a.meshID, a.query)
}

func (a *routePaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.Route, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.RouteOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.RouteOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAll(ctx, a.meshID, op)
}

func (a *routePaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *routePaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.Route, string]) *model.RouteEdge {
	return &model.RouteEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type taskDefinitionPaginatedQueryAdapter struct {
	q       configuration.TaskDefinitionQueries
	order   model.Order
	orderBy model.ClientTaskDefinitionOrderBy
	query   optional.Optional[string]
}

func (a *taskDefinitionPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllTaskDefinitionsCount(ctx, a.query)
}

func (a *taskDefinitionPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.TaskDefinition, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.ClientTaskDefinitionOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.ClientTaskDefinitionOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllTaskDefinitions(ctx, op)
}

func (a *taskDefinitionPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *taskDefinitionPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.TaskDefinition, string]) *model.ClientTaskDefinitionEdge {
	return &model.ClientTaskDefinitionEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type skillPaginatedQueryAdapter struct {
	q       configuration.SkillQueries
	order   model.Order
	orderBy model.SkillOrderBy
	query   optional.Optional[string]
}

func (a *skillPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllSkillsCount(ctx, a.query)
}

func (a *skillPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.Skill, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.SkillOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.SkillOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllSkills(ctx, op)
}

func (a *skillPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *skillPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.Skill, string]) *model.SkillEdge {
	return &model.SkillEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type tracePaginatedQueryAdapter struct {
	q                  trace.TraceQueries
	orderBy            model.TraceOrderBy
	order              model.Order
	query              optional.Optional[string]
	meshID             optional.Optional[configuration.MeshID]
	meshVersionID      optional.Optional[configuration.MeshVersionID]
	createdAfter       optional.Optional[time.Time]
	createdBefore      optional.Optional[time.Time]
	requestIDs         optional.Optional[modelg.InValues]
	excludedRequestIDs optional.Optional[modelg.InValues]
}

func (c *tracePaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return c.q.FindAllTracesCount(ctx, c.query, c.meshID, c.meshVersionID, c.createdAfter, c.createdBefore, c.requestIDs, c.excludedRequestIDs)
}

func (c *tracePaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[trace.Trace, string], error) {
	op := &common.OrderByPageSearchParameters[string, trace.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  c.query,
	}

	switch c.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	op.OrderBy = optional.Of(trace.SortColumnCreatedAt)

	return c.q.FindAllTraces(ctx, op, c.meshID, c.meshVersionID, c.createdAfter, c.createdBefore, c.requestIDs, c.excludedRequestIDs)
}

func (c *tracePaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (c *tracePaginatedQueryAdapter) MakeEdge(row *common.PagedRow[trace.Trace, string]) *model.TraceEdge {
	return &model.TraceEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type workspacePaginatedQueryAdapter struct {
	q       configuration.WorkspaceQueries
	order   model.Order
	orderBy model.WorkspaceOrderBy
	query   optional.Optional[string]
}

func (a *workspacePaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllWorkspacesCount(ctx, a.query)
}

func (a *workspacePaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.Workspace, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.WorkspaceOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.WorkspaceOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllWorkspaces(ctx, op)
}

func (a *workspacePaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *workspacePaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.Workspace, string]) *model.WorkspaceEdge {
	return &model.WorkspaceEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type embeddingProfileSummaryPaginatedQueryAdapter struct {
	q       configuration.EmbeddingProfileQueries
	order   model.Order
	orderBy model.EmbeddingProfileSummaryOrderBy
	query   optional.Optional[string]
}

func (a *embeddingProfileSummaryPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllEmbeddingProfileSummariesCount(ctx, a.query)
}

func (a *embeddingProfileSummaryPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.EmbeddingProfileSummary, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.EmbeddingProfileSortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.EmbeddingProfileSummaryOrderByName:
		op.OrderBy = optional.Of(configuration.EmbeddingProfileSortColumnName)
	}
	return a.q.FindAllEmbeddingProfileSummaries(ctx, op)
}

func (a *embeddingProfileSummaryPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *embeddingProfileSummaryPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.EmbeddingProfileSummary, string]) *model.EmbeddingProfileSummaryEdge {
	return &model.EmbeddingProfileSummaryEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type memoryStorePaginatedQueryAdapter struct {
	q       configuration.MemoryStoreQueries
	order   model.Order
	orderBy model.MemoryStoreOrderBy
	query   optional.Optional[string]
}

func (a *memoryStorePaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllMemoryStoresCount(ctx, a.query)
}

func (a *memoryStorePaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.MemoryStore, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.MemoryStoreOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.MemoryStoreOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllMemoryStores(ctx, op)
}

func (a *memoryStorePaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *memoryStorePaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.MemoryStore, string]) *model.MemoryStoreEdge {
	return &model.MemoryStoreEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type memoryInteractionProfilePaginatedQueryAdapter struct {
	q       configuration.MemoryInteractionProfileQueries
	order   model.Order
	orderBy model.MemoryInteractionProfileOrderBy
	query   optional.Optional[string]
}

func (a *memoryInteractionProfilePaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllMemoryInteractionProfilesCount(ctx, a.query)
}

func (a *memoryInteractionProfilePaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.MemoryInteractionProfile, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.MemoryInteractionProfileOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.MemoryInteractionProfileOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllMemoryInteractionProfiles(ctx, op)
}

func (a *memoryInteractionProfilePaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *memoryInteractionProfilePaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.MemoryInteractionProfile, string]) *model.MemoryInteractionProfileEdge {
	return &model.MemoryInteractionProfileEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type accessPointsPaginatedQueryAdapter struct {
	q       configuration.AccessPointQueries
	order   model.Order
	orderBy model.AccessPointOrderBy
	query   optional.Optional[string]
}

func (a *accessPointsPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllAccessPointsCount(ctx, a.query)
}

func (a *accessPointsPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.AccessPoint, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.AccessPointOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.AccessPointOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllAccessPoints(ctx, op)
}

func (a *accessPointsPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *accessPointsPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.AccessPoint, string]) *model.AccessPointEdge {
	return &model.AccessPointEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}

type boundariesPaginatedQueryAdapter struct {
	q       configuration.BoundaryQueries
	order   model.Order
	orderBy model.BoundaryOrderBy
	query   optional.Optional[string]
}

func (a *boundariesPaginatedQueryAdapter) TotalCount(ctx context.Context) (int, error) {
	return a.q.FindAllBoundariesCount(ctx, a.query)
}

func (a *boundariesPaginatedQueryAdapter) List(ctx context.Context, pp *common.PageParameters[string]) (common.PagedRowSet[configuration.Boundary, string], error) {
	op := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
		Cursor: pp.Cursor,
		Limit:  pp.Limit,
		Query:  a.query,
	}

	switch a.order {
	case model.OrderAsc:
		op.Order = common.OrderAsc
	case model.OrderDesc:
		op.Order = common.OrderDesc
	}

	switch a.orderBy {
	case model.BoundaryOrderByCreatedAt:
		op.OrderBy = optional.Of(configuration.SortColumnCreatedAt)
	case model.BoundaryOrderByName:
		op.OrderBy = optional.Of(configuration.SortColumnName)
	}
	return a.q.FindAllBoundaries(ctx, op)
}

func (a *boundariesPaginatedQueryAdapter) CursorToPageInfo(cursor string) string {
	return cursor
}

func (a *boundariesPaginatedQueryAdapter) MakeEdge(row *common.PagedRow[configuration.Boundary, string]) *model.BoundaryEdge {
	return &model.BoundaryEdge{
		Node:   &row.Row,
		Cursor: row.Cursor,
	}
}
