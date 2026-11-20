package trace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

var ErrNoTraceHop = errors.New("trace: trace hop not found in context")

type modelTrace struct {
	providerType model.ProviderType
	timeStart    time.Time
	timeEnd      time.Time
	config       any
	usage        *ModelTraceRecord
}

type modelTraceKeyType struct{}

var modelTraceKey modelTraceKeyType

func modelTraceFromContext(ctx context.Context) (*modelTrace, bool) {
	p, ok := ctx.Value(modelTraceKey).(*modelTrace)
	return p, ok
}

func withModelTrace(ctx context.Context, modelTrace *modelTrace) context.Context {
	return context.WithValue(ctx, modelTraceKey, modelTrace)
}

type ProviderContextKeyType struct{}

var traceProviderKey ProviderContextKeyType

func WithoutProvider(ctx context.Context) context.Context {
	return context.WithValue(ctx, traceProviderKey, nil)
}

func providerFromContext(ctx context.Context) (Provider, bool) {
	p, ok := ctx.Value(traceProviderKey).(Provider)
	return p, ok
}

func WithProvider(ctx context.Context, provider Provider) context.Context {
	return context.WithValue(ctx, traceProviderKey, provider)
}

// ForConversation returns ctx without a provider when the conversation is not
// traced, so every trace call under it returns without doing anything.
func ForConversation(ctx context.Context, convo conversation.Conversation) context.Context {
	if convo.TracingEnabled() {
		return ctx
	}
	return context.WithValue(ctx, traceProviderKey, nil)
}

type hopIDKeyType struct{}

var hopIDKey hopIDKeyType

func HopIDFromContext(ctx context.Context) (EncodedTraceHopID, bool) {
	hopID, ok := ctx.Value(hopIDKey).(EncodedTraceHopID)
	return hopID, ok
}

func WithHopID(ctx context.Context, hopID EncodedTraceHopID) context.Context {
	return context.WithValue(ctx, hopIDKey, hopID)
}

// Start records that a conversation has begun on the mesh version snapshot
// records, and that a trace should exist for it. Idempotent — calling it
// twice for the same conversation is harmless. Intended to be called right
// after a new conversation row is created so downstream trace operations can
// assume the trace row is present.
func Start(ctx context.Context, conversationID string, snapshot *MeshSnapshot) {
	provider, ok := providerFromContext(ctx)
	if !ok {
		return
	}

	if err := provider.startTrace(ctx, conversationID, snapshot); err != nil {
		log.Error(ctx, "failed to start trace", "error", err)
		return
	}

	log.Debug(ctx, "trace started", "conversationID", conversationID)
}

func AddRequest(ctx context.Context, conversationID string, requestID conversation.RequestID, checkpointID checkpoint.ID, message serializable.Value) {
	provider, ok := providerFromContext(ctx)

	if !ok {
		return
	}

	traceRequestID, err := provider.createTraceRequest(ctx, conversationID, requestID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.Debug(ctx, fmt.Sprintf("trace disabled %s %s", conversationID, requestID))
		} else {
			log.Error(ctx, "failed to create trace request", "error", err)
		}
		return
	}

	hopID, err := provider.createRootHop(ctx, traceRequestID, "start", "request")
	if err != nil {
		log.Error(ctx, "failed to create root trace hop", "error", err)
		return
	}

	err = provider.createTraceHopCheckpoint(ctx, hopID, checkpointID)
	if err != nil {
		log.Error(ctx, "addRequest: failed to create trace hop checkpoint", "error", err)
		return
	}

	parts := serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "conversation_request",
			Value: message,
		},
	)

	_, err = provider.createTraceMessage(ctx, hopID, trace.UserRole, parts, false, optional.Nil[string]())
	if err != nil {
		log.Error(ctx, "failed to create trace message", "error", err)
		return
	}
}

// EndRequest records how a request ended on its trace, so a trace stored apart
// from its conversation can still show it. statusData is the final output of a
// cancelled or failed request.
func EndRequest(ctx context.Context, requestID conversation.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) {
	provider, ok := providerFromContext(ctx)
	if !ok {
		return
	}

	if err := provider.setRequestStatus(ctx, requestID, status, statusData); err != nil {
		log.Error(ctx, "failed to record trace request status", "error", err)
	}
}

func AddCheckpoint(ctx context.Context, checkpointID checkpoint.ID) {
	provider, ok := providerFromContext(ctx)

	if !ok {
		return
	}

	hopID, ok := HopIDFromContext(ctx)
	if !ok {
		return
	}

	err := provider.createTraceHopCheckpoint(ctx, hopID, checkpointID)
	if err != nil {
		log.Error(ctx, "AddCheckpoint: failed to create trace hop checkpoint", "error", err)
		return
	}
}

