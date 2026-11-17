// Package skill gives agents skills: instructions an agent loads when a task
// calls for them, with the files those instructions refer to.
//
// The prompt lists the name and description of each skill an agent has. The
// agent loads the rest with two tools: load_skill reads a skill's instructions
// and read_skill_file reads one of its files.
package skill

import (
	"context"
	"fmt"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// Skill is the runtime view of a configured skill. It holds the paths of the
// skill's files but not their content, which is read when the agent asks for
// a file.
type Skill struct {
	// ID identifies the skill to the FileReader.
	ID string
	// Name is the name the skill's SKILL.md declares. The agent knows the
	// skill by it, so no two skills of one agent have the same Name.
	Name         string
	Description  string
	Instructions string
	FilePaths    []string
}

// DuplicateName is a name two of the skills share, if any do. An agent can't
// have two skills of one name, since it picks a skill by its name.
func DuplicateName(skills []Skill) (string, bool) {
	seen := make(map[string]bool, len(skills))
	for _, s := range skills {
		if seen[s.Name] {
			return s.Name, true
		}
		seen[s.Name] = true
	}
	return "", false
}

// A FileReader reads one file of a skill: at most its first MaxFileSize bytes,
// as ReadFileStart cuts them, and its size. found is false when the skill has
// no file at that path.
type FileReader interface {
	ReadSkillFile(ctx context.Context, skillID string, path string) (content string, size int64, found bool, err error)
}

// The names of the tools an agent with skills gets.
const (
	LoadSkillToolName     = "load_skill"
	ReadSkillFileToolName = "read_skill_file"
)

// InstructionsPart lists an agent's skills and says how to load them. It is a
// system instructions part, so it is put in the system prompt even though it
// comes from a context provider. It returns nil when the agent has no skills.
func InstructionsPart(skills []Skill) model.MessagePart {
	if len(skills) == 0 {
		return nil
	}

	var sb strings.Builder
	sb.WriteString("You have skills. A skill holds instructions for one kind of task, and sometimes files the instructions refer to.\n\n")
	fmt.Fprintf(&sb, "Before you start a task that a skill covers, call `%s` with the skill's name and follow the instructions it returns. ", LoadSkillToolName)
	fmt.Fprintf(&sb, "When the instructions refer to one of the skill's files, read it with `%s`.\n\n", ReadSkillFileToolName)
	sb.WriteString("Your skills:\n")
	for _, s := range skills {
		fmt.Fprintf(&sb, "- %s: %s\n", s.Name, s.Description)
	}

	return model.NewSystemInstructionsPart("skill_instructions", strings.TrimSuffix(sb.String(), "\n"))
}
