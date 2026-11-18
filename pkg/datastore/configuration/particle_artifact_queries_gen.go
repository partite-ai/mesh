// Generated source. DO NOT EDIT
package configuration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/modelg"
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ParticleArtifactQueries struct {
	*generatedParticleArtifactQueries
}

func NewParticleArtifactQueries(db modelg.DB) ParticleArtifactQueries {
	return ParticleArtifactQueries{&generatedParticleArtifactQueries{db}}
}

type generatedParticleArtifactQueries struct {
	db modelg.DB
}

func (q *generatedParticleArtifactQueries) getDb() modelg.DB {
	return q.db
}

var _ particleArtifactQueries = (*generatedParticleArtifactQueries)(nil)

func (q *generatedParticleArtifactQueries) CreateParticleArtifact(ctx context.Context, params *ParticleArtifactCreateParams) (*ParticleArtifact, error) {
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

	sqlText__ += "INSERT INTO particle_artifact ( "
	sqlText__ += "name, "
	sqlText__ += "version, "
	sqlText__ += "manifest_json, "
	sqlText__ += "blob_id, "
	sqlText__ += "artifact_sha256, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("version", params.Version)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("manifest_json", params.ManifestJSON)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("blob_id", converters.EntityIDValuer(params.BlobID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("artifact_sha256", params.ArtifactSHA256)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING id, name, version, manifest_json, blob_id, artifact_sha256, created_at; "

	var result__ ParticleArtifact

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.EntityIDScanner(&result__.BlobID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return &result__, err__
		}

		if targets__ == nil {

			cols__, err__ := row__.Columns()
			if err__ != nil {
				return &result__, err__
			}

			targets__ = make([]any, len(cols__))
			for i__, colName__ := range cols__ {
				switch colName__ {

				case "id":
					targets__[i__] = cvt__0

				case "name":
					targets__[i__] = &result__.Name

				case "version":
					targets__[i__] = &result__.Version

				case "manifest_json":
					targets__[i__] = &result__.ManifestJSON

				case "blob_id":
					targets__[i__] = cvt__4

				case "artifact_sha256":
					targets__[i__] = &result__.ArtifactSHA256

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				default:
					if !strings.HasPrefix(colName__, "$$") {
						return &result__, fmt.Errorf("unexpected column %s", colName__)
					}
					contextVarTarget__ := modelg.ContextVarsFromContext(ctx).GetScanTarget(colName__[2:])
					if contextVarTarget__ == nil {
						var dummy any
						contextVarTarget__ = &dummy
					}
					targets__[i__] = contextVarTarget__
				}
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return &result__, err
		}
		return &result__, nil
	}

	return &result__, sql.ErrNoRows

}

func (q *generatedParticleArtifactQueries) DeleteOrphanParticleArtifactsOlderThan(ctx context.Context, threshold time.Time) ([]ParticleArtifactID, error) {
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

	sqlText__ += "DELETE FROM particle_artifact "
	sqlText__ += "WHERE created_at < "
	sqlText__ += vars__.CreatePlaceholder("threshold", threshold)
	sqlText__ += " "
	sqlText__ += "AND id NOT IN (SELECT active_artifact_id FROM installed_particle) "
	sqlText__ += "RETURNING id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []ParticleArtifactID

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		var result__ ParticleArtifactID

		cvt__ := converters.EntityIDScanner(&result__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		targets__ = []any{

			cvt__,
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, result__)

	}

	return allRows__, nil

}

func (q *generatedParticleArtifactQueries) DeleteParticleArtifact(ctx context.Context, id ParticleArtifactID) error {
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

	sqlText__ += "DELETE FROM particle_artifact WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedParticleArtifactQueries) GetParticleArtifact(ctx context.Context, id ParticleArtifactID) (*ParticleArtifact, error) {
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

	sqlText__ += "SELECT id, name, version, manifest_json, blob_id, artifact_sha256, created_at "
	sqlText__ += "FROM particle_artifact "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ ParticleArtifact

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.EntityIDScanner(&result__.BlobID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return &result__, err__
		}

		if targets__ == nil {

			cols__, err__ := row__.Columns()
			if err__ != nil {
				return &result__, err__
			}

			targets__ = make([]any, len(cols__))
			for i__, colName__ := range cols__ {
				switch colName__ {

				case "id":
					targets__[i__] = cvt__0

				case "name":
					targets__[i__] = &result__.Name

				case "version":
					targets__[i__] = &result__.Version

				case "manifest_json":
					targets__[i__] = &result__.ManifestJSON

				case "blob_id":
					targets__[i__] = cvt__4

				case "artifact_sha256":
					targets__[i__] = &result__.ArtifactSHA256

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				default:
					if !strings.HasPrefix(colName__, "$$") {
						return &result__, fmt.Errorf("unexpected column %s", colName__)
					}
					contextVarTarget__ := modelg.ContextVarsFromContext(ctx).GetScanTarget(colName__[2:])
					if contextVarTarget__ == nil {
						var dummy any
						contextVarTarget__ = &dummy
					}
					targets__[i__] = contextVarTarget__
				}
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return &result__, err
		}
		return &result__, nil
	}

	return &result__, sql.ErrNoRows

}