func SetCheckpoint(ctx context.Context, checkpoint checkpoint.ID) context.Context {
	provider, ok := providerFromContext(ctx)

	if !ok {
		return ctx
	}

	hopID, err := provider.findHopByCheckpoint(ctx, checkpoint)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ctx
		}
		log.Error(ctx, "failed to find hop for checkpoint", "error", err)
		return ctx
	}

	return WithHopID(ctx, hopID)
}

func AddHop(ctx context.Context, parentCheckpointID checkpoint.ID, conversationRequestID conversation.RequestID, linkID string, actionID string) context.Context {
	provider, ok := providerFromContext(ctx)

	if !ok {
		return ctx
	}

	parentHopID, err := provider.findHopByCheckpoint(ctx, parentCheckpointID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ctx
		}
		log.Error(ctx, "failed to find hop for checkpoint", "error", err)
		return ctx
	}

	hopID, err := provider.createTraceHop(ctx, parentHopID, conversationRequestID, linkID, actionID)
	if err != nil {
		log.Error(ctx, "failed to create trace hop", "error", err)
		return ctx
	}

	return WithHopID(ctx, hopID)
}

// UserMessage contains the model input and runtime metadata saved in its trace.
type UserMessage struct {
	Parts []model.MessagePart
	Tools map[string]*externaltool.Definition
}

func AddUserMessage(ctx context.Context, message UserMessage) {
	_, ok := providerFromContext(ctx)
	if !ok {
		return
	}

	enc := &userPartEncoder{tools: message.Tools}
	for _, part := range message.Parts {
		part.EncodeMessagePart(enc)
	}

	_, err := addTraceMessage(ctx, trace.UserRole, enc.value(), false, nil)
	if err != nil {
		if errors.Is(err, ErrNoTraceHop) {
			log.Debug(ctx, "trace disabled")
		} else {
			log.Error(ctx, "failed to create user trace message", "error", err)
		}
	}
}

// SetModelUsage stores an immutable snapshot. Pricing has already run in the
// vendor adapter; trace submission must not price the request again.
func SetModelUsage(ctx context.Context, usage model.ModelUsage) {
	mt, ok := modelTraceFromContext(ctx)
	if !ok {
		return
	}
	record := &ModelTraceRecord{
		TokensIn: optionalTokens(usage.Usage.InputTokens), TokensOut: optionalTokens(usage.Usage.OutputTokens),
		TokensTotal: optionalTokens(usage.Usage.TotalTokens), TokensUncachedIn: optionalTokens(usage.Usage.UncachedInputTokens),
		TokensCacheRead: optionalTokens(usage.Usage.CacheReadTokens), TokensCacheWrite: optionalTokens(usage.Usage.CacheWriteTokens),
		TokensReasoning: optionalTokens(usage.Usage.ReasoningTokens),
	}
	if usage.ModelName != "" {
		record.ModelName = optional.Of(usage.ModelName)
	}
	if len(usage.RawUsage) > 0 && json.Valid(usage.RawUsage) {
		record.Usage = optional.Of(append(json.RawMessage(nil), usage.RawUsage...))
	}
	usage.Metadata.Version = 1
	usage.Metadata.Usage = usage.Usage
	record.Metadata = marshalTraceJSON(ctx, "metadata", usage.Metadata)
	if usage.Cost != nil {
		record.CostBreakdown = marshalTraceJSON(ctx, "cost breakdown", usage.Cost)
		if usage.Cost.Status == model.CostComplete && usage.Cost.TotalUSD != nil && *usage.Cost.TotalUSD >= 0 && !math.IsNaN(*usage.Cost.TotalUSD) && !math.IsInf(*usage.Cost.TotalUSD, 0) && record.CostBreakdown.HasValue() {
			record.CostTotal = optional.Of(*usage.Cost.TotalUSD)
		}
	}
	mt.usage = record
}

func optionalTokens(n *int64) optional.Optional[int] {
	if n == nil || *n < 0 || int64(int(*n)) != *n {
		return optional.Nil[int]()
	}
	return optional.Of(int(*n))
}

func marshalTraceJSON(ctx context.Context, field string, value any) optional.Optional[json.RawMessage] {
	raw, err := json.Marshal(value)
	if err != nil {
		log.Warn(ctx, "failed to marshal model trace JSON", "field", field, "reason", "invalid_json")
		return optional.Nil[json.RawMessage]()
	}
	return optional.Of(json.RawMessage(raw))
}

