package conversation

import "github.com/partite-ai/mesh/pkg/serializable"

// The kinds of task. A task is something a request waits on a user for. Its
// kind says what is shown and what answers it; what started it, and what is
// done with the answer, is up to whatever started it.
const (
	// TaskKindClientTask is a form the user fills in, such as one an agent
	// opens with a task tool.
	TaskKindClientTask = "client_task"
	// TaskKindToolCallApproval asks the user whether a tool call may be made.
	TaskKindToolCallApproval = "tool_call_approval"
)

// TaskData is what a task output holds.
type TaskData struct {
	Kind string
	// ResponseSchema is the JSON schema of what completes the task.
	ResponseSchema serializable.Value
	// Details are what the task shows, by its kind: for a client task its
	// name, input and presentations; for a tool call approval the tool, its
	// arguments, the message and the decision ID.
	Details serializable.VMap
}

// Value is the task data as a task output holds it: its kind, its response
// schema, and its details under the name of its kind.
func (d TaskData) Value() serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "kind", Value: serializable.VString(d.Kind)},
		serializable.ObjectProperty{Key: "response_schema", Value: d.ResponseSchema},
		serializable.ObjectProperty{Key: d.Kind, Value: d.Details},
	)
}

// ReadTaskData reads a task output's data. A task written before tasks had
// kinds is a client task.
func ReadTaskData(data serializable.Value) TaskData {
	fields, ok := data.(serializable.VMap)
	if !ok {
		return TaskData{Kind: TaskKindClientTask, Details: serializable.NewMap()}
	}
	kind, ok := serializable.GetMapValue[string](fields, "kind")
	if !ok {
		name, _ := fields.Get("task_type")
		input, _ := fields.Get("input")
		presentations, _ := fields.Get("presentations")
		schema, _ := fields.Get("output_schema")
		return TaskData{
			Kind:           TaskKindClientTask,
			ResponseSchema: schema,
			Details: serializable.NewMap(
				serializable.ObjectProperty{Key: "name", Value: name},
				serializable.ObjectProperty{Key: "input", Value: input},
				serializable.ObjectProperty{Key: "presentations", Value: presentations},
			),
		}
	}
	schema, _ := fields.Get("response_schema")
	details, _ := serializable.GetMapValue[serializable.VMap](fields, kind)
	if details == nil {
		details = serializable.NewMap()
	}
	return TaskData{Kind: kind, ResponseSchema: schema, Details: details}
}
