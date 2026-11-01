// Generated source. DO NOT EDIT
package trace

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type TraceSnapshotQueries struct {
	*generatedTraceSnapshotQueries
}

func NewTraceSnapshotQueries(db modelg.DB) TraceSnapshotQueries {
	return TraceSnapshotQueries{&generatedTraceSnapshotQueries{db}}
}

type generatedTraceSnapshotQueries struct {
	db modelg.DB
}

func (q *generatedTraceSnapshotQueries) getDb() modelg.DB {
	return q.db
}

var _ traceSnapshotQueries = (*generatedTraceSnapshotQueries)(nil)

func (q *generatedTraceSnapshotQueries) CreateSnapshot(ctx context.Context, params *TraceSnapshotCreateParams) (*TraceSnapshot, error) {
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

	sqlText__ += "INSERT INTO trace_snapshot ( "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "mesh_id, "
	sqlText__ += "mesh_version_id, "
	sqlText__ += "mesh_version_ordinal, "
	sqlText__ += "mesh_config, "
	sqlText__ += "hash, "
	sqlText__ += "created_at "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", converters.OptionalValuer(params.Description, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(params.MeshID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(params.MeshVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_ordinal", params.MeshVersionOrdinal)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mesh_config", converters.JSONValuer(params.MeshConfig))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("hash", params.Hash)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT DO NOTHING "
	sqlText__ += "RETURNING *; "

	var result__ TraceSnapshot

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.JSONScanner(&result__.MeshConfig)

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

				case "description":
					targets__[i__] = cvt__2

				case "mesh_id":
					targets__[i__] = cvt__3

				case "mesh_version_id":
					targets__[i__] = cvt__4

				case "mesh_version_ordinal":
					targets__[i__] = &result__.MeshVersionOrdinal

				case "mesh_config":
					targets__[i__] = cvt__6

				case "hash":
					targets__[i__] = &result__.Hash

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

func (q *generatedTraceSnapshotQueries) GetByID(ctx context.Context, id TraceSnapshotID) (*TraceSnapshot, error) {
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

	sqlText__ += "SELECT * FROM trace_snapshot WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceSnapshot

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.JSONScanner(&result__.MeshConfig)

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

				case "description":
					targets__[i__] = cvt__2

				case "mesh_id":
					targets__[i__] = cvt__3

				case "mesh_version_id":
					targets__[i__] = cvt__4

				case "mesh_version_ordinal":
					targets__[i__] = &result__.MeshVersionOrdinal

				case "mesh_config":
					targets__[i__] = cvt__6

				case "hash":
					targets__[i__] = &result__.Hash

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

func (q *generatedTraceSnapshotQueries) deleteUnusedSnapshots(ctx context.Context, lock LockMode) error {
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

	sqlText__ += "DELETE FROM trace_snapshot "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += "SELECT id FROM trace_snapshot "
	sqlText__ += "WHERE NOT EXISTS (SELECT 1 FROM trace WHERE trace.snapshot_id = trace_snapshot.id) "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return lock.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceSnapshotQueries) getSnapshotIDByHash(ctx context.Context, hash string, lock LockMode) (*TraceSnapshotID, error) {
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

	sqlText__ += "SELECT id FROM trace_snapshot WHERE hash = "
	sqlText__ += vars__.CreatePlaceholder("hash", hash)
	sqlText__ += " "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return lock.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	var result__ TraceSnapshotID

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.EntityIDScanner(&result__, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return &result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				cvt__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return &result__, err
		}
		return &result__, nil
	}

	return &result__, sql.ErrNoRows

}