func SetModelConfig(ctx context.Context, provider model.ProviderType, config any) {
	mt, ok := modelTraceFromContext(ctx)
	if !ok {
		return
	}

	mt.config = config
	mt.providerType = provider
}

func AgentStart(ctx context.Context) context.Context {
	_, ok := providerFromContext(ctx)
	if !ok {
		return ctx
	}

	mt := &modelTrace{
		timeStart: time.Now(),
	}

	return withModelTrace(ctx, mt)
}

func AgentError(ctx context.Context, parts []model.ModelResponsePart, agentError error) {
	_, ok := providerFromContext(ctx)
	if !ok {
		return
	}

	modelTrace, ok := modelTraceFromContext(ctx)
	if ok {
		modelTrace.timeEnd = time.Now()
	}

	addAgentMessage(ctx, parts, true, agentError)
}

func AgentEnd(ctx context.Context, parts []model.ModelResponsePart) {
	_, ok := providerFromContext(ctx)
	if !ok {
		return
	}

	modelTrace, ok := modelTraceFromContext(ctx)
	if ok {
		modelTrace.timeEnd = time.Now()
	}

	addAgentMessage(ctx, parts, false, nil)
}

func addAgentMessage(ctx context.Context, parts []model.ModelResponsePart, isError bool, agentError error) {
	enc := &agentPartEncoder{}

	for _, part := range parts {
		part.EncodeMessagePart(enc)
	}

	traceMessageID, err := addTraceMessage(ctx, trace.AgentRole, enc.value(), isError, agentError)
	if err != nil {
		if errors.Is(err, ErrNoTraceHop) {
			log.Debug(ctx, "trace disabled")
		} else {
			log.Error(ctx, "failed to create agent trace message", "error", err)
		}

		return
	}

	modelTrace, ok := modelTraceFromContext(ctx)
	if !ok {
		return
	}

	record := &ModelTraceRecord{}
	if modelTrace.usage != nil {
		*record = *modelTrace.usage
	}
	record.ProviderType = modelTrace.providerType
	record.TraceMessageID = traceMessageID
	record.TimeStart, record.TimeEnd = modelTrace.timeStart, modelTrace.timeEnd
	if modelTrace.config != nil {
		record.Config = marshalTraceJSON(ctx, "config", modelTrace.config)
	}
	provider, ok := providerFromContext(ctx)
	if !ok {
		return
	}
	err = provider.createModelTrace(ctx, record)
	if err != nil {
		log.Error(ctx, "failed to create model trace", "error", err)
		return
	}
}

func AddOutputMessage(ctx context.Context, message serializable.Value) {
	_, ok := providerFromContext(ctx)

	if !ok {
		return
	}

	parts := serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "conversation_response",
			Value: message,
		},
	)

	_, err := addTraceMessage(ctx, trace.AgentRole, parts, false, nil)
	if err != nil {
		if errors.Is(err, ErrNoTraceHop) {
			log.Debug(ctx, "tracing disbaled")
		} else {
			log.Error(ctx, "failed to create output trace message", "error", err)
		}
	}
}

func addTraceMessage(ctx context.Context, role trace.TraceRole, parts serializable.Value, isError bool, messageError error) (EncodedTraceMessageID, error) {
	provider, ok := providerFromContext(ctx)
	if !ok {
		return "", errors.New("trace provider not found")
	}

	hopID, ok := HopIDFromContext(ctx)
	if !ok {
		return "", ErrNoTraceHop
	}

	var errMsg optional.Optional[string]
	if messageError != nil {
		errMsg = optional.Of(messageError.Error())
	} else {
		errMsg = optional.Nil[string]()
	}

	return provider.createTraceMessage(ctx, hopID, role, parts, isError, errMsg)
}

type userPartEncoder struct {
	model.NullMessagePartEncoder
	tools              map[string]*externaltool.Definition
	systemInstructions []serializable.VMap

	// memories holds each block of records that memory put in the prompt, and
	// history holds the turns of the conversation the agent was given to read.
	// Both are kept as the records and turns themselves rather than as the text
	// a model was given, so that a trace can be read record by record.
	memories         []serializable.VMap
	history          []serializable.VMap
	prompt           serializable.Value
	toolOutput       []serializable.VMap
	resources        *model.Resources
	identity         serializable.VString
	taskInstructions serializable.VString
	toolDefinitions  []serializable.VMap
}

