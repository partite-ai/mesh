// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"encoding/json"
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

type BoundaryDecisionQueries struct {
	*generatedBoundaryDecisionQueries
}

func NewBoundaryDecisionQueries(db modelg.DB) BoundaryDecisionQueries {
	return BoundaryDecisionQueries{&generatedBoundaryDecisionQueries{db}}
}

type generatedBoundaryDecisionQueries struct {
	db modelg.DB
}

func (q *generatedBoundaryDecisionQueries) getDb() modelg.DB {
	return q.db
}

var _ boundaryDecisionQueries = (*generatedBoundaryDecisionQueries)(nil)

func (q *generatedBoundaryDecisionQueries) CreateBoundaryDecision(ctx context.Context, decisionID string, action string, outcome string, trace json.RawMessage, decidedAt time.Time) error {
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

	sqlText__ += "INSERT INTO boundary_decision (decision_id, action, outcome, trace, decided_at) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("decision_id", decisionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("action", action)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("outcome", outcome)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("trace", trace)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("decided_at", decidedAt)
	sqlText__ += " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedBoundaryDecisionQueries) GetBoundaryDecision(ctx context.Context, decisionID string) (*BoundaryDecision, error) {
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

	sqlText__ += "SELECT * FROM boundary_decision WHERE decision_id = "
	sqlText__ += vars__.CreatePlaceholder("decision_id", decisionID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ BoundaryDecision

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.Trace)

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

				case "decision_id":
					targets__[i__] = &result__.DecisionID

				case "action":
					targets__[i__] = &result__.Action

				case "outcome":
					targets__[i__] = &result__.Outcome

				case "trace":
					targets__[i__] = cvt__4

				case "decided_at":
					targets__[i__] = &result__.DecidedAt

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
