// Package externaltooltest runs tool calls in tests the way the mesh runs
// them: prepared, performed, then committed.
package externaltooltest

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// InTx runs fn in a transaction: read-only for preparing a call, and a write
// transaction for committing it. A nil InTx runs fn as it is.
type InTx func(ctx context.Context, readOnly bool, fn func(ctx context.Context) error) error

// Result is what one call produced: a reply, or the token a suspended call
// waits with.
type Result struct {
	Response    *externaltool.CallResponse
	Suspended   bool
	ResumeToken serializable.Value
}

// Token is the resume token a suspended call is given.
var Token serializable.Value = serializable.VString("test-resume-token")

// Run prepares, performs and commits a call. An error from Perform is the tool
// failing, and comes back as an error response. req is the request the commit
// writes through, and may be nil for a tool that writes nothing.
func Run(ctx context.Context, executor externaltool.ToolExecutor, call *externaltool.CallRequest, req conversation.Request, inTx InTx) (*Result, error) {
	if inTx == nil {
		inTx = func(ctx context.Context, _ bool, fn func(ctx context.Context) error) error { return fn(ctx) }
	}

	var prepared externaltool.ToolRequest
	if err := inTx(ctx, true, func(ctx context.Context) error {
		var err error
		prepared, err = executor.PrepareToolRequest(ctx, call)
		return err
	}); err != nil {
		return nil, err
	}

	if err := prepared.Perform(ctx); err != nil {
		return &Result{Response: &externaltool.CallResponse{
			Output:  []any{serializable.VString(err.Error())},
			IsError: true,
		}}, nil
	}

	var out Result
	err := inTx(ctx, false, func(ctx context.Context) error {
		suspend, suspended := externaltool.NewSuspend(Token)
		result, err := prepared.Commit(ctx, req, suspend)
		if err != nil {
			return err
		}
		if result.IsSuspended() {
			out = Result{Suspended: true, ResumeToken: Token}
			return nil
		}
		if suspended() {
			return fmt.Errorf("the call suspended but returned a reply")
		}
		response, _ := result.Reply()
		out = Result{Response: response}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
