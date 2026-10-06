package runtime_test

import (
	"context"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convstore "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	conversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/optional"
	"reflect"
	"testing"
	"time"
)

func TestRequestWindowOptionalTagExclusion(t *testing.T) {
	store, db := setupRecordingStore(t, &fakeRecorder{})
	_, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		convo, err := store.NewConversation(ctx, "mesh", "version")
		if err != nil {
			return struct{}{}, err
		}
		for _, tags := range [][]*conversation.Tag{
			{{Name: "partite.request.source", Value: "eval_suite"}},
			{{Name: "team", Value: "qa"}},
			{{Name: "team", Value: "other"}},
			nil,
			{{Name: "partite.request.source", Value: "organic"}, {Name: "team", Value: "eval_suite"}},
			{{Name: "partite.request.source", Value: "eval_suite"}, {Name: "team", Value: "qa"}},
			{{Name: "source", Value: "x'); DROP TABLE conversation_request; --"}},
		} {
			if _, err := convo.AddRequest(ctx, "input", jsonValue(t, `{}`), conversation.WithRequestTags(tags)); err != nil {
				return struct{}{}, err
			}
		}
		for _, tc := range []struct {
			name   string
			filter optional.Optional[[]*common.Tag]
			want   []int64
		}{
			{"unset", optional.Optional[[]*common.Tag]{}, []int64{1, 2, 3, 4, 5, 6, 7}},
			{"null", optional.Nil[[]*common.Tag](), []int64{1, 2, 3, 4, 5, 6, 7}},
			{"empty", optional.Of([]*common.Tag{}), []int64{1, 2, 3, 4, 5, 6, 7}},
			{"nil slice", optional.Of([]*common.Tag(nil)), []int64{1, 2, 3, 4, 5, 6, 7}},
			{"suite", optional.Of([]*common.Tag{{Name: "partite.request.source", Value: "eval_suite"}}), []int64{2, 3, 4, 5, 7}},
			{"custom", optional.Of([]*common.Tag{{Name: "team", Value: "qa"}}), []int64{1, 3, 4, 5, 7}},
			{"all tags", optional.Of([]*common.Tag{{Name: "partite.request.source", Value: "eval_suite"}, {Name: "team", Value: "qa"}}), []int64{1, 2, 3, 4, 5, 7}},
			{"bound special characters", optional.Of([]*common.Tag{{Name: "source", Value: "x'); DROP TABLE conversation_request; --"}}), []int64{1, 2, 3, 4, 5, 6}},
		} {
			p := &convstore.RequestWindowParams{MeshID: "mesh", StartTime: time.Now().Add(-time.Hour), EndTime: time.Now().Add(time.Hour), Limit: 1, ExcludedTags: tc.filter}
			got := []int64{}
			for {
				rows, err := convstore.NewConversationRequestQueries(db).FindRequestsByWindow(ctx, p)
				if err != nil {
					return struct{}{}, err
				}
				if len(rows) != 1 {
					t.Fatalf("%s: unexpected page length %d", tc.name, len(rows))
				}
				got = append(got, int64(rows[0].Row.RequestID))
				if rows.IsLast() {
					break
				}
				if len(got) > 7 {
					t.Fatal("paging did not end")
				}
				cursor, ok := rows.EndCursor()
				if !ok {
					t.Fatal("missing cursor")
				}
				p.Cursor = optional.Of(cursor)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
