package graph

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/filestore/disk"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/optional"
	prt "github.com/partite-ai/particles/runtime"
)

// configTestResolver is a Resolver with every configuration query, against a
// real database, and none of the services.
func configTestResolver(t *testing.T) (*Resolver, *tx.DB) {
	t.Helper()
	base, txDB := subscriptionResolver(t)
	r := NewResolver(txDB, base.credentials, nil, nil, nil, "", nil, nil, nil, nil, nil, nil, nil, nil, convruntime.NewConversationStore(txDB, nil, nil), &authz.AllowAllScopeChecker{}, base.blobs)
	testTransfers.Store(r, transfersOf(t, base))
	return r, txDB
}

// inTx runs fn in a transaction that is committed if fn succeeds. Its context
// has the base URL the server gives every request.
func inTx[T any](t *testing.T, txDB *tx.DB, fn func(ctx context.Context) (T, error)) (T, error) {
	t.Helper()
	ctx := baseurl.WithBaseURL(context.Background(), &url.URL{Scheme: "https", Host: "mesh.example", Path: "/"})
	return tx.DoTx(ctx, txDB, nil, fn)
}

// A getter asked for a record that does not exist returns null and no error.
func TestGettersOfMissingRecordsReturnNull(t *testing.T) {
	r, txDB := configTestResolver(t)
	q := r.Query()
	const missing = 999999
	for name, get := range map[string]func(ctx context.Context) (any, error){
		"mesh": func(ctx context.Context) (any, error) {
			return q.Mesh(ctx, common.EntityID[configuration.Mesh](missing))
		},
		"meshVersion": func(ctx context.Context) (any, error) {
			return q.MeshVersion(ctx, common.EntityID[configuration.MeshVersion](missing))
		},
		"agent": func(ctx context.Context) (any, error) {
			return q.Agent(ctx, common.EntityID[configuration.Agent](missing))
		},
		"agentVersion": func(ctx context.Context) (any, error) {
			return q.AgentVersion(ctx, common.EntityID[configuration.AgentVersion](missing))
		},
		"mcpConnection": func(ctx context.Context) (any, error) {
			return q.McpConnection(ctx, common.EntityID[configuration.McpConnection](missing))
		},
		"installedParticle": func(ctx context.Context) (any, error) {
			return q.InstalledParticle(ctx, common.EntityID[configuration.InstalledParticle](missing))
		},
		"route": func(ctx context.Context) (any, error) {
			return q.Route(ctx, common.EntityID[configuration.Route](missing))
		},
		"taskDefinition": func(ctx context.Context) (any, error) {
			return q.ClientTaskDefinition(ctx, common.EntityID[configuration.TaskDefinition](missing))
		},
		"skill": func(ctx context.Context) (any, error) {
			return q.Skill(ctx, common.EntityID[configuration.Skill](missing))
		},
		"workspace": func(ctx context.Context) (any, error) {
			return q.Workspace(ctx, common.EntityID[configuration.Workspace](missing))
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := inTx(t, txDB, get)
			if err != nil {
				t.Fatalf("err = %v, want none", err)
			}
			if v := reflect.ValueOf(got); !v.IsNil() {
				t.Errorf("got %v, want null", got)
			}
		})
	}
}

