package skill

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/binding"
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

func (p ContextProvider) GetAgentToolDefinitions(context.Context, conversation.Conversation, conversation.Request) ([]*externaltool.Definition, error) {
	return []*externaltool.Definition{
		{
			URL:         toolURL(p.agentKey, LoadSkillToolName),
			Name:        LoadSkillToolName,
			Description: "Read the instructions of one of your skills, and the list of its files.",
			MessageType: loadSkillType{skillNames: p.skillNames},
			Enabled:     binding.Const(true),
		},
		{
			URL:         toolURL(p.agentKey, ReadSkillFileToolName),
			Name:        ReadSkillFileToolName,
			Description: "Read one file of one of your skills.",
			MessageType: readSkillFileType{skillNames: p.skillNames},
			Enabled:     binding.Const(true),
		},
	}, nil
}

// GetAgentContextParts lists the skills in the system prompt.
func (p ContextProvider) GetAgentContextParts(context.Context, conversation.Conversation, conversation.Request, serializable.Value) ([]model.MessagePart, error) {
	part := InstructionsPart(p.skills)
	if part == nil {
		return nil, nil
	}
	return []model.MessagePart{part}, nil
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

func (loadSkillType) Validate(args serializable.VMap) error {
	_, err := readStringArgument(args, nameParameter)
	return err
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

func (readSkillFileType) Validate(args serializable.VMap) error {
	if _, err := readStringArgument(args, nameParameter); err != nil {
		return err
	}
	_, err := readStringArgument(args, pathParameter)
	return err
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

func (h ToolHandler) HandleToolRequest(ctx context.Context, req *externaltool.CallRequest) error {
	toolName := strings.TrimPrefix(req.ToolURL.Path, "/")

	skillName, err := readStringArgument(req.Input, nameParameter)
	if err != nil {
		return replyError(req, err.Error())
	}
	s, ok := h.skillsByAgent[req.ToolURL.Host][skillName]
	if !ok {
		return replyError(req, fmt.Sprintf("There is no skill named %q.", skillName))
	}

	switch toolName {
	case LoadSkillToolName:
		return replyText(req, loadedSkillText(s))
	case ReadSkillFileToolName:
		filePath, err := readStringArgument(req.Input, pathParameter)
		if err != nil {
			return replyError(req, err.Error())
		}
		filePath = cleanFilePath(filePath)
		content, found, err := h.files.ReadSkillFile(ctx, s.ID, filePath)
		if err != nil {
			return fmt.Errorf("read file %q of skill %q: %w", filePath, s.Name, err)
		}
		if !found {
			return replyError(req, fmt.Sprintf("The skill %q has no file %q. %s", s.Name, filePath, fileListText(s)))
		}
		return replyText(req, content)
	default:
		return fmt.Errorf("unknown skill tool %q in tool URL %q", toolName, req.ToolURL)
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

func replyText(req *externaltool.CallRequest, text string) error {
	return req.Replier.Reply(&externaltool.CallResponse{
		Output: []any{serializable.VString(text)},
	})
}

func replyError(req *externaltool.CallRequest, message string) error {
	return req.Replier.Reply(&externaltool.CallResponse{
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
