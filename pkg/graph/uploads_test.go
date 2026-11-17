package graph

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/transfer"
)

// testTransfers holds the transfer service of each test resolver's blob store,
// which serves the store's URLs.
var testTransfers sync.Map

// useBlobBackend gives r a blob store over backend, keeping content of at most
// maxInlineSize bytes in the database, with a transfer service of its own.
func useBlobBackend(r *Resolver, backend blob.Backend, maxInlineSize int64) {
	transfers := transfer.NewService(transfer.NewMemGrantStore())
	r.blobs = blob.NewStore(r.db, configuration.NewBlobQueries(r.db), backend, maxInlineSize, transfers, configuration.BlobContentStoreName)
	transfers.Register(configuration.BlobContentStoreName, blob.NewContentStore(r.blobs))
	testTransfers.Store(r, transfers)
}

// transfersOf returns the transfer service of r's blob store.
func transfersOf(t *testing.T, r *Resolver) *transfer.Service {
	t.Helper()
	transfers, ok := testTransfers.Load(r)
	if !ok {
		t.Fatal("the resolver's blob store was made without useBlobBackend")
	}
	return transfers.(*transfer.Service)
}

// uploadServer serves the upload and download URLs of r's blob store, and
// returns a context whose requests reach it.
func uploadServer(t *testing.T, r *Resolver) context.Context {
	t.Helper()
	mux := http.NewServeMux()
	transfersOf(t, r).Mount(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	base, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return baseurl.WithBaseURL(context.Background(), base)
}

// upload makes an upload and sends content to it, with its digest when
// withDigest is set, and returns its id.
func upload(t *testing.T, ctx context.Context, r *Resolver, content []byte, withDigest bool) string {
	t.Helper()
	var digest *string
	if withDigest {
		sum := sha256.Sum256(content)
		d := hex.EncodeToString(sum[:])
		digest = &d
	}
	target, err := r.Mutation().CreateUpload(ctx, len(content), digest)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.URL, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	for _, header := range target.Headers {
		req.Header.Add(header.Name, header.Value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		t.Fatalf("PUT %s: status %d", target.URL, resp.StatusCode)
	}
	return target.ID
}

// pendingUpload puts content in a new upload, as a PUT to the upload's URL
// does, and returns the upload's id.
func pendingUpload(t *testing.T, r *Resolver, content []byte) string {
	t.Helper()
	target := r.blobs.CreatePendingUpload(int64(len(content)), optional.Uninitialized[string]())
	if err := target.Put(t.Context(), bytes.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	return target.ID()
}

// uploadParticleArtifactIn runs uploadParticleArtifact on an upload as the
// server does: prepare with no transaction, then the resolver in a
// transaction.
func uploadParticleArtifactIn(t *testing.T, ctx context.Context, r *Resolver, upload string) (*configuration.ParticleArtifact, error) {
	t.Helper()
	m := &mutationResolver{r}
	prepared, err := m.prepareUploadParticleArtifact(ctx, nil, &upload)
	if err != nil {
		return nil, err
	}
	return inTx(t, r.db, func(txCtx context.Context) (*configuration.ParticleArtifact, error) {
		txCtx = context.WithValue(baseurl.WithBaseURL(txCtx, baseurl.BaseURL(ctx)), preparedResultKey{}, prepared)
		return m.UploadParticleArtifact(txCtx, nil, &upload)
	})
}

// inOrderOnly opens pending blobs that can only be read in order, as S3 does.
type inOrderOnly struct {
	*file.Store
}

func (b inOrderOnly) OpenPendingBlob(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	content, size, err := b.Store.OpenPendingBlob(ctx, key)
	return struct{ io.ReadCloser }{content}, size, err
}

func particleArtifactZip(t *testing.T) []byte {
	t.Helper()
	var tarball bytes.Buffer
	zw := zip.NewWriter(&tarball)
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
	return tarball.Bytes()
}

// An upload is made, sent and then claimed by uploadParticleArtifact, which
// keeps the artifact's digest whether or not the client gave one. It is read
// in place when the blob store can, and copied to a temporary file to be read
// when it can't. A claimed upload is deleted once the claim commits.
func TestAParticleArtifactIsUploadedThenClaimed(t *testing.T) {
	tarball := particleArtifactZip(t)
	digest := sha256.Sum256(tarball)
	for _, inPlace := range []bool{true, false} {
		r, _ := configTestResolver(t)
		files, err := file.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { files.Close() })
		var backend blob.Backend = files
		if !inPlace {
			backend = inOrderOnly{files}
		}
		useBlobBackend(r, backend, 64)
		ctx := uploadServer(t, r)

		for _, withDigest := range []bool{true, false} {
			id := upload(t, ctx, r, tarball, withDigest)
			artifact, err := uploadParticleArtifactIn(t, ctx, r, id)
			if err != nil {
				t.Fatal(err)
			}
			if artifact.Name != "hello" || artifact.ArtifactSHA256 != hex.EncodeToString(digest[:]) {
				t.Errorf("in place %v, with digest %v: artifact = %s, %s; want hello, %x", inPlace, withDigest, artifact.Name, artifact.ArtifactSHA256, digest)
			}
			if _, _, err := files.OpenPendingBlob(ctx, id); !errors.Is(err, blob.ErrNotFound) {
				t.Errorf("in place %v, with digest %v: the claimed upload is still pending", inPlace, withDigest)
			}
		}
	}
}

// An upload whose content changes after it was read, as a second PUT to its
// URL would make it, is refused.
func TestAParticleArtifactThatChangesAfterItIsReadIsRefused(t *testing.T) {
	r, _ := configTestResolver(t)
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	useBlobBackend(r, files, 64)
	ctx := uploadServer(t, r)
	tarball := particleArtifactZip(t)
	id := upload(t, ctx, r, tarball, false)

	m := &mutationResolver{r}
	prepared, err := m.prepareUploadParticleArtifact(ctx, nil, &id)
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]byte{}, tarball...)
	changed[len(changed)-1] ^= 1
	if err := files.PutPendingBlob(ctx, id, bytes.NewReader(changed), int64(len(changed)), optional.Uninitialized[string]()); err != nil {
		t.Fatal(err)
	}
	_, err = inTx(t, r.db, func(txCtx context.Context) (*configuration.ParticleArtifact, error) {
		return m.UploadParticleArtifact(context.WithValue(txCtx, preparedResultKey{}, prepared), nil, &id)
	})
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("err = %v, want the changed upload refused", err)
	}
}

