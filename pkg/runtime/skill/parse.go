package skill

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	// SkillFileName is the file of a skill folder that holds its declared
	// name, description and instructions.
	SkillFileName = "SKILL.md"

	maxNameLength        = 64
	maxDescriptionLength = 1024

	// MaxContentSize is the most a skill may hold, counting every file.
	MaxContentSize = 10 << 20
	// MaxFileSize is the most one file of a skill may hold. It is also the
	// most of a file an agent is given, for a file stored before there was
	// this limit.
	MaxFileSize = 256 << 10
)

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Definition is a skill as it was uploaded: the name, description and
// instructions read from its SKILL.md, and all of its files as they were
// written, SKILL.md among them.
type Definition struct {
	Name         string
	Description  string
	Instructions string
	Files        []File
}

// File is one file of a skill folder. Path is relative to the folder.
type File struct {
	Path    string
	Content string
}

// SourceFile is one uploaded file, at its path in the upload.
type SourceFile struct {
	Path    string
	Content []byte
}

// ParseArchive reads a skill from a zip of a skill folder, by the same rules
// as [ParseFiles].
func ParseArchive(data []byte) (Definition, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Definition{}, fmt.Errorf("read the skill zip: %w", err)
	}

	var files []SourceFile
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return Definition{}, fmt.Errorf("read %s: %w", f.Name, err)
		}
		content, err := io.ReadAll(io.LimitReader(rc, MaxContentSize-total+1))
		rc.Close()
		if err != nil {
			return Definition{}, fmt.Errorf("read %s: %w", f.Name, err)
		}
		total += int64(len(content))
		if total > MaxContentSize {
			return Definition{}, errTooLarge
		}
		files = append(files, SourceFile{Path: f.Name, Content: content})
	}
	return ParseFiles(files)
}

var errTooLarge = fmt.Errorf("the skill is larger than %d MiB", MaxContentSize>>20)

// ParseFiles reads a skill from the files of a skill folder. SKILL.md is at
// the root, or in the one folder at the root.
//
// A skill with a scripts folder is refused, since agents can't run scripts.
// So is a skill with a file that isn't UTF-8 text, and a skill larger than
// [MaxContentSize].
func ParseFiles(files []SourceFile) (Definition, error) {
	contents := make(map[string]string, len(files))
	var total int64
	for _, f := range files {
		if isArchiveClutter(f.Path) {
			continue
		}
		clean, err := CleanSourcePath(f.Path)
		if err != nil {
			return Definition{}, err
		}
		if _, ok := contents[clean]; ok {
			return Definition{}, fmt.Errorf("the skill has two files at %s", clean)
		}
		total += int64(len(f.Content))
		if total > MaxContentSize {
			return Definition{}, errTooLarge
		}
		if err := checkFile(clean, f.Content); err != nil {
			return Definition{}, err
		}
		contents[clean] = string(f.Content)
	}

	root, err := skillRoot(contents)
	if err != nil {
		return Definition{}, err
	}

	var d Definition
	for name, content := range contents {
		rel := strings.TrimPrefix(name, root)
		if rel == name && root != "" {
			return Definition{}, fmt.Errorf("%s is outside the skill folder %s", name, strings.TrimSuffix(root, "/"))
		}
		if isScript(rel) {
			return Definition{}, errScripts
		}
		if rel == SkillFileName {
			d.Name, d.Description, d.Instructions, err = parseSkillFile(content)
			if err != nil {
				return Definition{}, err
			}
		}
		d.Files = append(d.Files, File{Path: rel, Content: content})
	}
	slices.SortFunc(d.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })

	return d, nil
}

// ParseEdit reads the files an edit puts into a skill folder, by the same rules
// as [ParseFiles]. keptSize is the size of the files the edit keeps, so the
// folder it leaves is no larger than [MaxContentSize]. The paths are clean, and
// relative to the folder. The name, description and instructions are read when
// the edit puts SKILL.md.
func ParseEdit(put map[string][]byte, keptSize int64) (Definition, error) {
	total := keptSize
	var d Definition
	for p, content := range put {
		total += int64(len(content))
		if total > MaxContentSize {
			return Definition{}, errTooLarge
		}
		if err := checkFile(p, content); err != nil {
			return Definition{}, err
		}
		if isScript(p) {
			return Definition{}, errScripts
		}
		if p == SkillFileName {
			var err error
			d.Name, d.Description, d.Instructions, err = parseSkillFile(string(content))
			if err != nil {
				return Definition{}, err
			}
		}
		d.Files = append(d.Files, File{Path: p, Content: string(content)})
	}
	slices.SortFunc(d.Files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return d, nil
}

var errScripts = fmt.Errorf("the skill has a scripts folder; skills with scripts are not supported")

func isScript(rel string) bool {
	return rel == "scripts" || strings.HasPrefix(rel, "scripts/")
}

// checkFile refuses a file that is too large or isn't text.
func checkFile(p string, content []byte) error {
	if len(content) > MaxFileSize {
		return fmt.Errorf("%s is larger than %d KiB, the most a skill file may hold", p, MaxFileSize>>10)
	}
	if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
		return fmt.Errorf("%s is not a text file; skills can only hold text files", p)
	}
	return nil
}

