package boundary

import "net/url"

// The kinds of injection and of tool. A tool is injected on its own, except
// a skill's tools and a memory profile's, which come with the skill or
// profile.
const (
	KindSkill          = "skill"
	KindMemoryProfile  = "memory_profile"
	KindMCPTool        = "mcp_tool"
	KindParticleTool   = "particle_tool"
	KindTask           = "task"
	KindResourceReader = "resource_reader"
	KindSkillTool      = "skill_tool"
	KindMemoryTool     = "memory_tool"
)

// Skill is a skill an agent could be given.
type Skill struct {
	ID   string `cel:"id" json:"id" doc:"The skill's ID."`
	Name string `cel:"name" json:"name" doc:"The skill's name."`
}

// MemoryProfile is a memory interaction profile an agent could be given.
type MemoryProfile struct {
	ID   string `cel:"id" json:"id" doc:"The memory interaction profile's ID."`
	Name string `cel:"name" json:"name" doc:"The memory interaction profile's name."`
}

// MCPTool is a tool of an MCP connection.
type MCPTool struct {
	ConnectionID string `cel:"connection_id" json:"connection_id" doc:"The ID of the MCP connection that serves the tool."`
	Name         string `cel:"name" json:"name" doc:"The tool's name."`
}

// ParticleTool is a tool of an installed particle.
type ParticleTool struct {
	InstalledParticleID string `cel:"installed_particle_id" json:"installed_particle_id" doc:"The ID of the installed particle that serves the tool."`
	Name                string `cel:"name" json:"name" doc:"The tool's name."`
}

// Task is a task an agent can start, offered as a tool.
type Task struct {
	Name string `cel:"name" json:"name" doc:"The task's name."`
}

// ResourceReader is read_resource, mesh's tool for reading a resource of the
// conversation.
type ResourceReader struct{}

// SkillTool is a tool that reads an agent's skills: load_skill or
// read_skill_file. The skill it reads is its name argument.
type SkillTool struct {
	Name string `cel:"name" json:"name" doc:"The tool's name: load_skill or read_skill_file."`
}

// MemoryTool is a tool of a memory interaction profile, or one that reads
// around a record the agent was given.
type MemoryTool struct {
	ProfileID string `cel:"profile_id" json:"profile_id,omitempty" doc:"The ID of the memory interaction profile the tool is from, or empty for an expand tool."`
	Operation string `cel:"operation" json:"operation" doc:"What the tool does: query, write or expand."`
	Name      string `cel:"name" json:"name" doc:"The tool's name."`
}

// The name of read_resource.
const resourceReaderName = "read_resource"

// Injection is something an agent could be given for a step. Kind, ID and
// Name are common to every kind, so a rule can be written across them; the
// field of the injection's kind holds the rest, and the others are empty.
// Make one with the Injection method of a skill, a memory profile or a tool.
type Injection struct {
	Kind           string         `cel:"kind" json:"kind" doc:"What is injected: skill, memory_profile, mcp_tool, particle_tool, task or resource_reader."`
	ID             string         `cel:"id" json:"id" doc:"The ID of what is injected. A tool's is what serves it and its name, such as the MCP connection's ID and the tool's name."`
	Name           string         `cel:"name" json:"name" doc:"The name of what is injected."`
	Skill          Skill          `cel:"skill" json:"skill" doc:"The skill, when one is injected."`
	MemoryProfile  MemoryProfile  `cel:"memory_profile" json:"memory_profile" doc:"The memory interaction profile, when one is injected."`
	MCPTool        MCPTool        `cel:"mcp_tool" json:"mcp_tool" doc:"The MCP tool, when one is injected."`
	ParticleTool   ParticleTool   `cel:"particle_tool" json:"particle_tool" doc:"The particle tool, when one is injected."`
	Task           Task           `cel:"task" json:"task" doc:"The task, when one is injected."`
	ResourceReader ResourceReader `cel:"resource_reader" json:"resource_reader" doc:"read_resource, when it is injected."`
}

