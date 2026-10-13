package runtime_test

import (
	"context"
	stderrors "errors"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// Updates that each end a request run one after another, so exactly one ends
// it and the others see that it is no longer active.
func TestConcurrentUpdatesEndARequestOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	requestID := conversation.RequestID(req.ID.ExternalRepresentation())

	const updaters = 8
	errs := make([]error, updaters)
	var wg sync.WaitGroup
	for i := range updaters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				if i%2 == 0 {
					return struct{}{}, conv.CancelRequest(ctx, requestID)
				}
				return struct{}{}, conv.UpdateRequest(ctx, requestID, func(ctx context.Context, r conversation.Request) error {
					return r.AddResponse(ctx, serializable.VString("done"))
				})
			})
		}()
	}
	wg.Wait()

	ended := 0
	for i, err := range errs {
		switch {
		case err == nil:
			ended++
		case !stderrors.Is(err, conversation.ErrRequestNotActive):
			t.Errorf("updater %d: %v", i, err)
		}
	}
	if ended != 1 {
		t.Fatalf("%d updates ended the request, want 1", ended)
	}

	var final int
	for output, err := range cs.GetRequestOutputs(ctx, conv.InternalID, req.ID, conversation.GetRequestOutputsOptionNonBlocking{}, runtime.LoadInNewTx(txDB)) {
		if err != nil {
			t.Fatalf("outputs: %v", err)
		}
		if output.OutputType == conversation.RequestOutputTypeCancelled || output.OutputType == conversation.RequestOutputTypeResponse {
			final++
		}
	}
	if final != 1 {
		t.Errorf("the request has %d final outputs, want 1", final)
	}
}
