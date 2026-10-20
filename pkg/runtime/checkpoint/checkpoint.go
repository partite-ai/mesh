package checkpoint

import (
	"errors"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type ID string

// ErrNotDue is returned when work is no longer due: the step it would take has
// been taken, the action it would complete has a result, or the request ended.
var ErrNotDue = errors.New("work is not due")

type ResponseLink struct {
	LinkID                string
	ResponseName          string
	CompletedCheckpointID ID
	CompletedActionID     string
}

type ActionType string

const (
	ActionTypeExecuteAgent ActionType = "executeAgent"
	ActionTypeCallTool     ActionType = "callTool"
	ActionTypeRespond      ActionType = "respond"
)

// An Action is something a checkpoint waits on: a tool call, a link to another
// node, or a response to the node that called this one.
type Action struct {
	ActionID   string
	ActionType ActionType
	Target     serializable.Value
	Input      serializable.Value
}

// A Result is what an action produced.
type Result struct {
	ActionID string
	Results  []serializable.Value
	IsError  bool
}

// A Failure records a step that failed with an error that is retried.
type Failure struct {
	Error   string
	RetryAt time.Time

	// Attempt counts the failures in a row that end with this one.
	Attempt int
}

// A Checkpoint is one point in a node entry. A node entry is a chain of
// checkpoints: the entry checkpoint, then one child for each step the node took.
// A checkpoint never changes once it is written. What happens to its actions is
// recorded beside it, as results and suspensions.
type Checkpoint struct {
	ID            ID
	RequestID     conversation.RequestID
	NodeID        string
	ResponseLinks []*ResponseLink

	// Parent is the checkpoint the step that wrote this one was taken from. It
	// is empty for an entry checkpoint.
	Parent ID

	// Entry is the first checkpoint of the node entry. It is ID for an entry
	// checkpoint.
	Entry ID
	Depth int

	// Final is set when the checkpoint holds an action that ends the node
	// entry: a response, or a link that transfers control.
	Final bool

	// Failure is set when the checkpoint records a failed step.
	Failure *Failure

	Actions []*Action
}

// New is what a new checkpoint is written with. Parent is empty for an entry
// checkpoint.
type New struct {
	RequestID     conversation.RequestID
	NodeID        string
	ResponseLinks []*ResponseLink
	Parent        ID
	Final         bool
	Failure       *Failure

	// Parts are what the checkpoint adds to the history of its node entry.
	Parts   []serializable.Value
	Actions []*Action
}

// State is a checkpoint with what has happened to its actions since.
type State struct {
	*Checkpoint
	Results map[string]*Result
	// Suspended are the actions waiting now: their latest suspension has no
	// response yet.
	Suspended map[string]bool
	// Resumptions are what each action whose latest suspension has its
	// response resumes with.
	Resumptions map[string]*Resumption
	HasChild    bool
}

// A Resumption is an action's latest suspension, with the response it waited
// for.
type Resumption struct {
	WaitName string
	State    serializable.Value
	Response externaltool.ResumeResponse
}

func (s *State) Action(actionID string) (*Action, bool) {
	for _, a := range s.Actions {
		if a.ActionID == actionID {
			return a, true
		}
	}
	return nil, false
}

// Outstanding counts the actions that have no result yet, suspended or not.
func (s *State) Outstanding() int {
	n := 0
	for _, a := range s.Actions {
		if _, ok := s.Results[a.ActionID]; !ok {
			n++
		}
	}
	return n
}

// StepDue reports whether the node's next step is to be taken from this
// checkpoint.
func (s *State) StepDue() bool {
	return !s.HasChild && !s.Final && s.Outstanding() == 0
}

// ToolCallDue reports whether an action is to be performed.
func (s *State) ToolCallDue(actionID string) bool {
	if _, ok := s.Action(actionID); !ok {
		return false
	}
	_, done := s.Results[actionID]
	return !done && !s.Suspended[actionID]
}

// ResultDue reports whether an action can still take a result.
func (s *State) ResultDue(actionID string) bool {
	if _, ok := s.Action(actionID); !ok {
		return false
	}
	_, done := s.Results[actionID]
	return !done
}

// OrderedResults are the results of the checkpoint's actions, in the order of
// the actions.
func (s *State) OrderedResults() []*Result {
	results := make([]*Result, 0, len(s.Actions))
	for _, a := range s.Actions {
		if r, ok := s.Results[a.ActionID]; ok {
			results = append(results, r)
		}
	}
	return results
}
