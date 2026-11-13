package mesh

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

type agentNode struct {
	id                 NodeID
	mesh               *Mesh
	config             agentConfig
	contextProvider    agentcontext.Provider
	links              []*link
	sendThinkingToUser bool
	sendMessagesToUser bool
}

var _ Node = &agentNode{}

func (n *agentNode) nodeID() NodeID {
	return n.id
}

// enter writes the entry checkpoint, which holds the input the agent was
// entered with, and schedules the first call to the model.
func (n *agentNode) enter(ctx context.Context, nc *nodeContext, input serializable.Value, links []*checkpoint.ResponseLink) (checkpoint.ID, error) {
	log.Debug(ctx, "entering agent node", "id", n.id)
	id, err := nc.addCheckpoint(ctx, &checkpoint.New{
		NodeID:        string(n.id),
		ResponseLinks: links,
		Parts:         []serializable.Value{entryInputPart(input)},
	})
	if err != nil {
		return "", err
	}
	return id, nc.dispatch(ctx, checkpoint.StepToken(id), time.Time{})
}

// resume schedules the next call to the model. The results of the actions are
// stored, and the call reads them as tool outputs.
func (n *agentNode) resume(ctx context.Context, nc *nodeContext, cp *checkpoint.State) error {
	log.Debug(ctx, "resuming agent node", "id", n.id)
	return nc.dispatch(ctx, checkpoint.StepToken(cp.ID), time.Time{})
}

// translateAction turns a selected action into what the checkpoint records,
// and reports whether it ends the node entry.
func (n *agentNode) translateAction(sa *selectedAction, responseLinks []*checkpoint.ResponseLink) (*checkpoint.Action, bool, error) {
	switch sa.toolURL.Scheme {
	case "link":
		for _, l := range n.links {
			if l.name == sa.toolURL.Path {
				return &checkpoint.Action{
					ActionID:   sa.callID,
					ActionType: checkpoint.ActionTypeExecuteAgent,
					Target:     serializable.VString(l.id),
					Input:      sa.input,
				}, l.transfersControl, nil
			}
		}
		return nil, false, fmt.Errorf("unknown link: %s", sa.toolURL.Path)
	case "response-link":
		for _, rl := range responseLinks {
			if rl.ResponseName == sa.toolURL.Path {
				return &checkpoint.Action{
					ActionID:   sa.callID,
					ActionType: checkpoint.ActionTypeRespond,
					Target: serializable.NewMap(
						serializable.ObjectProperty{Key: "link_id", Value: serializable.VString(rl.LinkID)},
						serializable.ObjectProperty{Key: "checkpoint_id", Value: serializable.VString(rl.CompletedCheckpointID)},
						serializable.ObjectProperty{Key: "action_id", Value: serializable.VString(rl.CompletedActionID)},
					),
					Input: sa.input,
				}, true, nil
			}
		}
		return nil, false, fmt.Errorf("unknown response link: %s", sa.toolURL.Path)
	default:
		return &checkpoint.Action{
			ActionID:   sa.callID,
			ActionType: checkpoint.ActionTypeCallTool,
			Target: serializable.NewMap(
				serializable.ObjectProperty{Key: "url", Value: serializable.VString(sa.toolURL.String())},
			),
			Input: sa.input,
		}, false, nil
	}
}

func (n *agentNode) link(id string) (*link, bool) {
	for _, l := range n.links {
		if string(l.id) == id {
			return l, true
		}
	}
	return nil, false
}

// entryInputPart holds the input an agent was entered with. The first call
// puts the context parts before it, so it is kept apart from the history until
// then.
func entryInputPart(input serializable.Value) serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "type", Value: serializable.VString("entry_input")},
		serializable.ObjectProperty{Key: "data", Value: input},
	)
}

// offeredToolsPart holds the names of the tools the agent was offered in the
// tool list on its first call. The list never grows after that call, so the
// prompt keeps the same start from one call to the next; a tool that appears
// later is defined in the history instead, where it appeared.
func offeredToolsPart(names []string) serializable.Value {
	values := make([]serializable.Value, len(names))
	for i, name := range names {
		values[i] = serializable.VString(name)
	}
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "type", Value: serializable.VString("offered_tools")},
		serializable.ObjectProperty{Key: "data", Value: serializable.NewList(values...)},
	)
}

