package graph

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	runtimemodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func skillTestResolver(t *testing.T) *Resolver {
	t.Helper()
	r, txDB := subscriptionResolver(t)
	r.agentQueries = configuration.NewAgentQueries(txDB)
	r.agentVersionQueries = configuration.NewAgentVersionQueries(txDB)
	r.skillQueries = configuration.NewSkillQueries(txDB)
	r.skillAgentAssociationQueries = configuration.NewSkillAgentAssociationQueries(txDB)
	r.skillFileQueries = configuration.NewSkillFileQueries(txDB)
	return r
}

// newSkill is the input that creates a skill from a zip, under the name the
// skill declares.
func newSkill(t *testing.T, r *Resolver, files map[string]string) model.NewSkill {
	t.Helper()
	source := skillArchive(t, r, files)
	return model.NewSkill{Source: &source}
}

// skillArchive is a skill folder given as an upload of a zip.
func skillArchive(t *testing.T, r *Resolver, files map[string]string) model.SkillSource {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := pendingUpload(t, r, buf.Bytes())
	return model.SkillSource{ArchiveUpload: graphql.OmittableOf(&archive)}
}

// skillFileContents reads the files of a skill through the resolvers, by path.
func skillFileContents(ctx context.Context, t *testing.T, r *Resolver, s *configuration.Skill) map[string]string {
	t.Helper()
	files, err := r.Skill().Files(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	// A file in the blob store is read from its download URL, which this
	// server serves.
	mux := http.NewServeMux()
	transfersOf(t, r).Mount(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx = baseurl.WithBaseURL(ctx, base)

	contents := make(map[string]string, len(files))
	for _, f := range files {
		content, err := r.SkillFile().Content(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		download, err := r.SkillFile().DownloadURL(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if (content == nil) == (download == nil) {
			t.Fatalf("%s has content %v and download URL %v, want exactly one", f.Path, content, download)
		}
		if content == nil {
			resp, err := http.Get(*download)
			if err != nil {
				t.Fatal(err)
			}
			read, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("download %s: status %d, %v", f.Path, resp.StatusCode, err)
			}
			text := string(read)
			content = &text
		}
		if f.Size != int64(len(*content)) {
			t.Errorf("%s has size %d, want %d", f.Path, f.Size, len(*content))
		}
		contents[f.Path] = *content
	}
	return contents
}

func skillNamesOf(ctx context.Context, t *testing.T, r *Resolver, av *configuration.AgentVersion) []string {
	t.Helper()
	assocs, err := r.AgentVersion().Skills(ctx, av)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range assocs {
		s, err := r.SkillAgentAssociation().Skill(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, s.Name)
	}
	return names
}

func TestSkillLifecycle(t *testing.T) {
	r := skillTestResolver(t)
	m := r.Mutation()

	// The whole test runs in one transaction, as a request does. A statement
	// sqlite refuses fails alone and leaves the transaction open.
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	// Front matter beyond the name and description is kept, since SKILL.md is
	// stored as it was written.
	written := "---\nname: haiku\ndescription: Write haiku.\nlicense: MIT\n---\nFive, seven, five.\n"
	created, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{
		"haiku/SKILL.md":         written,
		"haiku/examples/pond.md": "An old silent pond",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "haiku" || created.Instructions != "Five, seven, five." {
		t.Fatalf("created = %+v", created)
	}
	if files := skillFileContents(ctx, t, r, created); len(files) != 2 || files["SKILL.md"] != written || files["examples/pond.md"] != "An old silent pond" {
		t.Fatalf("files of the created skill = %v", files)
	}

	if _, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{
		"SKILL.md": "---\nname: haiku\ndescription: Again.\n---\nbody\n",
	})); err == nil {
		t.Error("a second skill named haiku was created")
	}

	av, err := m.CreateAgent(ctx, model.NewAgent{
		Name:             "poet",
		TaskInstructions: "Write poems.",
		ModelComplexity:  runtimemodel.ComplexityMedium,
		InputMessageType: &serializable.TMap{},
		Skills:           graphql.OmittableOf([]*model.NewSkillAgentAssociation{{SkillID: created.ID}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if names := skillNamesOf(ctx, t, r, av); len(names) != 1 || names[0] != "haiku" {
		t.Fatalf("skills of the new agent = %v", names)
	}

	count, err := r.Skill().AgentUsageCount(ctx, created)
	if err != nil || count != 1 {
		t.Errorf("agentUsageCount = %d, %v", count, err)
	}

	// A new version made for another reason keeps the skill.
	identity := "A poet."
	av2, err := m.UpdateAgent(ctx, av.AgentID, model.UpdateAgent{Identity: graphql.OmittableOf(&identity)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if av2.ID == av.ID {
		t.Fatal("no new version was made")
	}
	if names := skillNamesOf(ctx, t, r, av2); len(names) != 1 || names[0] != "haiku" {
		t.Fatalf("skills of the new version = %v", names)
	}

	if _, err := m.DeleteSkills(ctx, []configuration.SkillID{created.ID}); err == nil {
		t.Error("a skill an agent uses was deleted")
	}

	// An upload over the skill changes it in place, given as files this
	// time. The file left out is deleted.
	skillText := "---\nname: haiku\ndescription: Write haiku about nature.\n---\nFive, seven, five syllables.\n"
	source := model.SkillSource{Files: graphql.OmittableOf([]*model.SkillSourceFile{
		putFile(t, r, "haiku/SKILL.md", skillText),
		putFile(t, r, "haiku/examples/frog.md", "A frog jumps in"),
	})}
	updated, err := m.UpdateSkill(ctx, created.ID, model.UpdateSkill{Source: graphql.OmittableOf(&source)})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != created.ID || updated.Description != "Write haiku about nature." {
		t.Errorf("updated = %+v", updated)
	}
	if files := skillFileContents(ctx, t, r, updated); len(files) != 2 || files["SKILL.md"] != skillText || files["examples/frog.md"] != "A frog jumps in" {
		t.Errorf("files of the updated skill = %v", files)
	}

	av3, err := m.UpdateAgent(ctx, av.AgentID, model.UpdateAgent{
		Skills: graphql.OmittableOf([]*model.NewSkillAgentAssociation{}),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if names := skillNamesOf(ctx, t, r, av3); len(names) != 0 {
		t.Fatalf("skills after removing them = %v", names)
	}

	// Older versions still use the skill, so it is kept until they are deleted.
	if _, err := m.DeleteSkills(ctx, []configuration.SkillID{created.ID}); err == nil {
		t.Error("a skill an older agent version uses was deleted")
	}
	if _, err := m.DeleteAgents(ctx, []configuration.AgentID{av.AgentID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DeleteSkills(ctx, []configuration.SkillID{created.ID}); err != nil {
		t.Errorf("delete an unused skill: %v", err)
	}
}

func TestASkillSourceIsAZipOrFilesButNotBoth(t *testing.T) {
	r := skillTestResolver(t)
	text := "---\nname: a\ndescription: b\n---\nbody\n"
	archive := pendingUpload(t, r, nil)
	file := pendingUpload(t, r, []byte(text))

	tests := []struct {
		name   string
		source model.SkillSource
	}{
		{"neither", model.SkillSource{}},
		{"both", model.SkillSource{
			ArchiveUpload: graphql.OmittableOf(&archive),
			Files:         graphql.OmittableOf([]*model.SkillSourceFile{{Path: "SKILL.md", ContentUpload: graphql.OmittableOf(&file)}}),
		}},
		{"a file with no content", model.SkillSource{
			Files: graphql.OmittableOf([]*model.SkillSourceFile{{Path: "SKILL.md"}}),
		}},
		{"a file with text and an upload", model.SkillSource{
			Files: graphql.OmittableOf([]*model.SkillSourceFile{{
				Path:          "SKILL.md",
				Text:          graphql.OmittableOf(&text),
				ContentUpload: graphql.OmittableOf(&file),
			}}),
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := r.readSkillSource(t.Context(), tt.source); err == nil || !strings.Contains(err.Error(), "exactly one") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

const haikuSkillFile = "---\nname: haiku\ndescription: Write haiku.\n---\nFive, seven, five.\n"

// Skills have names of their own, so two can come from folders that declare
// the same name. An agent can use only one of them, since it knows a skill by
// the name the skill declares.
func TestSkillsWithTheSameDeclaredName(t *testing.T) {
	r := skillTestResolver(t)
	m := r.Mutation()
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	haiku, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{"SKILL.md": haikuSkillFile, "pond.md": "An old silent pond"}))
	if err != nil {
		t.Fatal(err)
	}
	if haiku.Name != "haiku" || haiku.DeclaredName != "haiku" {
		t.Fatalf("haiku = %+v", haiku)
	}

	// The same folder again needs a name of its own.
	if _, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{"SKILL.md": haikuSkillFile})); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a second skill named haiku: err = %v", err)
	}
	acme := newSkill(t, r, map[string]string{"SKILL.md": haikuSkillFile})
	acmeName := "acme-haiku"
	acme.Name = graphql.OmittableOf(&acmeName)
	acmeHaiku, err := m.CreateSkill(ctx, acme)
	if err != nil {
		t.Fatal(err)
	}
	if acmeHaiku.Name != "acme-haiku" || acmeHaiku.DeclaredName != "haiku" {
		t.Errorf("acme-haiku = %+v", acmeHaiku)
	}

	// A skill's own name is free text. Only the declared name is held to the
	// rules of SKILL.md.
	displayName := "Acme Haiku (Classic)"
	display := newSkill(t, r, map[string]string{"SKILL.md": haikuSkillFile})
	display.Name = graphql.OmittableOf(&displayName)
	displayed, err := m.CreateSkill(ctx, display)
	if err != nil {
		t.Fatal(err)
	}
	if displayed.Name != displayName || displayed.DeclaredName != "haiku" {
		t.Errorf("%s = %+v", displayName, displayed)
	}

	// A copy has the content and files under a new name, and no agents.
	copied, err := m.CopySkill(ctx, haiku.ID, "haiku-draft")
	if err != nil {
		t.Fatal(err)
	}
	if copied.Name != "haiku-draft" || copied.DeclaredName != "haiku" || copied.Instructions != haiku.Instructions {
		t.Errorf("copy = %+v", copied)
	}
	if files := skillFileContents(ctx, t, r, copied); files["pond.md"] != "An old silent pond" {
		t.Errorf("files of the copy = %v", files)
	}
	if _, err := m.CopySkill(ctx, haiku.ID, "acme-haiku"); err == nil {
		t.Error("a copy took a name another skill has")
	}

	// An agent can't use two skills that declare one name.
	_, err = m.CreateAgent(ctx, model.NewAgent{
		Name:             "poet",
		TaskInstructions: "Write poems.",
		ModelComplexity:  runtimemodel.ComplexityMedium,
		InputMessageType: &serializable.TMap{},
		Skills: graphql.OmittableOf([]*model.NewSkillAgentAssociation{
			{SkillID: haiku.ID}, {SkillID: acmeHaiku.ID},
		}),
	})
	if err == nil || !strings.Contains(err.Error(), "both declare the name") {
		t.Errorf("an agent with two haiku skills: err = %v", err)
	}

	av, err := m.CreateAgent(ctx, model.NewAgent{
		Name:             "poet",
		TaskInstructions: "Write poems.",
		ModelComplexity:  runtimemodel.ComplexityMedium,
		InputMessageType: &serializable.TMap{},
		Skills:           graphql.OmittableOf([]*model.NewSkillAgentAssociation{{SkillID: haiku.ID}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpdateAgent(ctx, av.AgentID, model.UpdateAgent{
		Skills: graphql.OmittableOf([]*model.NewSkillAgentAssociation{{SkillID: haiku.ID}, {SkillID: copied.ID}}),
	}, nil); err == nil {
		t.Error("an agent was given a copy of a skill it has")
	}

	// A new folder can't make a skill declare a name another skill of the same
	// agent declares.
	forms, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{"SKILL.md": "---\nname: pdf-forms\ndescription: Fill in forms.\n---\nRead the form.\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpdateAgent(ctx, av.AgentID, model.UpdateAgent{
		Skills: graphql.OmittableOf([]*model.NewSkillAgentAssociation{{SkillID: haiku.ID}, {SkillID: forms.ID}}),
	}, nil); err != nil {
		t.Fatal(err)
	}
	clash := skillArchive(t, r, map[string]string{"SKILL.md": haikuSkillFile})
	if _, err := m.UpdateSkill(ctx, forms.ID, model.UpdateSkill{Source: graphql.OmittableOf(&clash)}); err == nil || !strings.Contains(err.Error(), "can't declare the name") {
		t.Errorf("pdf-forms declaring haiku: err = %v", err)
	}

	// Renaming keeps the content and the agents.
	newName := "haiku-classic"
	renamed, err := m.UpdateSkill(ctx, haiku.ID, model.UpdateSkill{Name: graphql.OmittableOf(&newName)})
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "haiku-classic" || renamed.DeclaredName != "haiku" {
		t.Errorf("renamed = %+v", renamed)
	}
	if count, err := r.Skill().AgentUsageCount(ctx, renamed); err != nil || count != 1 {
		t.Errorf("agents using the renamed skill = %d, %v", count, err)
	}
	taken := "acme-haiku"
	if _, err := m.UpdateSkill(ctx, haiku.ID, model.UpdateSkill{Name: graphql.OmittableOf(&taken)}); err == nil {
		t.Error("a skill was renamed to a name another skill has")
	}
}

// putFile is a file of a skill folder, given as an upload of content.
func putFile(t *testing.T, r *Resolver, path, content string) *model.SkillSourceFile {
	t.Helper()
	upload := pendingUpload(t, r, []byte(content))
	return &model.SkillSourceFile{Path: path, ContentUpload: graphql.OmittableOf(&upload)}
}

func editFiles(put []*model.SkillSourceFile, remove []string) model.EditSkillFiles {
	var input model.EditSkillFiles
	if put != nil {
		input.Put = graphql.OmittableOf(put)
	}
	if remove != nil {
		input.Remove = graphql.OmittableOf(remove)
	}
	return input
}

// An edit adds, replaces and removes some files and leaves the rest alone.
func TestEditSkillFiles(t *testing.T) {
	r := skillTestResolver(t)
	m := r.Mutation()
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	haiku, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{
		"haiku/SKILL.md":          haikuSkillFile,
		"haiku/examples/pond.md":  "An old silent pond",
		"haiku/examples/frog.md":  "A frog jumps in",
		"haiku/examples/still.md": "Untouched",
	}))
	if err != nil {
		t.Fatal(err)
	}
	before, err := r.Skill().Files(ctx, haiku)
	if err != nil {
		t.Fatal(err)
	}

	edited, err := m.EditSkillFiles(ctx, haiku.ID, editFiles([]*model.SkillSourceFile{
		putFile(t, r, "./examples/pond.md", "An old silent pond..."),
		putFile(t, r, "examples/splash.md", "Splash! Silence again."),
	}, []string{"examples/frog.md"}))
	if err != nil {
		t.Fatal(err)
	}
	files := skillFileContents(ctx, t, r, edited)
	want := map[string]string{
		"SKILL.md":           haikuSkillFile,
		"examples/pond.md":   "An old silent pond...",
		"examples/splash.md": "Splash! Silence again.",
		"examples/still.md":  "Untouched",
	}
	if len(files) != len(want) {
		t.Errorf("files = %v", files)
	}
	for p, content := range want {
		if files[p] != content {
			t.Errorf("%s = %q, want %q", p, files[p], content)
		}
	}
	if edited.Instructions != haiku.Instructions {
		t.Errorf("instructions changed without SKILL.md: %q", edited.Instructions)
	}

	// The file the edit didn't name wasn't written.
	after, err := r.Skill().Files(ctx, edited)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range before {
		for _, a := range after {
			if b.Path == "examples/still.md" && a.Path == b.Path && (a.ID != b.ID || !a.UpdatedAt.Equal(b.UpdatedAt)) {
				t.Errorf("the untouched file was written again: %+v, then %+v", b, a)
			}
		}
	}

	// Putting SKILL.md changes what the skill declares.
	newSkillFile := "---\nname: haiku\ndescription: Write haiku about nature.\n---\nFive, seven, five syllables.\n"
	edited, err = m.EditSkillFiles(ctx, haiku.ID, editFiles([]*model.SkillSourceFile{
		putFile(t, r, "SKILL.md", newSkillFile),
	}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if edited.Description != "Write haiku about nature." || edited.Instructions != "Five, seven, five syllables." {
		t.Errorf("after putting SKILL.md: %+v", edited)
	}
	if files := skillFileContents(ctx, t, r, edited); len(files) != 4 || files["SKILL.md"] != newSkillFile {
		t.Errorf("putting SKILL.md changed the other files: %v", files)
	}
}

func TestEditSkillFilesRefuses(t *testing.T) {
	r := skillTestResolver(t)
	m := r.Mutation()
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	haiku, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{"SKILL.md": haikuSkillFile, "pond.md": "An old silent pond"}))
	if err != nil {
		t.Fatal(err)
	}
	forms, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{"SKILL.md": "---\nname: pdf-forms\ndescription: Fill in forms.\n---\nRead the form.\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateAgent(ctx, model.NewAgent{
		Name:             "clerk",
		TaskInstructions: "File things.",
		ModelComplexity:  runtimemodel.ComplexityMedium,
		InputMessageType: &serializable.TMap{},
		Skills:           graphql.OmittableOf([]*model.NewSkillAgentAssociation{{SkillID: haiku.ID}, {SkillID: forms.ID}}),
	}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		input   model.EditSkillFiles
		wantErr string
	}{
		{"removing SKILL.md", editFiles(nil, []string{"SKILL.md"}), "can't be removed"},
		{"removing a missing file", editFiles(nil, []string{"missing.md"}), "no file missing.md"},
		{"putting a path twice", editFiles([]*model.SkillSourceFile{putFile(t, r, "a.md", "1"), putFile(t, r, "./a.md", "2")}, nil), "put twice"},
		{"putting and removing a path", editFiles([]*model.SkillSourceFile{putFile(t, r, "pond.md", "x")}, []string{"pond.md"}), "both put and removed"},
		{"a script", editFiles([]*model.SkillSourceFile{putFile(t, r, "scripts/run.sh", "echo hi")}, nil), "scripts are not supported"},
		{"a binary file", editFiles([]*model.SkillSourceFile{putFile(t, r, "logo.png", "\x89PNG\x00")}, nil), "not a text file"},
		{"an unsafe path", editFiles([]*model.SkillSourceFile{putFile(t, r, "../evil.md", "x")}, nil), "unsafe path"},
		{"a broken SKILL.md", editFiles([]*model.SkillSourceFile{putFile(t, r, "SKILL.md", "no front matter")}, nil), "front matter"},
		{"a declared name another skill of the agent has", editFiles([]*model.SkillSourceFile{
			putFile(t, r, "SKILL.md", "---\nname: pdf-forms\ndescription: d\n---\nbody\n"),
		}, nil), "can't declare the name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := m.EditSkillFiles(ctx, haiku.ID, tt.input)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("err = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}

	// Nothing a refused edit named was written.
	files := skillFileContents(ctx, t, r, haiku)
	if len(files) != 2 || files["SKILL.md"] != haikuSkillFile || files["pond.md"] != "An old silent pond" {
		t.Errorf("files after refused edits = %v", files)
	}
	if s, err := r.Query().Skill(ctx, haiku.ID); err != nil || s.DeclaredName != "haiku" {
		t.Errorf("skill after refused edits = %+v, %v", s, err)
	}
}

// Skill files larger than the database keeps are kept in the blob store. A
// copy of a skill gets its own copy of each file, so deleting the skill
// leaves the copy whole. Deleting a skill, or giving a file new content,
// queues the old content for the cleanup.
func TestSkillFilesInTheBlobStore(t *testing.T) {
	r := skillTestResolver(t)
	m := r.Mutation()
	blobBackend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobBackend.Close() })
	useBlobBackend(r, blobBackend, 8)
	queue := configuration.NewBlobQueries(r.db)

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	queued := func() int {
		t.Helper()
		pending, err := queue.FindPendingDeletes(ctx, time.Now().Add(time.Hour), 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(pending)
	}

	haiku, err := m.CreateSkill(ctx, newSkill(t, r, map[string]string{"SKILL.md": haikuSkillFile, "pond.md": "An old silent pond"}))
	if err != nil {
		t.Fatal(err)
	}
	copied, err := m.CopySkill(ctx, haiku.ID, "haiku-draft")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.DeleteSkills(ctx, []common.EntityID[configuration.Skill]{haiku.ID}); err != nil {
		t.Fatal(err)
	}
	if got := queued(); got != 2 {
		t.Errorf("deleting the skill queued %d files, want its 2", got)
	}
	if files := skillFileContents(ctx, t, r, copied); files["pond.md"] != "An old silent pond" || files["SKILL.md"] != haikuSkillFile {
		t.Errorf("files of the copy = %v", files)
	}

	edited, err := m.EditSkillFiles(ctx, copied.ID, editFiles([]*model.SkillSourceFile{putFile(t, r, "pond.md", "A frog jumps in")}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := queued(); got != 3 {
		t.Errorf("after an edit %d files are queued, want the replaced file too", got)
	}
	if files := skillFileContents(ctx, t, r, edited); files["pond.md"] != "A frog jumps in" || files["SKILL.md"] != haikuSkillFile {
		t.Errorf("files after the edit = %v", files)
	}
}

// An edit counts the files it keeps toward the most a skill may hold, but not
// the files it replaces or removes.
func TestAnEditCountsTheFilesItKeeps(t *testing.T) {
	r := skillTestResolver(t)
	m := r.Mutation()
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	// Whole files up to the most a skill may hold, less one byte.
	files := map[string]string{"SKILL.md": haikuSkillFile}
	room := skill.MaxContentSize - len(haikuSkillFile) - 1
	for i := 0; room > 0; i++ {
		size := min(room, skill.MaxFileSize)
		files[fmt.Sprintf("part%d.md", i)] = strings.Repeat("a", size)
		room -= size
	}
	created, err := m.CreateSkill(ctx, newSkill(t, r, files))
	if err != nil {
		t.Fatal(err)
	}
	two := "ab"
	if _, err := m.EditSkillFiles(ctx, created.ID, editFiles([]*model.SkillSourceFile{putFile(t, r, "more.md", two)}, nil)); err == nil {
		t.Error("a full skill took another file")
	}
	if _, err := m.EditSkillFiles(ctx, created.ID, editFiles([]*model.SkillSourceFile{putFile(t, r, "part0.md", two)}, nil)); err != nil {
		t.Errorf("replacing a large file: %v", err)
	}
	if _, err := m.EditSkillFiles(ctx, created.ID, editFiles([]*model.SkillSourceFile{putFile(t, r, "more.md", two)}, nil)); err != nil {
		t.Errorf("adding a file once there is room: %v", err)
	}
}