func (e *userPartEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	e.systemInstructions = nil
	e.memories = nil
	e.history = nil
	e.prompt = nil
	e.toolOutput = nil
	e.identity = ""
	e.taskInstructions = ""
	e.toolDefinitions = nil
}

func (e *userPartEncoder) EncodeIdentityPart(id string) {
	e.identity = serializable.VString(id)
}
func (e *userPartEncoder) EncodeTaskInstructionsPart(text string) {
	e.taskInstructions = serializable.VString(text)
}

func (e *userPartEncoder) EncodeUserPromptPart(data serializable.Value) {
	e.prompt = data
}

// EncodeConversationHistoryPart records the conversation the agent was given,
// so that a trace shows the whole of what the model was given.
func (e *userPartEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	if len(turns) == 0 {
		return
	}
	turnValues := make([]serializable.VMap, 0, len(turns))
	for _, turn := range turns {
		turnValues = append(turnValues, serializable.NewMap(
			serializable.ObjectProperty{Key: "role", Value: serializable.VString(string(turn.Role))},
			serializable.ObjectProperty{Key: "content", Value: serializable.VString(turn.Content)},
			serializable.ObjectProperty{Key: "sequence", Value: serializable.VInt(turn.Sequence)},
			serializable.ObjectProperty{Key: "name", Value: serializable.VString(turn.Name)},
			serializable.ObjectProperty{Key: "at", Value: serializable.VString(traceTime(turn.At))},
			serializable.ObjectProperty{Key: "partial", Value: serializable.VBool(turn.Partial)},
		))
	}
	e.history = append(e.history, serializable.NewMap(
		serializable.ObjectProperty{Key: "turns", Value: serializable.NewList(turnValues...)},
	))
}

// EncodeMemoryPart records what a recall put in the prompt, so that a trace
// shows the whole of what the model was given.
func (e *userPartEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	if len(records) == 0 {
		return
	}
	recordValues := make([]serializable.VMap, 0, len(records))
	for _, record := range records {
		recordValues = append(recordValues, serializable.NewMap(
			serializable.ObjectProperty{Key: "kind", Value: serializable.VString(string(record.Kind))},
			serializable.ObjectProperty{Key: "text", Value: serializable.VString(record.Text)},
			serializable.ObjectProperty{Key: "id", Value: serializable.VString(record.ID)},
			serializable.ObjectProperty{Key: "topic", Value: serializable.VString(record.Topic)},
			serializable.ObjectProperty{Key: "speaker", Value: serializable.VString(record.Speaker)},
			serializable.ObjectProperty{Key: "at", Value: serializable.VString(traceTime(record.At))},
			serializable.ObjectProperty{Key: "from", Value: serializable.VString(traceTime(record.From))},
			serializable.ObjectProperty{Key: "until", Value: serializable.VString(traceTime(record.Until))},
		))
	}
	e.memories = append(e.memories, serializable.NewMap(
		serializable.ObjectProperty{Key: "description", Value: serializable.VString(description)},
		serializable.ObjectProperty{Key: "records", Value: serializable.NewList(recordValues...)},
	))
}

// traceTime writes a time, or nothing where it is unset.
func traceTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}

func (e *userPartEncoder) EncodeToolDefinition(name string, description string, schema model.ToolSchema) {
	properties := []serializable.ObjectProperty{
		{
			Key:   "name",
			Value: serializable.VString(name),
		},
		{
			Key:   "description",
			Value: serializable.VString(description),
		},
	}

	if schema != nil {
		schemaValue, err := serializable.ReadRawDeserializedJSON(schema.EncodeJSONSchema())
		if err != nil {
			fmt.Println("failed to encode tool schema:", err)
		}

		schemaProperty := serializable.ObjectProperty{
			Key:   "schema",
			Value: schemaValue,
		}

		properties = append(properties, schemaProperty)
	}

	if def := e.tools[name]; def != nil && def.URL != nil {
		properties = append(properties, serializable.ObjectProperty{
			Key: "tool_url", Value: serializable.VString(def.URL.String()),
		})
	}
	e.toolDefinitions = append(e.toolDefinitions, serializable.NewMap(properties...))
}

func (e *userPartEncoder) EncodeSystemInstructionsPart(sectionName string, text string) {
	e.systemInstructions = append(e.systemInstructions, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "section_name",
			Value: serializable.VString(sectionName),
		},
		serializable.ObjectProperty{
			Key:   "text",
			Value: serializable.VString(text),
		},
	))
}