// agentHistory is the history of an agent's node entry, read back.
type agentHistory struct {
	// input is what the agent was entered with.
	input serializable.Value

	// parts are the history after the input. They are empty until the first
	// call has been recorded; that call puts the context parts and the input in
	// front.
	parts []model.MessagePart

	// offeredTools are the names of the tools in the tool list of the first
	// call. They are empty until it has been recorded.
	offeredTools []string
}

func (h *agentHistory) started() bool {
	return len(h.parts) > 0
}

func restoreAgentHistory(values []serializable.Value) (*agentHistory, error) {
	var h agentHistory
	rest := make([]serializable.Value, 0, len(values))
	for _, v := range values {
		switch kind, _ := serializable.GetMapValue[string](v, "type"); kind {
		case "entry_input":
			h.input, _ = serializable.GetMapValue[serializable.Value](v, "data")
			continue
		case "offered_tools":
			names, _ := serializable.GetMapValue[serializable.VList](v, "data")
			var err error
			for _, name := range names.Items(&err) {
				if text, ok := name.(serializable.VString); ok {
					h.offeredTools = append(h.offeredTools, string(text))
				}
			}
			if err != nil {
				return nil, err
			}
			continue
		}
		rest = append(rest, v)
	}
	parts, err := restoreMessageParts(serializable.NewList(rest...))
	if err != nil {
		return nil, err
	}
	h.parts = parts
	return &h, nil
}

func encodeMessageParts(parts []model.MessagePart) ([]serializable.Value, error) {
	var enc messageStateEncoder
	for _, part := range parts {
		part.EncodeMessagePart(&enc)
	}
	if enc.err != nil {
		return nil, enc.err
	}
	return enc.vals, nil
}