// An upload larger than any mutation takes, of a negative size, or with a
// digest that is not one, is refused. Bytes that don't match the digest given
// are refused when they are sent.
func TestAnUploadMustFit(t *testing.T) {
	r, _ := configTestResolver(t)
	ctx := uploadServer(t, r)
	bad := "not-a-digest"
	upper := strings.Repeat("A", 64)
	for _, tc := range []struct {
		name   string
		size   int
		digest *string
	}{
		{"too large", maxUploadSize + 1, nil},
		{"negative", -1, nil},
		{"a bad digest", 1, &bad},
		{"an upper case digest", 1, &upper},
	} {
		if _, err := r.Mutation().CreateUpload(ctx, tc.size, tc.digest); err == nil {
			t.Errorf("%s: the upload was made", tc.name)
		}
	}

	sum := sha256.Sum256([]byte("hello"))
	digest := hex.EncodeToString(sum[:])
	target, err := r.Mutation().CreateUpload(ctx, 5, &digest)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.URL, strings.NewReader("hellO"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bytes that don't match the digest: status %d, want 400", resp.StatusCode)
	}
}

// A skill is made from an uploaded archive, and edited with an uploaded file.
func TestASkillIsMadeFromUploads(t *testing.T) {
	r := skillTestResolver(t)
	m := r.Mutation()
	ctx := uploadServer(t, r)

	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for name, content := range map[string]string{"SKILL.md": haikuSkillFile, "pond.md": "An old silent pond"} {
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
	archiveID := upload(t, ctx, r, archive.Bytes(), false)
	frogID := upload(t, ctx, r, []byte("A frog jumps in"), true)

	txCtx, _, done, err := r.db.TransactionCtx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	created, err := m.CreateSkill(txCtx, model.NewSkill{Source: &model.SkillSource{ArchiveUpload: graphql.OmittableOf(&archiveID)}})
	if err != nil {
		t.Fatal(err)
	}
	edited, err := m.EditSkillFiles(txCtx, created.ID, editFiles([]*model.SkillSourceFile{
		{Path: "frog.md", ContentUpload: graphql.OmittableOf(&frogID)},
	}, nil))
	if err != nil {
		t.Fatal(err)
	}
	files := skillFileContents(txCtx, t, r, edited)
	if files["pond.md"] != "An old silent pond" || files["frog.md"] != "A frog jumps in" || files["SKILL.md"] != haikuSkillFile {
		t.Errorf("files = %v", files)
	}
}

// A webhook handler's code is given as an upload or as a script, kept with its
// digest, and read back as the script, or from the download URL had it been
// larger. A claimed upload is deleted once the claim commits.
func TestAWebhookHandlerIsMadeFromAnUploadOrAScript(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	backend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { backend.Close() })
	useBlobBackend(r, backend, 40)
	meshID := routeTestMesh(t, r, r.db, "hooks")
	ctx := uploadServer(t, r)

	short := `export function handle() {}`
	long := `export function handle() { return "a longer handler"; }`
	codeID := upload(t, ctx, r, []byte(long), false)

	for _, tc := range []struct {
		name  string
		input *model.WebhookHandlerCreateInput
		code  string
	}{
		{"an upload", &model.WebhookHandlerCreateInput{Type: model.WebhookHandlerTypeJavascript, CodeUpload: graphql.OmittableOf(&codeID)}, long},
		{"a script", &model.WebhookHandlerCreateInput{Type: model.WebhookHandlerTypeJavascript, Script: graphql.OmittableOf(&short)}, short},
	} {
		type read struct {
			script, download *string
			sha256           string
		}
		got, err := inTx(t, r.db, func(txCtx context.Context) (read, error) {
			txCtx = baseurl.WithBaseURL(txCtx, baseurl.BaseURL(ctx))
			dest, err := createWebhookDestinationIn(txCtx, r, model.NewWebhookDestination{
				Name: tc.name, MeshID: meshID, InputName: "event", Handler: graphql.OmittableOf(tc.input),
			})
			if err != nil {
				return read{}, err
			}
			handler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(txCtx, dest.ID)
			if err != nil {
				return read{}, err
			}
			artifact, err := r.webhookHandlerArtifactQueries.GetWebhookHandlerArtifact(txCtx, handler.ArtifactID)
			if err != nil {
				return read{}, err
			}
			code, err := r.WebhookHandler().Code(txCtx, handler)
			if err != nil {
				return read{}, err
			}
			script, err := r.WebhookHandlerCode().Script(txCtx, code)
			if err != nil {
				return read{}, err
			}
			download, err := r.WebhookHandlerCode().DownloadURL(txCtx, code)
			return read{script, download, artifact.ArtifactSHA256}, err
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if sum := sha256.Sum256([]byte(tc.code)); got.sha256 != hex.EncodeToString(sum[:]) {
			t.Errorf("%s: the code is kept with digest %s, want %x", tc.name, got.sha256, sum)
		}
		script, download := got.script, got.download
		code := ""
		switch {
		case script != nil && download == nil:
			code = *script
		case script == nil && download != nil:
			resp, err := http.Get(*download)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			code = string(body)
		default:
			t.Fatalf("%s: script %v and download URL %v, want exactly one", tc.name, script, download)
		}
		if code != tc.code {
			t.Errorf("%s: code = %q, want %q", tc.name, code, tc.code)
		}
	}
	if _, _, err := backend.OpenPendingBlob(ctx, codeID); !errors.Is(err, blob.ErrNotFound) {
		t.Error("the claimed upload is still pending")
	}
}

// Handler code uploaded again after it was checked, as a second PUT to its URL
// would, is refused.
func TestWebhookHandlerCodeThatChangesAfterItIsCheckedIsRefused(t *testing.T) {
	r := webhookHandlerTestResolver(t)
	backend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { backend.Close() })
	useBlobBackend(r, backend, 40)
	meshID := routeTestMesh(t, r, r.db, "hooks")
	ctx := uploadServer(t, r)

	code := `export function handle() {}`
	id := upload(t, ctx, r, []byte(code), false)
	input := model.NewWebhookDestination{
		Name: "hook", MeshID: meshID, InputName: "event",
		Handler: graphql.OmittableOf(&model.WebhookHandlerCreateInput{Type: model.WebhookHandlerTypeJavascript, CodeUpload: graphql.OmittableOf(&id)}),
	}
	m := &mutationResolver{r}
	prepared, err := m.prepareCreateWebhookDestination(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	changed := `export function handle() { }`
	if err := backend.PutPendingBlob(ctx, id, strings.NewReader(changed), int64(len(changed)), optional.Uninitialized[string]()); err != nil {
		t.Fatal(err)
	}
	_, err = inTx(t, r.db, func(txCtx context.Context) (*configuration.WebhookDestination, error) {
		return m.CreateWebhookDestination(context.WithValue(txCtx, preparedResultKey{}, prepared), input)
	})
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("err = %v, want the changed upload refused", err)
	}
}

// Content of more than 64 KiB has a download URL in place of its content, and
// smaller content the other way round.
func TestLargeContentIsReadFromItsDownloadURL(t *testing.T) {
	r := skillTestResolver(t)
	ctx := uploadServer(t, r)
	large := strings.Repeat("a", maxContentFieldSize+1)

	// The skill is committed before its files are downloaded, as a request
	// that makes a download URL is.
	txCtx, commit, done, err := r.db.TransactionCtx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	created, err := r.Mutation().CreateSkill(txCtx, newSkill(t, r, map[string]string{"SKILL.md": haikuSkillFile, "large.md": large}))
	if err != nil {
		t.Fatal(err)
	}
	files, err := r.Skill().Files(txCtx, created)
	if err != nil {
		t.Fatal(err)
	}
	type read struct {
		content, download *string
	}
	reads := map[string]read{}
	for _, f := range files {
		content, err := r.SkillFile().Content(txCtx, f)
		if err != nil {
			t.Fatal(err)
		}
		download, err := r.SkillFile().DownloadURL(txCtx, f)
		if err != nil {
			t.Fatal(err)
		}
		reads[f.Path] = read{content, download}
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}

	if got := reads["SKILL.md"]; got.content == nil || *got.content != haikuSkillFile || got.download != nil {
		t.Errorf("SKILL.md: content %v, download URL %v; want its content only", got.content, got.download)
	}
	got := reads["large.md"]
	if got.content != nil || got.download == nil {
		t.Fatalf("large.md: content %v, download URL %v; want a download URL only", got.content, got.download)
	}
	resp, err := http.Get(*got.download)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != large {
		t.Errorf("large.md downloads %d bytes, want %d", len(body), len(large))
	}
}

// A mutation refuses an upload larger than it allows, though the upload was
// made.
func TestAMutationRefusesAnUploadTooLargeForIt(t *testing.T) {
	r := skillTestResolver(t)
	ctx := uploadServer(t, r)
	id := upload(t, ctx, r, []byte(strings.Repeat("a", skill.MaxFileSize+1)), false)
	_, err := inTx(t, r.db, func(txCtx context.Context) (*configuration.Skill, error) {
		return r.Mutation().CreateSkill(txCtx, model.NewSkill{Source: &model.SkillSource{Files: graphql.OmittableOf([]*model.SkillSourceFile{
			{Path: "SKILL.md", ContentUpload: graphql.OmittableOf(&id)},
		})}})
	})
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("err = %v, want the upload refused as too large", err)
	}
}

