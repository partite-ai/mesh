package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
)

// localSkillFileReader reads the content of a skill file from the
// configuration database and its blob store when an agent asks for it. The
// call runs in the transaction of the action that made it.
type localSkillFileReader struct {
	queries configuration.SkillFileQueries
	blobs   *blob.Store[configuration.BlobID]
}

var _ skill.FileReader = localSkillFileReader{}

func (r localSkillFileReader) ReadSkillFile(ctx context.Context, skillID string, path string) (string, int64, bool, error) {
	id, err := common.ParseID[configuration.Skill](skillID)
	if err != nil {
		return "", 0, false, fmt.Errorf("%q is not a skill id: %w", skillID, err)
	}
	f, err := r.queries.GetSkillFileByPath(ctx, id, path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	body, size, err := r.blobs.Open(ctx, f.BlobID)
	if err != nil {
		return "", 0, false, err
	}
	defer body.Close()
	content, err := skill.ReadFileStart(body)
	if err != nil {
		return "", 0, false, err
	}
	return content, size, true, nil
}