func restoreMessageParts(v serializable.Value) ([]model.MessagePart, error) {
	list, ok := v.(serializable.VList)
	if !ok {
		return nil, fmt.Errorf("expected list, got %T", v)
	}

	parts := make([]model.MessagePart, 0, list.LengthHint())

	var iterErr error
	for i, item := range list.Items(&iterErr) {
		m, ok := item.(serializable.VMap)
		if !ok {
			return nil, fmt.Errorf("expected map at index %d, got %T", i, item)
		}

		itemType, _ := serializable.GetMapValue[string](m, "type")
		switch itemType {
		case "user_prompt":
			data, ok := serializable.GetMapValue[serializable.Value](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in user_prompt item")
			}
			parts = append(parts, model.NewUserMessagePart(data))
		case "memory":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in memory item")
			}
			description, _ := serializable.GetMapValue[string](data, "description")
			held, ok := serializable.GetMapValue[serializable.VList](data, "records")
			if !ok {
				return nil, fmt.Errorf("missing records field in memory item")
			}
			records := make([]model.MemoryRecord, 0, held.LengthHint())
			var recordErr error
			for j, item := range held.Items(&recordErr) {
				r, ok := item.(serializable.VMap)
				if !ok {
					return nil, fmt.Errorf("expected map at record %d, got %T", j, item)
				}
				kind, _ := serializable.GetMapValue[string](r, "kind")
				text, _ := serializable.GetMapValue[string](r, "text")
				id, _ := serializable.GetMapValue[string](r, "id")
				topic, _ := serializable.GetMapValue[string](r, "topic")
				speaker, _ := serializable.GetMapValue[string](r, "speaker")
				at, _ := serializable.GetMapValue[string](r, "at")
				from, _ := serializable.GetMapValue[string](r, "from")
				until, _ := serializable.GetMapValue[string](r, "until")
				records = append(records, model.MemoryRecord{
					Kind:    model.MemoryKind(kind),
					Text:    text,
					ID:      id,
					Topic:   topic,
					Speaker: speaker,
					At:      restoreTime(at),
					From:    restoreTime(from),
					Until:   restoreTime(until),
				})
			}
			if recordErr != nil {
				return nil, recordErr
			}
			parts = append(parts, model.NewMemoryPart(description, records))
		case "system_instructions":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in system_instructions item")
			}
			sectionName, _ := serializable.GetMapValue[string](data, "section_name")
			text, _ := serializable.GetMapValue[string](data, "text")
			parts = append(parts, model.NewSystemInstructionsPart(sectionName, text))
		case "conversation_history":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in conversation_history item")
			}
			held, ok := serializable.GetMapValue[serializable.VList](data, "turns")
			if !ok {
				return nil, fmt.Errorf("missing turns field in conversation_history item")
			}
			turns := make([]model.ConversationTurn, 0, held.LengthHint())
			var turnErr error
			for j, item := range held.Items(&turnErr) {
				r, ok := item.(serializable.VMap)
				if !ok {
					return nil, fmt.Errorf("expected map at turn %d, got %T", j, item)
				}
				role, _ := serializable.GetMapValue[string](r, "role")
				content, _ := serializable.GetMapValue[string](r, "content")
				sequence, _ := serializable.GetMapValue[int64](r, "sequence")
				name, _ := serializable.GetMapValue[string](r, "name")
				at, _ := serializable.GetMapValue[string](r, "at")
				partial, _ := serializable.GetMapValue[bool](r, "partial")
				turns = append(turns, model.ConversationTurn{
					Role:     model.SpeakerRole(role),
					Content:  content,
					Sequence: sequence,
					Name:     name,
					At:       restoreTime(at),
					Partial:  partial,
				})
			}
			if turnErr != nil {
				return nil, turnErr
			}
			parts = append(parts, model.NewConversationHistoryPart(turns))
		case "model_response":
			data, ok := serializable.GetMapValue[serializable.Value](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in model_response_text item")
			}
			mrp, err := serde.Decode[model.ModelResponsePart](data)
			if err != nil {
				return nil, fmt.Errorf("failed to decode model response part: %w", err)
			}
			parts = append(parts, mrp)
		case "tool_output":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in tool_output item")
			}
			callID, ok := serializable.GetMapValue[string](data, "call_id")
			if !ok {
				return nil, fmt.Errorf("missing call_id field in tool_output item")
			}
			output, ok := serializable.GetMapValue[serializable.VList](data, "output")
			if !ok {
				return nil, fmt.Errorf("missing output field in tool_output item")
			}

			outputBlocks := make([]serializable.Value, 0, output.LengthHint())
			var iterErr error
			for _, item := range output.Items(&iterErr) {
				outputBlocks = append(outputBlocks, item)
			}

			isError, ok := serializable.GetMapValue[bool](data, "is_error")
			if !ok {
				return nil, fmt.Errorf("missing is_error field in tool_output item")
			}
			parts = append(parts, model.NewToolOutputPart(callID, outputBlocks, isError))
		case "tool_definition":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in tool_definition item")
			}
			name, _ := serializable.GetMapValue[string](data, "name")
			description, _ := serializable.GetMapValue[string](data, "description")
			var schema model.ToolSchema
			if held, ok := data.Get("schema"); ok && held != nil {
				raw, err := serializable.AppendRawJSON(nil, held)
				if err != nil {
					return nil, fmt.Errorf("failed to read the schema of tool %s: %w", name, err)
				}
				schema, err = messagetype.MessageTypeFromRawJSONSchema(raw)
				if err != nil {
					return nil, fmt.Errorf("failed to read the schema of tool %s: %w", name, err)
				}
			}
			parts = append(parts, model.NewToolDefinitionPart(name, description, schema))
		default:
			return nil, fmt.Errorf("unknown message state type: %s", itemType)
		}
	}
	return parts, nil
}

type messageStateEncoder struct {
	model.NullMessagePartEncoder
	err  error
	vals []serializable.Value
}

func (e *messageStateEncoder) EncodeUserPromptPart(data serializable.Value) {
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("user_prompt"),
		},
		serializable.ObjectProperty{
			Key:   "data",
			Value: data,
		},
	))
}