// An update of a mesh that leaves out its tags keeps them.
func TestUpdateMeshKeepsTheTagsItLeavesOut(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "tagged")
	tags := []*common.Tag{{Name: "env", Value: "test"}}
	if _, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Mesh, error) {
		return r.meshQueries.UpdateMesh(ctx, meshID, &configuration.MeshUpdateParams{Tags: optional.Of(tags)})
	}); err != nil {
		t.Fatal(err)
	}

	name := "renamed"
	if _, err := inTx(t, txDB, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return r.Mutation().UpdateMesh(ctx, meshID, model.UpdateMesh{Name: graphql.OmittableOf(&name)})
	}); err != nil {
		t.Fatal(err)
	}
	m, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Mesh, error) {
		return r.meshQueries.GetMesh(ctx, meshID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != name || len(m.Tags) != 1 || *m.Tags[0] != *tags[0] {
		t.Errorf("mesh %s has tags %v, want the name changed and the tags kept", m.Name, m.Tags)
	}
}

// HTTP settings without a transport change an HTTP connection's settings and
// store its new credentials. They don't turn another kind of connection into an
// HTTP one, and a null input is refused.
func TestUpdateMcpConnectionWithoutTransport(t *testing.T) {
	r, txDB := configTestResolver(t)
	ctx := context.Background()
	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.McpConnection, error) {
		return r.mcpConnectionQueries.CreateMcpConnection(ctx, &configuration.McpConnectionCreateParams{
			Name:      "http",
			Transport: httpTransport(configuration.McpConnectionAuthenticationTypeNone),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	c := graphQLClient(r)
	update := func(id configuration.McpConnectionID, input *model.UpdateMcpConnection) (*configuration.McpConnection, error) {
		var variables any
		if input != nil {
			variables = variablesOf(t, input)
		}
		var out struct{ UpdateMcpConnection struct{ ID string } }
		err := c.Post(`mutation($id: McpConnectionID!, $input: UpdateMcpConnection) { updateMcpConnection(mcpConnectionID: $id, input: $input) { id } }`,
			&out, client.Var("id", id.ExternalRepresentation()), client.Var("input", variables))
		if err != nil {
			return nil, err
		}
		return inTx(t, txDB, func(ctx context.Context) (*configuration.McpConnection, error) {
			return r.mcpConnectionQueries.GetMcpConnectionByID(ctx, id)
		})
	}

	updated, err := update(created.ID, &model.UpdateMcpConnection{
		HTTPTransport:    graphql.OmittableOf(&model.McpConnectionHTTPTransportSettings{URL: "https://mcp.example/mcp", AuthFlow: model.McpAuthFlowBasic}),
		BasicCredentials: graphql.OmittableOf(&model.McpConnectionBasicCredentials{Username: "ada", Password: "pw"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if http, ok := updated.Transport.(*configuration.McpConnectionTransportHTTP); !ok || http.AuthenticationType != configuration.McpConnectionAuthenticationTypeBasic {
		t.Errorf("transport = %+v, want basic authentication", updated.Transport)
	}
	key := mcp.ConnectionCredentialKey(created.ID.ExternalRepresentation())
	if password, err := r.credentials.Secret(ctx, key, credential.SecretRolePassword); err != nil || string(password) != "pw" {
		t.Errorf("password = %q, %v; want the new one", password, err)
	}

	tunnel := subscriptionTestConnection(t, txDB, "tunnel")
	if _, err := update(tunnel, &model.UpdateMcpConnection{
		HTTPTransport: graphql.OmittableOf(&model.McpConnectionHTTPTransportSettings{URL: "https://mcp.example/mcp", AuthFlow: model.McpAuthFlowNone}),
	}); err == nil {
		t.Error("HTTP settings without a transport made a tunnel connection HTTP")
	}

	if _, err := update(created.ID, nil); err == nil {
		t.Error("a null input was accepted")
	}
}

// updateMeshAgentVersion refuses an agent version the mesh does not use.
func TestUpdateMeshAgentVersionNeedsAVersionTheMeshUses(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "support")
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	m := &mutationResolver{r}
	outsider := copyTestAgent(t, ctx, m, "outsider", nil)
	_, err = m.UpdateMeshAgentVersion(ctx, meshID, outsider.ID, mustLatest(t, ctx, r, outsider.AgentID))
	if err == nil || !strings.Contains(err.Error(), "does not use") {
		t.Errorf("UpdateMeshAgentVersion() = %v, want a refusal", err)
	}
}

// A particle credential gives exactly one variant.
func TestAParticleCredentialHasOneVariant(t *testing.T) {
	in := &model.ParticleCredentialInput{
		CredentialName: "secret",
		Method:         "value",
		Raw:            graphql.OmittableOf(&model.RawParticleCredentialInput{Value: "x"}),
		Basic:          graphql.OmittableOf(&model.BasicParticleCredentialInput{Username: "u", Password: "p"}),
	}
	if _, _, err := resolveParticleCredential(context.Background(), nil, prt.Manifest{}, in); err == nil || !strings.Contains(err.Error(), "more than one variant") {
		t.Errorf("resolveParticleCredential() = %v, want a refusal", err)
	}
}

// createWorkspaceFile makes the file folder/name of a global workspace, as a
// PUT to a link from createWorkspaceFileUpload does.
func createWorkspaceFile(t *testing.T, r *Resolver, id common.EntityID[configuration.Workspace], folder, name, content string) {
	t.Helper()
	wsFS, err := r.workspaceFS(t.Context(), id, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer wsFS.Close()
	folder, err = normalizeWorkspacePath(folder)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := wsFS.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	oa, ok := filestore.As[filestore.OpenAter](dir)
	if !ok {
		t.Fatal("the workspace can't make files")
	}
	f, err := oa.OpenAt(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w, ok := filestore.As[io.Writer](f)
	if !ok {
		t.Fatal("the workspace's files can't be written")
	}
	if _, err := io.WriteString(w, content); err != nil {
		t.Fatal(err)
	}
}

// The workspace file fields get no transaction, so they run with none open,
// as the server runs them. Deleting a file under a path that is a file is
// refused, rather than crashing.
func TestWorkspaceFilesWithNoTransactionOpen(t *testing.T) {
	r, txDB := configTestResolver(t)
	backend, err := disk.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.workspaceRegistry = workspace.NewRegistry(r.workspaceQueries, conversation.NewWorkspaceKVQueries(txDB), backend)
	m := r.Mutation()
	ws, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Workspace, error) {
		return r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "files", Scope: configuration.WorkspaceScopeGlobal})
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	createWorkspaceFile(t, r, ws.ID, "/", "plain.txt", "hi")
	if _, err := m.CreateWorkspaceFolder(ctx, ws.ID, nil, "/", "notes"); err != nil {
		t.Fatal(err)
	}
	listed, err := r.Query().WorkspaceFiles(ctx, ws.ID, nil, "/", nil, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Edges) != 2 {
		t.Errorf("listed %d entries, want the file and the folder", len(listed.Edges))
	}

	_, err = m.DeleteWorkspaceFile(ctx, ws.ID, nil, "/plain.txt", "x")
	if err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Errorf("DeleteWorkspaceFile() = %v, want a refusal", err)
	}
}

// A conversation-scoped workspace is read and written only for a conversation
// that exists. A made-up conversation id is refused, and leaves no folder or
// value behind.
func TestAConversationWorkspaceNeedsItsConversation(t *testing.T) {
	r, txDB := configTestResolver(t)
	root := t.TempDir()
	backend, err := disk.New(root)
	if err != nil {
		t.Fatal(err)
	}
	r.workspaceRegistry = workspace.NewRegistry(r.workspaceQueries, conversation.NewWorkspaceKVQueries(txDB), backend)
	type created struct {
		workspace    *configuration.Workspace
		conversation string
	}
	made, err := inTx(t, txDB, func(ctx context.Context) (created, error) {
		ws, err := r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "notes", Scope: configuration.WorkspaceScopeConversation})
		if err != nil {
			return created{}, err
		}
		convo, err := r.conversations.NewConversation(ctx, "mesh", "version")
		if err != nil {
			return created{}, err
		}
		return created{workspace: ws, conversation: convo.ID()}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	for _, madeUp := range []string{"not-an-id", common.EntityID[conversation.Conversation](999999).ExternalRepresentation()} {
		if _, err := r.Query().WorkspaceFiles(ctx, made.workspace.ID, &madeUp, "/", nil, 10, nil); err == nil {
			t.Errorf("listing the files of conversation %q was allowed", madeUp)
		}
		if _, err := inTx(t, txDB, func(ctx context.Context) (*model.OperationResult, error) {
			return r.Mutation().SetWorkspaceKeyValue(ctx, made.workspace.ID, &madeUp, "k", "v")
		}); err == nil {
			t.Errorf("setting a value for conversation %q was allowed", madeUp)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "conversations")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the made-up conversations left a folder behind: %v", err)
	}

	if _, err := r.Query().WorkspaceFiles(ctx, made.workspace.ID, &made.conversation, "/", nil, 10, nil); err != nil {
		t.Errorf("listing the files of the conversation: %v", err)
	}
}

// Deleting a file names one entry of the folder. A name that is empty, ".",
// or more than one path element is refused, so it cannot delete the folder
// itself or something outside it.
func TestDeletingAWorkspaceFileNeedsOneName(t *testing.T) {
	r, txDB := configTestResolver(t)
	backend, err := disk.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.workspaceRegistry = workspace.NewRegistry(r.workspaceQueries, conversation.NewWorkspaceKVQueries(txDB), backend)
	m := r.Mutation()
	ws, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Workspace, error) {
		return r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "files", Scope: configuration.WorkspaceScopeGlobal})
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := m.CreateWorkspaceFolder(ctx, ws.ID, nil, "/", "notes"); err != nil {
		t.Fatal(err)
	}
	createWorkspaceFile(t, r, ws.ID, "/notes", "a.txt", "hi")

	for _, name := range []string{"", ".", "a/..", "x/y"} {
		if _, err := m.DeleteWorkspaceFile(ctx, ws.ID, nil, "/notes", name); err == nil || !strings.Contains(err.Error(), "invalid file name") {
			t.Errorf("DeleteWorkspaceFile(%q) = %v, want a refusal", name, err)
		}
	}
	listed, err := r.Query().WorkspaceFiles(ctx, ws.ID, nil, "/notes", nil, 10, nil)
	if err != nil {
		t.Fatalf("the folder is gone: %v", err)
	}
	if len(listed.Edges) != 1 {
		t.Errorf("the folder has %d entries, want its file", len(listed.Edges))
	}
}

// An upload whose content fails partway leaves no file behind, so the same
// upload can be retried.
func TestAFailedUploadLeavesNoFile(t *testing.T) {
	r, txDB := configTestResolver(t)
	backend, err := disk.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.workspaceRegistry = workspace.NewRegistry(r.workspaceQueries, conversation.NewWorkspaceKVQueries(txDB), backend)
	m := r.Mutation()
	ws, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Workspace, error) {
		return r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "files", Scope: configuration.WorkspaceScopeGlobal})
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	dropped := io.MultiReader(strings.NewReader("the first part"), iotest.ErrReader(errors.New("connection dropped")))
	if _, err := m.UploadWorkspaceFile(ctx, ws.ID, nil, "/", "a.txt", graphql.Upload{File: struct {
		io.Reader
		io.Seeker
	}{dropped, strings.NewReader("")}}); err == nil {
		t.Fatal("an upload whose content failed succeeded")
	}
	listed, err := r.Query().WorkspaceFiles(ctx, ws.ID, nil, "/", nil, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Edges) != 0 {
		t.Errorf("the failed upload left %d entries, want none", len(listed.Edges))
	}

	result, err := m.UploadWorkspaceFile(ctx, ws.ID, nil, "/", "a.txt", graphql.Upload{File: strings.NewReader("all of it")})
	if err != nil || !result.Success {
		t.Fatalf("retrying the upload = %+v, %v; want it to succeed", result, err)
	}
}

// Workspace files list in name order, and paging carries on after the file
// the cursor names is deleted.
func TestWorkspaceFilesPageInNameOrder(t *testing.T) {
	r, txDB := configTestResolver(t)
	backend, err := disk.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.workspaceRegistry = workspace.NewRegistry(r.workspaceQueries, conversation.NewWorkspaceKVQueries(txDB), backend)
	m := r.Mutation()
	ws, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Workspace, error) {
		return r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "files", Scope: configuration.WorkspaceScopeGlobal})
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, name := range []string{"e.txt", "b.txt", "d.txt", "a.txt", "c.txt"} {
		createWorkspaceFile(t, r, ws.ID, "/", name, "hi")
	}
	listPage := func(after *string) ([]string, *model.PageInfo) {
		t.Helper()
		listed, err := r.Query().WorkspaceFiles(ctx, ws.ID, nil, "/", nil, 2, after)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, edge := range listed.Edges {
			names = append(names, edge.Node.Name)
		}
		return names, listed.PageInfo
	}

	names, pageInfo := listPage(nil)
	if !slices.Equal(names, []string{"a.txt", "b.txt"}) || !pageInfo.HasNextPage {
		t.Fatalf("first page = %v, next page %v; want [a.txt b.txt] and a next page", names, pageInfo.HasNextPage)
	}
	if _, err := m.DeleteWorkspaceFile(ctx, ws.ID, nil, "/", *pageInfo.EndCursor); err != nil {
		t.Fatal(err)
	}
	names, pageInfo = listPage(pageInfo.EndCursor)
	if !slices.Equal(names, []string{"c.txt", "d.txt"}) || !pageInfo.HasNextPage {
		t.Fatalf("second page = %v, next page %v; want [c.txt d.txt] and a next page", names, pageInfo.HasNextPage)
	}
	names, pageInfo = listPage(pageInfo.EndCursor)
	if !slices.Equal(names, []string{"e.txt"}) || pageInfo.HasNextPage {
		t.Fatalf("third page = %v, next page %v; want [e.txt] and no next page", names, pageInfo.HasNextPage)
	}
}