// ReadFileStart reads at most the first MaxFileSize bytes of a file, cut
// back to the start of a character when the limit falls inside one.
func ReadFileStart(r io.Reader) (string, error) {
	content, err := io.ReadAll(io.LimitReader(r, MaxFileSize))
	if err != nil {
		return "", err
	}
	if len(content) == MaxFileSize {
		end := len(content)
		for end > 0 && !utf8.RuneStart(content[end-1]) {
			end--
		}
		// content[end-1] starts the last character; keep it if it is whole.
		if end > 0 && !utf8.FullRune(content[end-1:]) {
			content = content[:end-1]
		}
	}
	return string(content), nil
}

// CleanSourcePath is an uploaded path as the skill keeps it, such as
// "reference/forms.md" for "./reference/forms.md". A path that is empty,
// absolute, or reaches outside the folder is refused.
func CleanSourcePath(p string) (string, error) {
	clean := path.Clean(p)
	if p == "" || path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("the skill has an unsafe path %q", p)
	}
	return clean, nil
}

// skillRoot is the folder that holds SKILL.md, with a trailing slash, or ""
// when SKILL.md is at the root.
func skillRoot(contents map[string]string) (string, error) {
	if _, ok := contents[SkillFileName]; ok {
		return "", nil
	}
	var roots []string
	for name := range contents {
		if path.Base(name) == SkillFileName && strings.Count(name, "/") == 1 {
			roots = append(roots, path.Dir(name)+"/")
		}
	}
	switch len(roots) {
	case 0:
		return "", fmt.Errorf("the skill has no %s at its root or in a folder at its root", SkillFileName)
	case 1:
		return roots[0], nil
	default:
		slices.Sort(roots)
		return "", fmt.Errorf("the skill has more than one %s: in %s", SkillFileName, strings.Join(roots, ", "))
	}
}

// isArchiveClutter is true of the files an OS adds to a zip that are not part
// of what was zipped.
func isArchiveClutter(name string) bool {
	return strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store"
}

// parseSkillFile splits SKILL.md into the name and description from its front
// matter and the instructions after it.
func parseSkillFile(content string) (name, description, instructions string, err error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	rest, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		return "", "", "", fmt.Errorf("%s does not start with front matter between --- lines", SkillFileName)
	}
	frontMatter, body, ok := strings.Cut(rest, "\n---")
	if !ok {
		return "", "", "", fmt.Errorf("%s has no --- line to end its front matter", SkillFileName)
	}
	// The closing --- ends at the end of its line.
	if line, after, _ := strings.Cut(body, "\n"); strings.TrimSpace(line) == "" {
		body = after
	} else {
		return "", "", "", fmt.Errorf("%s has no --- line to end its front matter", SkillFileName)
	}

	var fields struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(frontMatter), &fields); err != nil {
		return "", "", "", fmt.Errorf("read the front matter of %s: %w", SkillFileName, err)
	}

	name = strings.TrimSpace(fields.Name)
	description = strings.TrimSpace(fields.Description)
	if name == "" {
		return "", "", "", fmt.Errorf("the front matter of %s has no name", SkillFileName)
	}
	if err := ValidateName(name); err != nil {
		return "", "", "", err
	}
	if description == "" {
		return "", "", "", fmt.Errorf("the front matter of %s has no description", SkillFileName)
	}
	if len(description) > maxDescriptionLength {
		return "", "", "", fmt.Errorf("the skill description is longer than %d characters", maxDescriptionLength)
	}

	instructions = strings.TrimSpace(body)
	if instructions == "" {
		return "", "", "", fmt.Errorf("%s has no instructions after its front matter", SkillFileName)
	}
	return name, description, instructions, nil
}

// ValidateName checks the name a SKILL.md declares: at most 64 lowercase
// letters, digits and hyphens, with no hyphen at either end and no two hyphens
// in a row.
func ValidateName(name string) error {
	if name == "" {
		return fmt.Errorf("a skill name can't be empty")
	}
	if len(name) > maxNameLength {
		return fmt.Errorf("the skill name %q is longer than %d characters", name, maxNameLength)
	}
	if !namePattern.MatchString(name) {
		return fmt.Errorf("the skill name %q may only use lowercase letters, digits and single hyphens between them", name)
	}
	return nil
}
