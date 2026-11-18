package particle

import (
	"bytes"
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
	prt "github.com/partite-ai/particles/runtime"
)

// A Runner runs particles. Run turns a call the ToolExecutor prepared into the
// request the agent's work performs and commits, and Resume continues a call
// that a request of the Runner's suspended. RunNow makes a call and waits for
// its outcome, for a caller that answers with it, such as an operator trying
// a tool; its results mean what PreparedCall.Run's do. Ping runs a health
// check and waits for its outcome; its results mean what PreparedPing.Run's
// do.
type Runner interface {
	Run(ctx context.Context, call *PreparedCall) (externaltool.ToolRequest, error)
	Resume(ctx context.Context, req *externaltool.ResumeRequest) (externaltool.ToolRequest, error)
	RunNow(ctx context.Context, call *PreparedCall) (out []byte, failure error, err error)
	Ping(ctx context.Context, ping *PreparedPing) (*prt.PingResult, *prt.HealthError, error)
}

// InProcessRunner runs particles in this process; a call made with Run runs
// in Perform. Each operation on a particle's KV runs in a transaction of its
// own on db.
type InProcessRunner struct {
	db *tx.DB
}

var _ Runner = (*InProcessRunner)(nil)

func NewInProcessRunner(db *tx.DB) *InProcessRunner {
	return &InProcessRunner{db: db}
}

func (r *InProcessRunner) Run(_ context.Context, call *PreparedCall) (externaltool.ToolRequest, error) {
	return externaltool.NoCommitToolRequest(func(ctx context.Context) (*externaltool.CallResponse, error) {
		out, failure, err := call.Run(ctx, r.db)
		if err != nil {
			return nil, err
		}
		return ToolResponse(out, failure), nil
	}), nil
}

func (r *InProcessRunner) Resume(context.Context, *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return nil, externaltool.ErrNeverSuspends
}

func (r *InProcessRunner) RunNow(ctx context.Context, call *PreparedCall) ([]byte, error, error) {
	return call.Run(ctx, r.db)
}

func (r *InProcessRunner) Ping(ctx context.Context, ping *PreparedPing) (*prt.PingResult, *prt.HealthError, error) {
	return ping.Run(ctx)
}

// ToolResponse is the reply to a call whose tool produced out, or failed with
// failure.
func ToolResponse(out []byte, failure error) *externaltool.CallResponse {
	if failure != nil {
		return &externaltool.CallResponse{
			Output:  []any{serializable.VString(failure.Error())},
			IsError: true,
		}
	}
	if len(out) == 0 {
		return &externaltool.CallResponse{}
	}
	v, err := serializable.ReadRawJSON(bytes.NewReader(out))
	if err != nil {
		return &externaltool.CallResponse{
			Output:  []any{serializable.VString(fmt.Sprintf("particle tool returned invalid JSON: %v", err))},
			IsError: true,
		}
	}
	if v == nil {
		return &externaltool.CallResponse{}
	}
	return &externaltool.CallResponse{Output: []any{v}}
}