// The workspace file fields leave no file descriptors open.
func TestWorkspaceFilesLeaveNoDescriptorsOpen(t *testing.T) {
	r, txDB := configTestResolver(t)
	backend, err := disk.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.workspaceRegistry = workspace.NewRegistry(r.workspaceQueries, conversation.NewWorkspaceKVQueries(txDB), backend)
	m := r.Mutation()
	ws, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Workspace, error) {
		return r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "files", Scope: configuration.WorkspaceScopeGlobal})
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	use := func(i int) {
		t.Helper()
		name := fmt.Sprintf("file-%d.txt", i)
		createWorkspaceFile(t, r, ws.ID, "/", name, "hi")
		if _, err := m.CreateWorkspaceFolder(ctx, ws.ID, nil, "/", fmt.Sprintf("folder-%d", i)); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Query().WorkspaceFiles(ctx, ws.ID, nil, "/", nil, 10, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := m.DeleteWorkspaceFile(ctx, ws.ID, nil, "/", name); err != nil {
			t.Fatal(err)
		}
	}
	// The first round opens the database connections the rest reuse.
	use(0)
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("cannot count open file descriptors: %v", err)
	}
	before := len(entries)
	for i := 1; i <= 20; i++ {
		use(i)
	}
	entries, err = os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	if after := len(entries); after > before {
		t.Errorf("%d file descriptors open after 20 rounds, %d before", after, before)
	}
}

