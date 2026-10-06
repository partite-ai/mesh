package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/partite-ai/mesh/pkg/remotestore"
)

// A file is fetched from the remote store when the agent asks for it. A 404
// means the skill has no file at the path.
func TestRemoteSkillFileReaderReadsOneFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/skills/cskl_1/file" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		path := r.URL.Query().Get("path")
		if path != "examples/pond.md" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(remotestore.SkillFileInfo{Path: path, Content: "An old silent pond"})
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	reader := remoteSkillFileReader{&remoteStoreClient{baseURL: serverURL}}

	content, found, err := reader.ReadSkillFile(context.Background(), "cskl_1", "examples/pond.md")
	if err != nil || !found || content != "An old silent pond" {
		t.Errorf("ReadSkillFile() = %q, %v, %v", content, found, err)
	}

	_, found, err = reader.ReadSkillFile(context.Background(), "cskl_1", "examples/missing.md")
	if err != nil || found {
		t.Errorf("a missing file: found = %v, err = %v", found, err)
	}
}
