package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
)

// remoteSkillFileReader reads the content of a skill file from the remote
// store when an agent asks for it.
type remoteSkillFileReader struct {
	rsc *remoteStoreClient
}

var _ skill.FileReader = remoteSkillFileReader{}

func (r remoteSkillFileReader) ReadSkillFile(ctx context.Context, skillID string, path string) (string, bool, error) {
	var info remotestore.SkillFileInfo
	err := r.rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/skills/%s/file", url.PathEscape(skillID)),
		Query:  url.Values{"path": {path}},
		Target: &info,
	})
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("fetch skill file: %w", err)
	}
	return info.Content, true, nil
}