// Deleting workspaces skips an id that names none, and deletes the rest.
func TestDeleteWorkspacesSkipsMissingIDs(t *testing.T) {
	r, txDB := configTestResolver(t)
	ws, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Workspace, error) {
		return r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "doomed", Scope: configuration.WorkspaceScopeGlobal})
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := inTx(t, txDB, func(ctx context.Context) (*model.DeleteResults, error) {
		return r.Mutation().DeleteWorkspaces(ctx, []common.EntityID[configuration.Workspace]{999999, ws.ID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Ids) != 1 || got.Ids[0] != ws.ID.ExternalRepresentation() {
		t.Errorf("deleted %v, want only %s", got.Ids, ws.ID.ExternalRepresentation())
	}
}

// A change to a memory scope can't leave it extracting or consolidating with
// no model profile.
func TestMemoryScopeChangeKeepsItsModelProfiles(t *testing.T) {
	profile := common.EntityID[configuration.ModelProfile](7)
	extracting := &configuration.MemoryStoreScope{ExtractionEnabled: true, ExtractionModelProfileID: optional.Of(profile)}
	on := true
	for _, tc := range []struct {
		name   string
		change model.UpdateMemoryStoreScope
		ok     bool
	}{
		{"clear the extraction profile", model.UpdateMemoryStoreScope{ExtractionModelProfileID: graphql.OmittableOf[*common.EntityID[configuration.ModelProfile]](nil)}, false},
		{"turn on consolidation with no profile", model.UpdateMemoryStoreScope{ConsolidationEnabled: graphql.OmittableOf(&on)}, false},
		{"turn on consolidation with a profile", model.UpdateMemoryStoreScope{ConsolidationEnabled: graphql.OmittableOf(&on), ConsolidationModelProfileID: graphql.OmittableOf(&profile)}, true},
		{"leave it alone", model.UpdateMemoryStoreScope{}, true},
	} {
		if err := checkMemoryScopeChange(extracting, tc.change); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %v", tc.name, err, tc.ok)
		}
	}
}

// A change to a sliced scope can't leave it with no match, the key it slices
// by: the memory engine refuses such a scope, and with it every scope of the
// store. An unsliced scope may drop its match, and then reads every document.
func TestMemoryScopeChangeKeepsASlicedScopesMatch(t *testing.T) {
	sliced := &configuration.MemoryStoreScope{Kind: configuration.MemoryStoreScopeKindSliced, Key: "customer", Match: "customer"}
	unsliced := &configuration.MemoryStoreScope{Kind: configuration.MemoryStoreScopeKindUnsliced, Key: "team", Value: "all", Match: "team"}
	empty, other := "", "account"
	for _, tc := range []struct {
		name   string
		scope  *configuration.MemoryStoreScope
		change model.UpdateMemoryStoreScope
		ok     bool
	}{
		{"empty the match of a sliced scope", sliced, model.UpdateMemoryStoreScope{Match: graphql.OmittableOf(&empty)}, false},
		{"clear the match of a sliced scope", sliced, model.UpdateMemoryStoreScope{Match: graphql.OmittableOf[*string](nil)}, false},
		{"change the match of a sliced scope", sliced, model.UpdateMemoryStoreScope{Match: graphql.OmittableOf(&other)}, true},
		{"leave the match of a sliced scope", sliced, model.UpdateMemoryStoreScope{}, true},
		{"clear the match of an unsliced scope", unsliced, model.UpdateMemoryStoreScope{Match: graphql.OmittableOf[*string](nil)}, true},
	} {
		if err := checkMemoryScopeChange(tc.scope, tc.change); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok %v", tc.name, err, tc.ok)
		}
	}
}

