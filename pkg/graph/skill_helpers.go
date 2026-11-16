package graph

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/optional"
)

// readSkillSource reads a skill from an uploaded skill folder, given as a zip
// or as its files.
func readSkillSource(source model.SkillSource) (skill.Definition, error) {
	archive := source.Archive.Value()
	files := source.Files.Value()
	if (archive == nil) == (files == nil) {
		return skill.Definition{}, fmt.Errorf("give a skill folder as exactly one of archive and files")
	}

	if archive != nil {
		data, err := readSkillUpload(*archive)
		if err != nil {
			return skill.Definition{}, err
		}
		return skill.ParseArchive(data)
	}

	sourceFiles := make([]skill.SourceFile, 0, len(files))
	for _, f := range files {
		content, err := readSkillSourceFile(f)
		if err != nil {
			return skill.Definition{}, err
		}
		sourceFiles = append(sourceFiles, skill.SourceFile{Path: f.Path, Content: content})
	}
	return skill.ParseFiles(sourceFiles)
}

// readSkillSourceFile reads the content of one file of a skill folder, given as
// text or as an upload.
func readSkillSourceFile(f *model.SkillSourceFile) ([]byte, error) {
	text := f.Text.Value()
	upload := f.Upload.Value()
	if (text == nil) == (upload == nil) {
		return nil, fmt.Errorf("give the file %s as exactly one of text and upload", f.Path)
	}
	if text != nil {
		return []byte(*text), nil
	}
	data, err := readSkillUpload(*upload)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Path, err)
	}
	return data, nil
}

// readSkillUpload reads one upload of a skill, up to the most a skill may hold.
func readSkillUpload(upload graphql.Upload) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(upload.File, skill.MaxContentSize+1))
	if err != nil {
		return nil, fmt.Errorf("read upload: %w", err)
	}
	if len(data) > skill.MaxContentSize {
		return nil, fmt.Errorf("the upload is larger than %d MiB", skill.MaxContentSize>>20)
	}
	return data, nil
}

