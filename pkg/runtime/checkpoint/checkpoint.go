package checkpoint

import (
	"context"
	"iter"

	"github.com/partite-ai/mesh/pkg/serializable"
)

type ID string

type Checkpoint interface {
	ID() ID
	NodeID() string
	NodeState() serializable.Value
	ResponseLinks() []*ResponseLink
	GetActionResults(ctx context.Context) (iter.Seq[ActionResult], error)
	CompleteAction(ctx context.Context, actionID string, results []serializable.Value, isError bool) (bool, error)
}

type ResponseLink struct {
	LinkID                string
	ResponseName          string
	CompletedCheckpointID ID
	CompletedActionID     string
}

type ActionStatus string

const (
	ActionStatusPending  ActionStatus = "pending"
	ActionStatusComplete ActionStatus = "complete"
)

type ActionType string

const (
	ActionTypeExecuteAgent ActionType = "executeAgent"
	ActionTypeCallTool     ActionType = "callTool"
	ActionTypeRespond      ActionType = "respond"
)

type Action struct {
	ActionID   string
	Status     ActionStatus
	ActionType ActionType
	Target     serializable.Value
	Input      serializable.Value
	Results    []serializable.Value
	IsError    bool
}

type ActionResult interface {
	ActionID() string
	Results() []serializable.Value
	IsError() bool
}

type SimpleActionResult struct {
	actionID string
	results  []serializable.Value
	isError  bool
}

func NewSimpleActionResult(actionID string, results []serializable.Value, isError bool) *SimpleActionResult {
	return &SimpleActionResult{
		actionID: actionID,
		results:  results,
		isError:  isError,
	}
}

func (s *SimpleActionResult) ActionID() string {
	return s.actionID
}

func (s *SimpleActionResult) Results() []serializable.Value {
	return s.results
}

func (s *SimpleActionResult) IsError() bool {
	return s.isError
}