// EncodeMemoryPart saves what a recall found in the node state, so every call
// of the turn gets the same records. On resume the part is rebuilt from this
// without asking any provider again.
func (e *messageStateEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	held := make([]serializable.Value, 0, len(records))
	for _, record := range records {
		held = append(held, serializable.NewMap(
			serializable.ObjectProperty{Key: "kind", Value: serializable.VString(string(record.Kind))},
			serializable.ObjectProperty{Key: "text", Value: serializable.VString(record.Text)},
			serializable.ObjectProperty{Key: "id", Value: serializable.VString(record.ID)},
			serializable.ObjectProperty{Key: "topic", Value: serializable.VString(record.Topic)},
			serializable.ObjectProperty{Key: "speaker", Value: serializable.VString(record.Speaker)},
			serializable.ObjectProperty{Key: "at", Value: serializable.VString(storeTime(record.At))},
			serializable.ObjectProperty{Key: "from", Value: serializable.VString(storeTime(record.From))},
			serializable.ObjectProperty{Key: "until", Value: serializable.VString(storeTime(record.Until))},
		))
	}
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("memory"),
		},
		serializable.ObjectProperty{
			Key: "data",
			Value: serializable.NewMap(
				serializable.ObjectProperty{Key: "description", Value: serializable.VString(description)},
				serializable.ObjectProperty{Key: "records", Value: serializable.NewList(held...)},
			),
		},
	))
}

// EncodeSystemInstructionsPart saves a section a provider added to the system
// prompt, so every call of the turn has it.
func (e *messageStateEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("system_instructions"),
		},
		serializable.ObjectProperty{
			Key: "data",
			Value: serializable.NewMap(
				serializable.ObjectProperty{Key: "section_name", Value: serializable.VString(sectionName)},
				serializable.ObjectProperty{Key: "text", Value: serializable.VString(text)},
			),
		},
	))
}

// EncodeConversationHistoryPart saves what was said in the node state, the same
// way as the memory part above.
func (e *messageStateEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	held := make([]serializable.Value, 0, len(turns))
	for _, turn := range turns {
		held = append(held, serializable.NewMap(
			serializable.ObjectProperty{Key: "role", Value: serializable.VString(string(turn.Role))},
			serializable.ObjectProperty{Key: "content", Value: serializable.VString(turn.Content)},
			serializable.ObjectProperty{Key: "sequence", Value: serializable.VInt(turn.Sequence)},
			serializable.ObjectProperty{Key: "name", Value: serializable.VString(turn.Name)},
			serializable.ObjectProperty{Key: "at", Value: serializable.VString(storeTime(turn.At))},
			serializable.ObjectProperty{Key: "partial", Value: serializable.VBool(turn.Partial)},
		))
	}
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("conversation_history"),
		},
		serializable.ObjectProperty{
			Key: "data",
			Value: serializable.NewMap(
				serializable.ObjectProperty{Key: "turns", Value: serializable.NewList(held...)},
			),
		},
	))
}

// EncodeToolDefinition saves a tool the history defines, at the point it
// became available. The agent offers it as it is defined at the time of each
// call, so what is saved is a record more than a source.
func (e *messageStateEncoder) EncodeToolDefinition(name string, description string, schema model.ToolSchema) {
	properties := []serializable.ObjectProperty{
		{Key: "name", Value: serializable.VString(name)},
		{Key: "description", Value: serializable.VString(description)},
	}
	if schema != nil {
		raw, err := json.Marshal(schema.EncodeJSONSchema())
		if err != nil {
			e.err = fmt.Errorf("failed to save the schema of tool %s: %w", name, err)
			return
		}
		held, err := serializable.ReadRawJSON(bytes.NewReader(raw))
		if err != nil {
			e.err = fmt.Errorf("failed to save the schema of tool %s: %w", name, err)
			return
		}
		properties = append(properties, serializable.ObjectProperty{Key: "schema", Value: held})
	}
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("tool_definition"),
		},
		serializable.ObjectProperty{
			Key:   "data",
			Value: serializable.NewMap(properties...),
		},
	))
}

// storeTime writes a time, or nothing if it is unset.
func storeTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}

// restoreTime reads back what storeTime wrote.
func restoreTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return at
}

func (e *messageStateEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	encoded, err := serde.Encode(part)
	if err != nil {
		e.err = fmt.Errorf("failed to encode model response part: %w", err)
	}
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("model_response"),
		},
		serializable.ObjectProperty{
			Key:   "data",
			Value: encoded,
		},
	))
}

func (e *messageStateEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("tool_output"),
		},
		serializable.ObjectProperty{
			Key: "data",
			Value: serializable.NewMap(
				serializable.ObjectProperty{
					Key:   "call_id",
					Value: serializable.VString(callID),
				},
				serializable.ObjectProperty{
					Key:   "output",
					Value: serializable.NewList(output...),
				},
				serializable.ObjectProperty{
					Key:   "is_error",
					Value: serializable.VBool(isError),
				},
			),
		},
	))
}
