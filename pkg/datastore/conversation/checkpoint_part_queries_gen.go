// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type CheckpointPartQueries struct {
	*generatedCheckpointPartQueries
}

func NewCheckpointPartQueries(db modelg.DB) CheckpointPartQueries {
	return CheckpointPartQueries{&generatedCheckpointPartQueries{db}}
}

type generatedCheckpointPartQueries struct {
	db modelg.DB
}

func (q *generatedCheckpointPartQueries) getDb() modelg.DB {
	return q.db
}

var _ checkpointPartQueries = (*generatedCheckpointPartQueries)(nil)

func (q *generatedCheckpointPartQueries) insertCheckpointPart(ctx context.Context, checkpointID CheckpointID, idx int, part serializable.Value) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO checkpoint_part(checkpoint_id, idx, part) VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("idx", idx)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("part", converters.SerializableValueValuer(part))
	sqlText__ += " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