// An uploaded artifact keeps the SHA-256 of its file, and an install reports
// the name and method of each credential configured on it, in name order.
func TestParticleHashAndCredentials(t *testing.T) {
	r, _ := configTestResolver(t)
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	var file bytes.Buffer
	zw := zip.NewWriter(&file)
	manifest, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.Write([]byte(`{"name":"hello","version":"1.0.0"}`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	upload := pendingUpload(t, r, file.Bytes())
	uploaded, err := prepareAndRun(ctx,
		func(ctx context.Context) (uploadParticleArtifactPrepared, error) {
			return (&mutationResolver{r}).prepareUploadParticleArtifact(ctx, nil, &upload)
		},
		func(ctx context.Context) (*configuration.ParticleArtifact, error) {
			return r.Mutation().UploadParticleArtifact(ctx, nil, &upload)
		})
	if err != nil {
		t.Fatal(err)
	}
	read, err := r.particleArtifactQueries.GetParticleArtifact(ctx, uploaded.ID)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(file.Bytes())
	if want := hex.EncodeToString(digest[:]); uploaded.ArtifactSHA256 != want || read.ArtifactSHA256 != want {
		t.Errorf("sha256 = %s on upload, %s when read; want %s", uploaded.ArtifactSHA256, read.ArtifactSHA256, want)
	}

	install := &configuration.InstalledParticle{ID: 7}
	owner := installedParticleCredentialOwner(install.ID)
	for _, c := range []struct{ name, method string }{{"secret", "value"}, {"github", "token"}} {
		if err := r.credentials.Put(ctx, credential.Key{Owner: owner, Name: c.name}, &credential.Credential{Method: c.method}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := r.InstalledParticle().Credentials(ctx, install)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || *got[0] != (model.InstalledParticleCredential{Name: "github", Method: "token"}) ||
		*got[1] != (model.InstalledParticleCredential{Name: "secret", Method: "value"}) {
		t.Errorf("credentials = %+v, want github/token then secret/value", got)
	}
}
