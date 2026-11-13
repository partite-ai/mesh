package boundary

import (
	"context"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
)

// The kinds of tool source, by where a tool comes from.
const (
	ToolSourceMCP            = "mcp"
	ToolSourceParticle       = "particle"
	ToolSourceClientTask     = "client_task"
	ToolSourceResourceReader = "resource_reader"
	ToolSourceSkill          = "skill"
	ToolSourceMemory         = "memory"
)

// The operations of memory tools.
const (
	MemoryOperationQuery  = "query"
	MemoryOperationWrite  = "write"
	MemoryOperationExpand = "expand"
)

// Provided is one thing an agent could be provided for a step: a Skill, a
// Tool, a MemorySearch or a ConversationHistory. Each has its own action,
// whose rules read it by its variable.
type Provided interface {
	providedAs() (Action, string)
}

// Skill is a skill an agent could be provided.
type Skill struct {
	ID   string `cel:"id" json:"id" doc:"The skill's ID."`
	Name string `cel:"name" json:"name" doc:"The skill's name."`
}

// ToolSource is where a tool comes from. ID and Name are those of the MCP
// connection, installed particle or memory interaction profile the tool
// comes from, and are empty for a tool with none behind it.
type ToolSource struct {
	Kind string `cel:"kind" json:"kind" doc:"What the tool comes from: mcp, particle, client_task, resource_reader, skill or memory." values:"mcp,particle,client_task,resource_reader,skill,memory"`
	ID   string `cel:"id" json:"id,omitempty" doc:"The ID of the MCP connection, installed particle or memory interaction profile the tool comes from, or empty when there is none."`
	Name string `cel:"name" json:"name,omitempty" doc:"The name of the MCP connection, installed particle or memory interaction profile the tool comes from, or empty when there is none."`
}

// MemoryToolDetails is what only a memory tool has.
type MemoryToolDetails struct {
	Operation string `cel:"operation" json:"operation" doc:"What the memory tool does: query, write or expand." values:"query,write,expand"`
}

// Tool is a tool an agent could be provided or called, as rules see it.
// Source is set for every tool. What only one kind of tool has is under the
// kind's name, set only for a tool of that kind.
type Tool struct {
	Name   string             `cel:"name" json:"name" doc:"The tool's name, as the agent sees it."`
	Source ToolSource         `cel:"source" json:"source" doc:"Where the tool comes from."`
	Memory *MemoryToolDetails `cel:"memory" json:"memory,omitempty" doc:"What only a memory tool has, set only when tool.source.kind is memory. Check that first, or with has(tool.memory)."`
}

// MemoryProfile is a memory interaction profile.
type MemoryProfile struct {
	ID   string `cel:"id" json:"id" doc:"The memory interaction profile's ID."`
	Name string `cel:"name" json:"name" doc:"The memory interaction profile's name."`
}

// MemorySearch is one search of a memory interaction profile, whose results are
// put in the agent's prompt.
type MemorySearch struct {
	Name    string        `cel:"name" json:"name" doc:"The search's name."`
	Profile MemoryProfile `cel:"profile" json:"profile" doc:"The memory interaction profile the search is from."`
}

// ConversationHistory is the history of the conversation a memory interaction
// profile puts into the agent's prompt.
type ConversationHistory struct {
	Profile MemoryProfile `cel:"profile" json:"profile" doc:"The memory interaction profile that asks for the history."`
}

func (Skill) providedAs() (Action, string)        { return SkillProvide, "skill" }
func (Tool) providedAs() (Action, string)         { return ToolProvide, "tool" }
func (MemorySearch) providedAs() (Action, string) { return MemorySearchProvide, "memory_search" }
func (ConversationHistory) providedAs() (Action, string) {
	return ConversationHistoryProvide, "conversation_history"
}

// MCPTool is the tool name of the MCP connection connectionID, named
// connectionName.
func MCPTool(connectionID, connectionName, name string) Tool {
	return Tool{Name: name, Source: ToolSource{Kind: ToolSourceMCP, ID: connectionID, Name: connectionName}}
}

// ParticleTool is the tool name of the installed particle particleID, named
// particleName.
func ParticleTool(particleID, particleName, name string) Tool {
	return Tool{Name: name, Source: ToolSource{Kind: ToolSourceParticle, ID: particleID, Name: particleName}}
}

// ClientTaskTool is the tool that starts the client task name.
func ClientTaskTool(name string) Tool {
	return Tool{Name: name, Source: ToolSource{Kind: ToolSourceClientTask}}
}

// The name of read_resource.
const resourceReaderName = "read_resource"

// ResourceReaderTool is read_resource, mesh's tool for reading a resource of
// the conversation.
func ResourceReaderTool() Tool {
	return Tool{Name: resourceReaderName, Source: ToolSource{Kind: ToolSourceResourceReader}}
}

// SkillTool is a tool that reads an agent's skills: load_skill or
// read_skill_file.
func SkillTool(name string) Tool {
	return Tool{Name: name, Source: ToolSource{Kind: ToolSourceSkill}}
}

// MemoryTool is the memory tool name, of operation. profile is nil for an
// expand tool, which reads around a record the agent was given.
func MemoryTool(profile *MemoryProfile, operation, name string) Tool {
	source := ToolSource{Kind: ToolSourceMemory}
	if profile != nil {
		source.ID, source.Name = profile.ID, profile.Name
	}
	return Tool{Name: name, Source: source, Memory: &MemoryToolDetails{Operation: operation}}
}

// ToolDescriber says what tool a URL of one scheme calls, as rules see it,
// and what input the tool takes. The URL is how the runtime routes a call, so
// it is read only by the package that made it, and never shown to rules.
//
// DescribeTool reads nothing. PrepareToolInput only reads, and the fetch it
// returns runs with no transaction open; the input is the whole input of the
// tool, as its source offers it, before modifications take any arguments out.
type ToolDescriber interface {
	DescribeTool(toolURL *url.URL) (Tool, error)
	PrepareToolInput(ctx context.Context, convo conversation.Conversation, toolURL *url.URL) (ToolInputFetch, error)
}

// ToolInputFetch reads the type of a tool's input.
type ToolInputFetch func(ctx context.Context) (messagetype.MessageType, error)

// FixedToolInput is the fetch of an input known without reading anything.
func FixedToolInput(input messagetype.MessageType) ToolInputFetch {
	return func(context.Context) (messagetype.MessageType, error) {
		return input, nil
	}
}