// EncodeToolOutput records what a tool call returned. The encoder embeds the
// null encoder, so without this method tool outputs would be dropped from the
// trace with no error.
func (e *userPartEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	e.toolOutput = append(e.toolOutput, serializable.NewMap(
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
	))
}

func (e *userPartEncoder) EncodeResources(resources *model.Resources) {
	e.resources = resources
}

// referredResources records the resources the prompt and tool outputs of a
// call refer to, each once.
func (e *userPartEncoder) referredResources() []serializable.Value {
	var handles []string
	seen := map[string]bool{}
	note := func(value serializable.Value) {
		for _, handle := range model.ResourceHandles(value) {
			if !seen[handle] {
				seen[handle] = true
				handles = append(handles, handle)
			}
		}
	}
	note(e.prompt)
	for _, output := range e.toolOutput {
		note(output)
	}

	records := make([]serializable.Value, 0, len(handles))
	for _, handle := range handles {
		referred, ok := e.resources.Handle(handle)
		if !ok {
			continue
		}
		summary := referred.Resource().Summary()
		properties := []serializable.ObjectProperty{
			{Key: "handle", Value: serializable.VString(referred.ID())},
			{Key: "kind", Value: serializable.VString(string(summary.Kind))},
			{Key: "name", Value: serializable.VString(summary.Name)},
			{Key: "description", Value: serializable.VString(summary.Description)},
			{Key: "mime_type", Value: serializable.VString(summary.MediaType)},
		}
		if fetchable, ok := referred.Resource().(resource.Fetchable); ok {
			request := fetchable.ServerReadRequest()
			source := (&url.URL{Scheme: "mcp", Host: request.ConnectionID}).String()
			properties = append(properties,
				serializable.ObjectProperty{Key: "source", Value: serializable.VString(source)},
				serializable.ObjectProperty{Key: "uri", Value: serializable.VString(request.URI)},
			)
		}
		records = append(records, serializable.NewMap(properties...))
	}
	return records
}

func (e *userPartEncoder) value() serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "identity",
			Value: e.identity,
		},
		serializable.ObjectProperty{
			Key:   "task_instructions",
			Value: e.taskInstructions,
		},
		serializable.ObjectProperty{
			Key:   "memories",
			Value: serializable.NewList(e.memories...),
		},
		serializable.ObjectProperty{
			Key:   "conversation_history",
			Value: serializable.NewList(e.history...),
		},
		serializable.ObjectProperty{
			Key:   "prompt",
			Value: e.prompt,
		},
		serializable.ObjectProperty{
			Key:   "tool_outputs",
			Value: serializable.NewList(e.toolOutput...),
		},
		serializable.ObjectProperty{
			Key:   "resources",
			Value: serializable.NewList(e.referredResources()...),
		},
		serializable.ObjectProperty{
			Key:   "system_instructions",
			Value: serializable.NewList(e.systemInstructions...),
		},
		serializable.ObjectProperty{
			Key:   "tool_definitions",
			Value: serializable.NewList(e.toolDefinitions...),
		},
	)
}

type agentPartEncoder struct {
	model.NullMessagePartEncoder

	thinking          []serializable.VString
	modelResponseText []serializable.VString
	toolUse           []serializable.VMap
}

func (e *agentPartEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	switch p := part.(type) {
	case model.ModelResponsePartText:
		e.modelResponseText = append(e.modelResponseText, serializable.VString(p.GetText()))
	case model.ModelResponsePartToolUse:
		e.toolUse = append(e.toolUse, serializable.NewMap(
			serializable.ObjectProperty{
				Key:   "call_id",
				Value: serializable.VString(p.GetToolCallID()),
			},
			serializable.ObjectProperty{
				Key:   "name",
				Value: serializable.VString(p.GetToolName()),
			},
			serializable.ObjectProperty{
				Key:   "input",
				Value: p.GetInput(),
			},
		))
	case model.ModelResponsePartThinking:
		// A model can return a thinking block with no text, such as one whose
		// thoughts are redacted or kept only as a signature. It has nothing to
		// show, so the trace leaves it out.
		thoughts := p.GetThoughts()
		if strings.TrimSpace(thoughts) == "" {
			return
		}
		e.thinking = append(e.thinking, serializable.VString(thoughts))
	}
}

func (e *agentPartEncoder) value() serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "thinking",
			Value: serializable.NewList(e.thinking...),
		},
		serializable.ObjectProperty{
			Key:   "model_response_text",
			Value: serializable.NewList(e.modelResponseText...),
		},
		serializable.ObjectProperty{
			Key:   "tool_uses",
			Value: serializable.NewList(e.toolUse...),
		},
	)
}
