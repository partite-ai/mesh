package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
)

// remoteSkillFileReader reads the content of a skill file from the remote
// store when an agent asks for it.
type remoteSkillFileReader struct {
	rsc *remoteStoreClient
}

var _ skill.FileReader = remoteSkillFileReader{}

func (r remoteSkillFileReader) ReadSkillFile(ctx context.Context, skillID string, path string) (string, int64, bool, error) {
	var info remotestore.SkillFileInfo
	err := r.rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/skills/%s/file", url.PathEscape(skillID)),
		Query:  url.Values{"path": {path}},
		Target: &info,
	})
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, fmt.Errorf("fetch skill file: %w", err)
	}
	size := info.Size
	if size == 0 {
		size = int64(len(info.Content))
	}
	// A server older than the limit sends the whole file.
	content, err := skill.ReadFileStart(strings.NewReader(info.Content))
	if err != nil {
		return "", 0, false, err
	}
	return content, size, true, nil
}