// A particle artifact is read back from its download URL.
func TestAParticleArtifactIsReadFromItsDownloadURL(t *testing.T) {
	r, _ := configTestResolver(t)
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	useBlobBackend(r, files, 64)
	ctx := uploadServer(t, r)
	tarball := particleArtifactZip(t)
	id := upload(t, ctx, r, tarball, false)
	artifact, err := uploadParticleArtifactIn(t, ctx, r, id)
	if err != nil {
		t.Fatal(err)
	}
	download, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (string, error) {
		return r.ParticleArtifact().DownloadURL(ctx, artifact)
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(download)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(body, tarball) {
		t.Errorf("the download URL gives %d bytes, want the %d of the artifact", len(body), len(tarball))
	}
}

// Text of a skill file and a script are at most 64 KiB; larger content is
// given as an upload.
func TestTextOverTheFieldLimitIsRefused(t *testing.T) {
	skills := skillTestResolver(t)
	large := strings.Repeat("a", maxContentFieldSize+1)
	_, err := inTx(t, skills.db, func(ctx context.Context) (*configuration.Skill, error) {
		return skills.Mutation().CreateSkill(ctx, model.NewSkill{Source: &model.SkillSource{Files: graphql.OmittableOf([]*model.SkillSourceFile{
			{Path: "SKILL.md", Text: graphql.OmittableOf(&large)},
		})}})
	})
	if err == nil || !strings.Contains(err.Error(), "contentUpload") {
		t.Errorf("a skill file of more than 64 KiB of text: err = %v, want it refused", err)
	}

	hooks := webhookHandlerTestResolver(t)
	script := "export function handle() {}\n//"
	script += strings.Repeat("a", maxContentFieldSize-len(script))
	if _, err := hooks.checkWebhookHandlerCode(t.Context(), configuration.WebhookHandlerTypeJavaScript, webhookHandlerCodeSource{script: &script}); err != nil {
		t.Errorf("a script of 64 KiB: %v", err)
	}
	script += "a"
	if _, err := hooks.checkWebhookHandlerCode(t.Context(), configuration.WebhookHandlerTypeJavaScript, webhookHandlerCodeSource{script: &script}); err == nil || !strings.Contains(err.Error(), "codeUpload") {
		t.Errorf("a script of more than 64 KiB: err = %v, want it refused", err)
	}
}
