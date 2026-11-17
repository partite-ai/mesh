package graph

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

func TestCheckPageSize(t *testing.T) {
	for first, ok := range map[int]bool{-1: false, 0: true, 100: true, MaxPageSize: true, MaxPageSize + 1: false} {
		if err := CheckPageSize(first); (err == nil) != ok {
			t.Errorf("CheckPageSize(%d) = %v, want ok %v", first, err, ok)
		}
	}
}

// A list that pages on its own refuses a page over the limit before it reads
// anything.
func TestAListRefusesAPageOverTheLimit(t *testing.T) {
	r := &queryResolver{&Resolver{}}
	ctx := context.Background()
	store := common.EntityID[configuration.MemoryStore](1)
	if _, err := r.Traces(ctx, MaxPageSize+1, nil, model.TraceOrderByCreatedAt, model.OrderDesc, nil, nil); err == nil {
		t.Error("traces answered a page over the limit")
	}
	if _, err := r.MemoryFacts(ctx, store, MaxPageSize+1, nil, model.MemoryFactOrderByWritten, model.OrderDesc, nil, nil, nil, nil, nil, nil); err == nil {
		t.Error("memory facts answered a page over the limit")
	}
}

// A body of up to the limit is read whole, and a larger one, JSON or
// multipart, is refused before the handler runs.
func TestLimitRequestBody(t *testing.T) {
	var got string
	handler := LimitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	}))

	atLimit := `{"query":"{ meshes { totalCount } }"}`
	atLimit += strings.Repeat(" ", maxBodyBytes-len(atLimit))
	req := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(atLimit))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got != atLimit {
		t.Errorf("the handler read %d bytes of a body at the limit, want all %d", len(got), len(atLimit))
	}

	for _, contentType := range []string{"application/json", "multipart/form-data; boundary=x"} {
		got = ""
		req := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(strings.Repeat(" ", maxBodyBytes+1)))
		req.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge || got != "" {
			t.Errorf("%s: status %d, handler read %d bytes; want 413 and no handler", contentType, w.Code, len(got))
		}
	}
}

// Each root field holds a database connection while it runs, so at most Limit
// of one operation run at once, and every one of them still runs.
func TestConcurrentRootFieldLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit := ConcurrentRootFieldLimit{Limit: MaxConcurrentRootFields}
		var opCtx context.Context
		limit.InterceptOperation(context.Background(), func(ctx context.Context) graphql.ResponseHandler {
			opCtx = ctx
			return nil
		})

		var mu sync.Mutex
		running, most, ran := 0, 0, 0
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				limit.InterceptRootField(opCtx, func(context.Context) graphql.Marshaler {
					mu.Lock()
					running++
					most = max(most, running)
					mu.Unlock()
					time.Sleep(time.Second)
					mu.Lock()
					running--
					ran++
					mu.Unlock()
					return graphql.Null
				})
			})
		}
		wg.Wait()
		if most != MaxConcurrentRootFields || ran != 10 {
			t.Errorf("at most %d ran at once and %d ran in all; want %d at once and all 10", most, ran, MaxConcurrentRootFields)
		}
	})
}
