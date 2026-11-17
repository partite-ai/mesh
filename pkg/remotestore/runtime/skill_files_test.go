package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
)

// A file is fetched from the remote store when the agent asks for it. A 404
// means the skill has no file at the path.
func TestRemoteSkillFileReaderReadsOneFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/skills/cskl_1/file" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		path := r.URL.Query().Get("path")
		switch path {
		case "examples/pond.md":
			_ = json.NewEncoder(w).Encode(remotestore.SkillFileInfo{Path: path, Content: "An old silent pond", Size: 18})
		case "examples/cut.md":
			_ = json.NewEncoder(w).Encode(remotestore.SkillFileInfo{Path: path, Content: "An old", Size: 1 << 20})
		case "examples/old-server.md":
			// A server older than the limit sends the whole file, and no size.
			_ = json.NewEncoder(w).Encode(remotestore.SkillFileInfo{Path: path, Content: strings.Repeat("a", skill.MaxFileSize+10)})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	reader := remoteSkillFileReader{&remoteStoreClient{baseURL: serverURL}}

	content, size, found, err := reader.ReadSkillFile(context.Background(), "cskl_1", "examples/pond.md")
	if err != nil || !found || content != "An old silent pond" || size != 18 {
		t.Errorf("ReadSkillFile() = %q, %d, %v, %v", content, size, found, err)
	}
	content, size, _, err = reader.ReadSkillFile(context.Background(), "cskl_1", "examples/cut.md")
	if err != nil || content != "An old" || size != 1<<20 {
		t.Errorf("the start of a large file = %q, %d, %v", content, size, err)
	}
	content, size, _, err = reader.ReadSkillFile(context.Background(), "cskl_1", "examples/old-server.md")
	if err != nil || len(content) != skill.MaxFileSize || size != skill.MaxFileSize+10 {
		t.Errorf("a whole large file = %d bytes, size %d, %v", len(content), size, err)
	}

	_, _, found, err = reader.ReadSkillFile(context.Background(), "cskl_1", "examples/missing.md")
	if err != nil || found {
		t.Errorf("a missing file: found = %v, err = %v", found, err)
	}
}
