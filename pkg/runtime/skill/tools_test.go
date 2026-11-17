package skill

import (
	"context"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool/externaltooltest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

var pdfForms = Skill{
	ID:           "skill-1",
	Name:         "pdf-forms",
	Description:  "Fill in PDF forms.",
	Instructions: "Read reference/fields.md first.",
	FilePaths:    []string{"reference/fields.md"},
}

// mapFileReader holds file content by skill ID, then path.
type mapFileReader map[string]map[string]string

func (m mapFileReader) ReadSkillFile(_ context.Context, skillID, path string) (string, int64, bool, error) {
	content, ok := m[skillID][path]
	return content, int64(len(content)), ok, nil
}

// cutFileReader reads the start of a file larger than an agent is given.
type cutFileReader struct{}

func (cutFileReader) ReadSkillFile(context.Context, string, string) (string, int64, bool, error) {
	return "Every field", 900 << 10, true, nil
}

var pdfFormsFiles = mapFileReader{"skill-1": {"reference/fields.md": "Every field has a name."}}

var haiku = Skill{
	ID:           "skill-2",
	Name:         "haiku",
	Description:  "Write haiku.",
	Instructions: "Five, seven, five.",
}

// callTool calls one skill tool and returns the text it replied with.
func callTool(t *testing.T, h ToolHandler, agentKey string, toolName string, args map[string]string) (string, bool) {
	t.Helper()
	props := make([]serializable.ObjectProperty, 0, len(args))
	for k, v := range args {
		props = append(props, serializable.ObjectProperty{Key: k, Value: serializable.VString(v)})
	}
	result, err := externaltooltest.Run(context.Background(), h, &externaltool.CallRequest{
		ToolURL: toolURL(agentKey, toolName),
		Input:   serializable.NewMap(props...),
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	response := result.Response
	if response == nil || len(response.Output) != 1 {
		t.Fatalf("response = %+v", response)
	}
	return string(response.Output[0].(serializable.VString)), response.IsError
}

func TestLoadSkill(t *testing.T) {
	h := NewToolHandler(map[string][]Skill{"poet": {pdfForms, haiku}}, pdfFormsFiles)

	text, isError := callTool(t, h, "poet", LoadSkillToolName, map[string]string{"name": "pdf-forms"})
	if isError {
		t.Fatalf("error reply: %s", text)
	}
	want := "Read reference/fields.md first.\n\nThe skill's files, which you read with `read_skill_file`:\n- reference/fields.md"
	if text != want {
		t.Errorf("text = %q, want %q", text, want)
	}

	text, _ = callTool(t, h, "poet", LoadSkillToolName, map[string]string{"name": "haiku"})
	if text != "Five, seven, five." {
		t.Errorf("text = %q", text)
	}
}

func TestLoadSkillWithUnknownName(t *testing.T) {
	h := NewToolHandler(map[string][]Skill{"poet": {pdfForms}}, pdfFormsFiles)
	text, isError := callTool(t, h, "poet", LoadSkillToolName, map[string]string{"name": "nope"})
	if !isError || !strings.Contains(text, `no skill named "nope"`) {
		t.Errorf("isError = %v, text = %q", isError, text)
	}
}

func TestReadSkillFile(t *testing.T) {
	h := NewToolHandler(map[string][]Skill{"poet": {pdfForms}}, pdfFormsFiles)
	for _, path := range []string{"reference/fields.md", "./reference/fields.md", "/reference/fields.md"} {
		text, isError := callTool(t, h, "poet", ReadSkillFileToolName, map[string]string{"name": "pdf-forms", "path": path})
		if isError || text != "Every field has a name." {
			t.Errorf("path %q: isError = %v, text = %q", path, isError, text)
		}
	}
}

// The start of a file too large to read whole says it was cut short, and how
// large the file is.
func TestReadSkillFileSaysAFileWasCutShort(t *testing.T) {
	h := NewToolHandler(map[string][]Skill{"poet": {pdfForms}}, cutFileReader{})
	text, isError := callTool(t, h, "poet", ReadSkillFileToolName, map[string]string{"name": "pdf-forms", "path": "reference/fields.md"})
	if isError || !strings.HasPrefix(text, "Every field\n\n[This is the first 256 KiB") || !strings.Contains(text, "921600 bytes") {
		t.Errorf("isError = %v, text = %q", isError, text)
	}
}

func TestReadSkillFileWithUnknownPath(t *testing.T) {
	h := NewToolHandler(map[string][]Skill{"poet": {pdfForms}}, pdfFormsFiles)
	text, isError := callTool(t, h, "poet", ReadSkillFileToolName, map[string]string{"name": "pdf-forms", "path": "missing.md"})
	if !isError || !strings.Contains(text, `has no file "missing.md"`) || !strings.Contains(text, "- reference/fields.md") {
		t.Errorf("isError = %v, text = %q", isError, text)
	}
}

func TestContextProviderOffersSkillNames(t *testing.T) {
	defs, err := toolDefinitionsOf(NewContextProvider("poet", []Skill{pdfForms, haiku}))
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 2 || defs[0].Name != LoadSkillToolName || defs[1].Name != ReadSkillFileToolName {
		t.Fatalf("defs = %+v", defs)
	}
	for _, def := range defs {
		if def.URL.Scheme != URLScheme {
			t.Errorf("%s URL = %s", def.Name, def.URL)
		}
		schema := def.MessageType.EncodeJSONSchema()
		enum := schema["properties"].(map[string]any)["name"].(map[string]any)["enum"].([]any)
		if len(enum) != 2 || enum[0] != "pdf-forms" || enum[1] != "haiku" {
			t.Errorf("%s name enum = %v", def.Name, enum)
		}
	}
}

type sectionEncoder struct {
	model.MessagePartEncoder
	sectionName, text string
}

func (e *sectionEncoder) EncodeSystemInstructionsPart(sectionName, text string) {
	e.sectionName, e.text = sectionName, text
}

func TestInstructionsPart(t *testing.T) {
	if InstructionsPart(nil) != nil {
		t.Error("want no part for an agent with no skills")
	}

	var enc sectionEncoder
	InstructionsPart([]Skill{pdfForms, haiku}).EncodeMessagePart(&enc)
	if enc.sectionName != "skill_instructions" {
		t.Errorf("section = %q", enc.sectionName)
	}
	for _, want := range []string{"`load_skill`", "`read_skill_file`", "- pdf-forms: Fill in PDF forms.", "- haiku: Write haiku."} {
		if !strings.Contains(enc.text, want) {
			t.Errorf("text has no %q:\n%s", want, enc.text)
		}
	}
}

func TestContextProviderListsSkills(t *testing.T) {
	parts, err := contextPartsOf(NewContextProvider("poet", []Skill{pdfForms, haiku}))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("got %d parts, want the skill list", len(parts))
	}
	var enc sectionEncoder
	parts[0].EncodeMessagePart(&enc)
	if enc.sectionName != "skill_instructions" {
		t.Errorf("section = %q", enc.sectionName)
	}

	parts, err = contextPartsOf(NewContextProvider("poet", nil))
	if err != nil || len(parts) != 0 {
		t.Errorf("an agent with no skills got %d parts, %v", len(parts), err)
	}
}

// Two agents of a mesh can each have a skill with the same name. A call finds
// the skill of the agent that made it.
func TestEachAgentFindsItsOwnSkillOfAName(t *testing.T) {
	theirHaiku := Skill{ID: "skill-3", Name: "haiku", Description: "Write haiku.", Instructions: "Seventeen syllables."}
	h := NewToolHandler(map[string][]Skill{"poet": {haiku}, "critic": {theirHaiku}}, pdfFormsFiles)

	if text, _ := callTool(t, h, "poet", LoadSkillToolName, map[string]string{"name": "haiku"}); text != "Five, seven, five." {
		t.Errorf("the poet loaded %q", text)
	}
	if text, _ := callTool(t, h, "critic", LoadSkillToolName, map[string]string{"name": "haiku"}); text != "Seventeen syllables." {
		t.Errorf("the critic loaded %q", text)
	}
	if text, isError := callTool(t, h, "critic", LoadSkillToolName, map[string]string{"name": "pdf-forms"}); !isError {
		t.Errorf("the critic loaded a skill it doesn't have: %q", text)
	}
}

func TestToolURLsNameTheAgent(t *testing.T) {
	defs, err := toolDefinitionsOf(NewContextProvider("cagv_1", []Skill{haiku}))
	if err != nil {
		t.Fatal(err)
	}
	for _, def := range defs {
		if def.URL.String() != "skill://cagv_1/"+def.Name {
			t.Errorf("%s URL = %s", def.Name, def.URL)
		}
	}
}

func TestDuplicateName(t *testing.T) {
	if name, ok := DuplicateName([]Skill{pdfForms, haiku}); ok {
		t.Errorf("found %q in skills with different names", name)
	}
	copied := haiku
	copied.ID = "skill-9"
	if name, ok := DuplicateName([]Skill{haiku, pdfForms, copied}); !ok || name != "haiku" {
		t.Errorf("DuplicateName = %q, %v", name, ok)
	}
}

// allowEverything allows everything provided.
func allowEverything(boundary.Provided) bool { return true }

func toolDefinitionsOf(p ContextProvider) ([]*externaltool.Definition, error) {
	c, err := p.PrepareAllowedContext(context.Background(), nil, "", allowEverything)
	if err != nil {
		return nil, err
	}
	return c.ToolDefinitions(context.Background())
}

func contextPartsOf(p ContextProvider) ([]model.MessagePart, error) {
	c, err := p.PrepareAllowedContext(context.Background(), nil, "", allowEverything)
	if err != nil {
		return nil, err
	}
	return c.ContextParts(context.Background(), nil)
}