func (s Skill) Injection() Injection {
	return Injection{Kind: KindSkill, ID: s.ID, Name: s.Name, Skill: s}
}

func (p MemoryProfile) Injection() Injection {
	return Injection{Kind: KindMemoryProfile, ID: p.ID, Name: p.Name, MemoryProfile: p}
}

func (t MCPTool) Injection() Injection {
	return Injection{Kind: KindMCPTool, ID: t.ConnectionID + "/" + t.Name, Name: t.Name, MCPTool: t}
}

func (t ParticleTool) Injection() Injection {
	return Injection{Kind: KindParticleTool, ID: t.InstalledParticleID + "/" + t.Name, Name: t.Name, ParticleTool: t}
}

func (t Task) Injection() Injection {
	return Injection{Kind: KindTask, ID: t.Name, Name: t.Name, Task: t}
}

func (r ResourceReader) Injection() Injection {
	return Injection{Kind: KindResourceReader, ID: resourceReaderName, Name: resourceReaderName, ResourceReader: r}
}

// Tool is a tool an agent called. Kind and Name are common to every kind; the
// field of the tool's kind holds the rest, and the others are empty. Make one
// with the Tool method of a tool.
type Tool struct {
	Kind           string         `cel:"kind" json:"kind" doc:"What the tool is: mcp_tool, particle_tool, task, resource_reader, skill_tool or memory_tool."`
	Name           string         `cel:"name" json:"name" doc:"The tool's name."`
	MCPTool        MCPTool        `cel:"mcp_tool" json:"mcp_tool" doc:"The MCP tool, when one was called."`
	ParticleTool   ParticleTool   `cel:"particle_tool" json:"particle_tool" doc:"The particle tool, when one was called."`
	Task           Task           `cel:"task" json:"task" doc:"The task, when one was started."`
	ResourceReader ResourceReader `cel:"resource_reader" json:"resource_reader" doc:"read_resource, when it was called."`
	SkillTool      SkillTool      `cel:"skill_tool" json:"skill_tool" doc:"The skill tool, when one was called."`
	MemoryTool     MemoryTool     `cel:"memory_tool" json:"memory_tool" doc:"The memory tool, when one was called."`
}

func (t MCPTool) Tool() Tool {
	return Tool{Kind: KindMCPTool, Name: t.Name, MCPTool: t}
}

func (t ParticleTool) Tool() Tool {
	return Tool{Kind: KindParticleTool, Name: t.Name, ParticleTool: t}
}

func (t Task) Tool() Tool {
	return Tool{Kind: KindTask, Name: t.Name, Task: t}
}

func (r ResourceReader) Tool() Tool {
	return Tool{Kind: KindResourceReader, Name: resourceReaderName, ResourceReader: r}
}

func (t SkillTool) Tool() Tool {
	return Tool{Kind: KindSkillTool, Name: t.Name, SkillTool: t}
}

func (t MemoryTool) Tool() Tool {
	return Tool{Kind: KindMemoryTool, Name: t.Name, MemoryTool: t}
}

// shown is the tool as a user is shown it: its kind, its name, and the
// object of its kind.
func (t Tool) shown() map[string]any {
	kinds := map[string]any{
		KindMCPTool:        t.MCPTool,
		KindParticleTool:   t.ParticleTool,
		KindTask:           t.Task,
		KindResourceReader: t.ResourceReader,
		KindSkillTool:      t.SkillTool,
		KindMemoryTool:     t.MemoryTool,
	}
	return map[string]any{"kind": t.Kind, "name": t.Name, t.Kind: kinds[t.Kind]}
}

// ToolDescriber says what tool a URL of one scheme calls, as rules see it.
// The URL is how the runtime routes a call, so it is read only by the package
// that made it, and never shown to rules.
type ToolDescriber func(toolURL *url.URL) (Tool, error)
