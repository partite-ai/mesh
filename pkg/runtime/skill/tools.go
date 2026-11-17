package skill

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// URLScheme is the scheme of the skill tools. Their URLs name the agent the
// tools belong to, since two agents of a mesh can each have a skill with the
// same name:
//
//	skill://{agent_key}/load_skill
//	skill://{agent_key}/read_skill_file
const URLScheme = "skill"

// The arguments of the skill tools.
const (
	nameParameter = "name"
	pathParameter = "path"
)

func toolURL(agentKey string, toolName string) *url.URL {
	return &url.URL{Scheme: URLScheme, Host: agentKey, Path: "/" + toolName}
}

// ToolDescriber says what skill tool a skill:// URL calls, as boundary rules
// see it, and what input it takes. The skill it reads is its name argument.
// skillsByAgent are the skills of a mesh's agents, by agent key; the mesh
// fills it in as it is built.
func ToolDescriber(skillsByAgent map[string][]Skill) boundary.ToolDescriber {
	return toolDescriber{skillsByAgent: skillsByAgent}
}

type toolDescriber struct {
	skillsByAgent map[string][]Skill
}

func (toolDescriber) DescribeTool(toolURL *url.URL) (boundary.Tool, error) {
	return boundary.SkillTool(strings.TrimPrefix(toolURL.Path, "/")), nil
}

func (d toolDescriber) PrepareToolInput(_ context.Context, _ conversation.Conversation, toolURL *url.URL) (boundary.ToolInputFetch, error) {
	provider := NewContextProvider(toolURL.Host, d.skillsByAgent[toolURL.Host])
	name := strings.TrimPrefix(toolURL.Path, "/")
	for _, def := range provider.toolDefinitions() {
		if def.Name == name {
			return boundary.FixedToolInput(def.MessageType), nil
		}
	}
	return nil, fmt.Errorf("no skill tool %q", name)
}

// ContextProvider gives one agent its skills: a section of the system prompt
// that lists them, and the tools that load them. Each tool takes the name of
// one of the agent's skills.
//
// agentKey names the agent in the tool URLs. It is the key the agent's skills
// are given to the ToolHandler under.
type ContextProvider struct {
	agentKey   string
	skills     []Skill
	skillNames []string
}

func NewContextProvider(agentKey string, skills []Skill) ContextProvider {
	names := make([]string, 0, len(skills))
	for _, s := range skills {
		names = append(names, s.Name)
	}
	return ContextProvider{agentKey: agentKey, skills: skills, skillNames: names}
}

func (p ContextProvider) prepareContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	var parts []model.MessagePart
	if part := InstructionsPart(p.skills); part != nil {
		parts = []model.MessagePart{part}
	}
	return agentcontext.Static{Tools: p.toolDefinitions(), Parts: parts}, nil
}

// PrepareAllowedContext gives the skills allowed reports true for: their list
// and the tools that load them. What a refused skill would bring, its place in
// the list and its name in the tools, is left out with it.
func (p ContextProvider) PrepareAllowedContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, allowed func(boundary.Provided) bool) (agentcontext.Context, error) {
	var kept []Skill
	for _, s := range p.skills {
		if allowed(boundary.Skill{ID: s.ID, Name: s.Name}) {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		return agentcontext.Static{}, nil
	}
	return NewContextProvider(p.agentKey, kept).prepareContext(ctx, convo, requestID)
}

func (p ContextProvider) toolDefinitions() []*externaltool.Definition {
	return []*externaltool.Definition{
		{
			URL:         toolURL(p.agentKey, LoadSkillToolName),
			Name:        LoadSkillToolName,
			Description: "Read the instructions of one of your skills, and the list of its files.",
			MessageType: loadSkillType{skillNames: p.skillNames},
		},
		{
			URL:         toolURL(p.agentKey, ReadSkillFileToolName),
			Name:        ReadSkillFileToolName,
			Description: "Read one file of one of your skills.",
			MessageType: readSkillFileType{skillNames: p.skillNames},
		},
	}
}

// loadSkillType is the input of load_skill.
type loadSkillType struct {
	skillNames []string
}

var _ messagetype.MessageType = loadSkillType{}

func (t loadSkillType) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			nameParameter: skillNameSchema(t.skillNames),
		},
		"required":             []any{nameParameter},
		"additionalProperties": false,
	}
}

func (t loadSkillType) Validate(args serializable.VMap) error {
	return validateSkillName(args, t.skillNames)
}

// readSkillFileType is the input of read_skill_file.
type readSkillFileType struct {
	skillNames []string
}

var _ messagetype.MessageType = readSkillFileType{}

func (t readSkillFileType) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			nameParameter: skillNameSchema(t.skillNames),
			pathParameter: map[string]any{
				"type":        "string",
				"description": "The path of the file within the skill, as load_skill listed it.",
			},
		},
		"required":             []any{nameParameter, pathParameter},
		"additionalProperties": false,
	}
}