// replaceSkillFiles makes a skill's files the ones of the definition.
func (r *Resolver) replaceSkillFiles(ctx context.Context, skillID configuration.SkillID, d skill.Definition) error {
	if err := r.skillFileQueries.DeleteSkillFilesForSkill(ctx, skillID); err != nil {
		return err
	}
	for _, f := range d.Files {
		blobID, err := r.blobs.PutBytes(ctx, []byte(f.Content))
		if err != nil {
			return fmt.Errorf("store %s: %w", f.Path, err)
		}
		if _, err := r.skillFileQueries.CreateSkillFile(ctx, &configuration.SkillFileCreateParams{
			SkillID: skillID,
			Path:    f.Path,
			BlobID:  blobID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// skillInputError marks an error in an uploaded skill as the caller's to fix.
func skillInputError(err error) error {
	return perrors.Enhanced(err).WithCategory(perrors.ErrorCategoryValidation).WithUserMessage(err.Error())
}

// checkSkillNameFree checks that no skill has a name yet. A skill's own name
// is only shown to people, so any text will do; the agent knows the skill by
// the name its SKILL.md declares.
func (r *Resolver) checkSkillNameFree(ctx context.Context, name string) error {
	_, err := r.skillQueries.GetSkillByName(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return skillInputError(fmt.Errorf("a skill named %q already exists; give this one another name", name))
}

// checkDeclaredNameFreeOnAgents checks that a skill can declare a new name: no
// agent version that uses it has another skill that declares that name.
func (r *Resolver) checkDeclaredNameFreeOnAgents(ctx context.Context, s *configuration.Skill, declaredName string) error {
	others, err := r.skillQueries.FindSkillsSharingAgentVersionsWithDeclaredName(ctx, s.ID, declaredName)
	if err != nil {
		return err
	}
	if len(others) == 0 {
		return nil
	}
	return skillInputError(fmt.Errorf(
		"the skill %q can't declare the name %q: the skill %q declares it, and an agent uses both",
		s.Name, declaredName, others[0].Name))
}

// checkSkillsDeclareDifferentNames checks that the skills given to one agent
// version declare different names, since the agent picks a skill by the name
// it declares.
func (r *Resolver) checkSkillsDeclareDifferentNames(ctx context.Context, assocs []*model.NewSkillAgentAssociation) error {
	skillNameByDeclaredName := make(map[string]string, len(assocs))
	for _, assoc := range assocs {
		s, err := r.skillQueries.GetSkill(ctx, assoc.SkillID)
		if err != nil {
			return err
		}
		if other, ok := skillNameByDeclaredName[s.DeclaredName]; ok && other != s.Name {
			return skillInputError(fmt.Errorf(
				"the skills %q and %q both declare the name %q; an agent can use only one of them",
				other, s.Name, s.DeclaredName))
		}
		skillNameByDeclaredName[s.DeclaredName] = s.Name
	}
	return nil
}

// skillFolderEdit is an edit of some files of a skill, read from its input:
// the content of each path put, and the paths removed.
type skillFolderEdit struct {
	put    map[string][]byte
	remove map[string]bool
}

// readSkillFolderEdit reads the files of an edit and checks that it names each
// path once.
func readSkillFolderEdit(input model.EditSkillFiles) (skillFolderEdit, error) {
	edit := skillFolderEdit{put: make(map[string][]byte), remove: make(map[string]bool)}
	for _, f := range input.Put.Value() {
		p, err := skill.CleanSourcePath(f.Path)
		if err != nil {
			return edit, err
		}
		if _, ok := edit.put[p]; ok {
			return edit, fmt.Errorf("the file %s is put twice", p)
		}
		content, err := readSkillSourceFile(f)
		if err != nil {
			return edit, err
		}
		edit.put[p] = content
	}
	for _, raw := range input.Remove.Value() {
		p, err := skill.CleanSourcePath(raw)
		if err != nil {
			return edit, err
		}
		if _, ok := edit.put[p]; ok {
			return edit, fmt.Errorf("the file %s is both put and removed", p)
		}
		if p == skill.SkillFileName {
			return edit, fmt.Errorf("%s can't be removed", skill.SkillFileName)
		}
		edit.remove[p] = true
	}
	return edit, nil
}

// editSkillFiles applies an edit to the files of a skill. It builds the folder
// the edit leaves, checks it as it would an upload, and writes only the files
// that changed.
func (r *Resolver) editSkillFiles(ctx context.Context, current *configuration.Skill, edit skillFolderEdit) (*configuration.Skill, error) {
	existing, err := r.skillFileQueries.FindSkillFilesForSkill(ctx, current.ID)
	if err != nil {
		return nil, err
	}
	folder := make(map[string][]byte, len(existing)+len(edit.put))
	existingContent := make(map[string]string, len(existing))
	for _, f := range existing {
		content, err := r.blobs.ReadAll(ctx, f.BlobID)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f.Path, err)
		}
		folder[f.Path] = content
		existingContent[f.Path] = string(content)
	}
	for p := range edit.remove {
		if _, ok := folder[p]; !ok {
			return nil, skillInputError(fmt.Errorf("the skill %q has no file %s to remove", current.Name, p))
		}
		delete(folder, p)
	}
	for p, content := range edit.put {
		folder[p] = content
	}

	sourceFiles := make([]skill.SourceFile, 0, len(folder))
	for p, content := range folder {
		sourceFiles = append(sourceFiles, skill.SourceFile{Path: p, Content: content})
	}
	d, err := skill.ParseFiles(sourceFiles)
	if err != nil {
		return nil, skillInputError(err)
	}

	updated := current
	if _, ok := edit.put[skill.SkillFileName]; ok {
		if d.Name != current.DeclaredName {
			if err := r.checkDeclaredNameFreeOnAgents(ctx, current, d.Name); err != nil {
				return nil, err
			}
		}
		updated, err = r.skillQueries.UpdateSkill(ctx, current.ID, &configuration.SkillUpdateParams{
			DeclaredName: optional.Of(d.Name),
			Description:  optional.Of(d.Description),
			Instructions: optional.Of(d.Instructions),
		})
		if err != nil {
			return nil, err
		}
	}

	for _, f := range d.Files {
		if content, ok := existingContent[f.Path]; ok && content == f.Content {
			continue
		}
		blobID, err := r.blobs.PutBytes(ctx, []byte(f.Content))
		if err != nil {
			return nil, fmt.Errorf("store %s: %w", f.Path, err)
		}
		if err := r.skillFileQueries.UpsertSkillFile(ctx, current.ID, f.Path, blobID); err != nil {
			return nil, err
		}
	}
	for p := range edit.remove {
		if err := r.skillFileQueries.DeleteSkillFileByPath(ctx, current.ID, p); err != nil {
			return nil, err
		}
	}
	return updated, nil
}