func (t readSkillFileType) Validate(args serializable.VMap) error {
	if err := validateSkillName(args, t.skillNames); err != nil {
		return err
	}
	_, err := readStringArgument(args, pathParameter)
	return err
}

// validateSkillName checks that args name one of skillNames, the skills the
// agent was given. A skill the agent wasn't given can't be read, even by
// name.
func validateSkillName(args serializable.VMap, skillNames []string) error {
	name, err := readStringArgument(args, nameParameter)
	if err != nil {
		return err
	}
	if !slices.Contains(skillNames, name) {
		return fmt.Errorf("you have no skill named %q", name)
	}
	return nil
}

func skillNameSchema(skillNames []string) map[string]any {
	enum := make([]any, 0, len(skillNames))
	for _, name := range skillNames {
		enum = append(enum, name)
	}
	return map[string]any{
		"type":        "string",
		"enum":        enum,
		"description": "The name of the skill.",
	}
}

// ToolHandler answers calls to the skill tools. It holds the skills of every
// agent of the mesh, by agent key, so a call made in a later turn finds the
// skill it names among the skills of the agent that made it. It reads a file's
// content from the FileReader when the agent asks for it.
type ToolHandler struct {
	skillsByAgent map[string]map[string]Skill
	files         FileReader
}

func NewToolHandler(skillsByAgent map[string][]Skill, files FileReader) ToolHandler {
	byAgent := make(map[string]map[string]Skill, len(skillsByAgent))
	for agentKey, skills := range skillsByAgent {
		byName := make(map[string]Skill, len(skills))
		for _, s := range skills {
			byName[s.Name] = s
		}
		byAgent[agentKey] = byName
	}
	return ToolHandler{skillsByAgent: byAgent, files: files}
}

var _ externaltool.ToolExecutor = ToolHandler{}

func (h ToolHandler) ResumeToolRequest(context.Context, *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return nil, externaltool.ErrNeverSuspends
}

func (h ToolHandler) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	toolName := strings.TrimPrefix(req.ToolURL.Path, "/")

	skillName, err := readStringArgument(req.Input, nameParameter)
	if err != nil {
		return replyError(err.Error()), nil
	}
	s, ok := h.skillsByAgent[req.ToolURL.Host][skillName]
	if !ok {
		return replyError(fmt.Sprintf("There is no skill named %q.", skillName)), nil
	}

	switch toolName {
	case LoadSkillToolName:
		return replyText(loadedSkillText(s)), nil
	case ReadSkillFileToolName:
		filePath, err := readStringArgument(req.Input, pathParameter)
		if err != nil {
			return replyError(err.Error()), nil
		}
		filePath = cleanFilePath(filePath)
		content, size, found, err := h.files.ReadSkillFile(ctx, s.ID, filePath)
		if err != nil {
			return nil, fmt.Errorf("read file %q of skill %q: %w", filePath, s.Name, err)
		}
		if !found {
			return replyError(fmt.Sprintf("The skill %q has no file %q. %s", s.Name, filePath, fileListText(s))), nil
		}
		if int64(len(content)) < size {
			content += fmt.Sprintf("\n\n[This is the first %d KiB of %s, which is %d bytes. The rest can't be read.]", MaxFileSize>>10, filePath, size)
		}
		return replyText(content), nil
	default:
		return nil, fmt.Errorf("unknown skill tool %q in tool URL %q", toolName, req.ToolURL)
	}
}

// loadedSkillText is what load_skill returns: the skill's instructions, then
// the list of its files.
func loadedSkillText(s Skill) string {
	if len(s.FilePaths) == 0 {
		return s.Instructions
	}
	return s.Instructions + "\n\n" + fileListText(s)
}

func fileListText(s Skill) string {
	if len(s.FilePaths) == 0 {
		return "The skill has no files."
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "The skill's files, which you read with `%s`:", ReadSkillFileToolName)
	for _, p := range s.FilePaths {
		sb.WriteString("\n- " + p)
	}
	return sb.String()
}

// cleanFilePath turns a path the way instructions write it, such as
// "./reference/forms.md", into the way the skill stores it.
func cleanFilePath(p string) string {
	return strings.TrimPrefix(path.Clean("/"+p), "/")
}

func replyText(text string) externaltool.ToolRequest {
	return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{
		Output: []any{serializable.VString(text)},
	})
}

func replyError(message string) externaltool.ToolRequest {
	return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{
		Output:  []any{serializable.VString(message)},
		IsError: true,
	})
}

func readStringArgument(args serializable.VMap, name string) (string, error) {
	if args == nil {
		return "", fmt.Errorf("missing %s", name)
	}
	value, ok := args.Get(name)
	if !ok {
		return "", fmt.Errorf("missing %s", name)
	}
	text, ok := value.(serializable.VString)
	if !ok {
		return "", fmt.Errorf("%s is not a string", name)
	}
	return string(text), nil
}
