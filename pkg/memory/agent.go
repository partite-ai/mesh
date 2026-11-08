package memory

import (
	"context"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mnemonic"
)

type AgentContextProvider struct {
	service  *Service
	meshID   string
	profiles []*InteractionProfile
	// expandToolAllowed is whether the agent may be given an expand tool, by
	// its name; nil allows every one.
	expandToolAllowed func(name string) bool
}

// turnRequest is the request a turn answers, as memory reads it.
type turnRequest interface {
	ID() conversation.RequestID
	Tags() []*conversation.Tag
}

// requestSnapshot holds a request's ID and tags, read when a turn is prepared.
type requestSnapshot struct {
	id   conversation.RequestID
	tags []*conversation.Tag
}

func (r requestSnapshot) ID() conversation.RequestID { return r.id }
func (r requestSnapshot) Tags() []*conversation.Tag  { return r.tags }

func (p *AgentContextProvider) prepareContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) (agentcontext.Context, error) {
	tags, err := convo.RequestTags(ctx, requestID)
	if err != nil {
		return nil, fmt.Errorf("memory: read the tags of request %s: %w", requestID, err)
	}
	return &agentContext{provider: p, convo: convo, request: requestSnapshot{id: requestID, tags: tags}}, nil
}

// PrepareAllowedContext gives the agent's turns what of the profiles allowed
// reports true for, each part on its own: the conversation's history, each
// memory search, and each tool.
func (p *AgentContextProvider) PrepareAllowedContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, allowed func(boundary.Provided) bool) (agentcontext.Context, error) {
	kept := make([]*InteractionProfile, 0, len(p.profiles))
	for _, profile := range p.profiles {
		if profile != nil {
			kept = append(kept, allowedParts(profile, allowed))
		}
	}
	if len(kept) == 0 {
		return agentcontext.Static{}, nil
	}
	provider := p.service.AgentContextProvider(p.meshID, kept)
	provider.expandToolAllowed = func(name string) bool {
		return allowed(boundary.MemoryTool(nil, boundary.MemoryOperationExpand, name))
	}
	return provider.prepareContext(ctx, convo, requestID)
}

// allowedParts is profile with only the parts allowed reports true for.
func allowedParts(profile *InteractionProfile, allowed func(boundary.Provided) bool) *InteractionProfile {
	ref := boundary.MemoryProfile{ID: string(profile.ID), Name: profile.Name}
	kept := *profile
	if kept.ConversationHistory != nil && !allowed(boundary.ConversationHistory{Profile: ref}) {
		kept.ConversationHistory = nil
	}
	kept.ContextInjections = nil
	for _, injection := range profile.ContextInjections {
		if allowed(boundary.MemorySearch{Name: injection.Name, Profile: ref}) {
			kept.ContextInjections = append(kept.ContextInjections, injection)
		}
	}
	kept.QueryTools = nil
	for _, tool := range profile.QueryTools {
		if allowed(boundary.MemoryTool(&ref, boundary.MemoryOperationQuery, tool.ToolName)) {
			kept.QueryTools = append(kept.QueryTools, tool)
		}
	}
	kept.WriteTools = nil
	for _, tool := range profile.WriteTools {
		if allowed(boundary.MemoryTool(&ref, boundary.MemoryOperationWrite, tool.ToolName)) {
			kept.WriteTools = append(kept.WriteTools, tool)
		}
	}
	return &kept
}

type agentContext struct {
	provider *AgentContextProvider
	convo    conversation.Conversation
	request  turnRequest
}

func (c *agentContext) ToolDefinitions(ctx context.Context) ([]*externaltool.Definition, error) {
	return c.provider.GetAgentToolDefinitions(ctx, c.convo, c.request)
}

func (c *agentContext) ContextParts(ctx context.Context, input serializable.Value) ([]model.MessagePart, error) {
	return c.provider.GetAgentContextParts(ctx, c.convo, c.request, input)
}

// GetAgentContextParts returns what the profiles of this agent put in its
// prompt: what was said in this conversation, and what the injections of those
// profiles found in memory.
//
// There is nothing to add when the mesh has no memory store, since a profile
// only describes what to read from memory.
func (p *AgentContextProvider) GetAgentContextParts(
	ctx context.Context,
	convo conversation.Conversation,
	request turnRequest,
	input serializable.Value,
) ([]model.MessagePart, error) {
	store, err := p.service.config.StoreForMesh(ctx, p.meshID)
	if err != nil {
		return nil, fmt.Errorf("memory: read the memory store of mesh %s: %w",
			string(p.meshID), err)
	}
	if store == nil {
		return nil, nil
	}

	var parts []model.MessagePart

	if store.IngestConversations {
		turns, err := p.history(ctx, store, convo.ID(), request, input)
		if err != nil {
			return nil, err
		}
		if len(turns) > 0 {
			parts = append(parts, model.NewConversationHistoryPart(modelConversationTurns(turns)))
		}
	}

	for _, injection := range p.injections() {
		part, err := p.inject(ctx, store, injection, convo, request, input)
		if err != nil {
			return nil, err
		}
		if part != nil {
			parts = append(parts, part)
		}
	}
	return parts, nil
}

// conversationHistory is what this agent asks for from the conversation, or nil
// when no profile asks for it.
//
// An agent can have several profiles asking for the conversation. The one with
// the largest budget wins, and the rest of its settings are used too. Profiles
// are edited independently, so a change to one cannot be checked against the
// others, and the largest request wins.
func (p *AgentContextProvider) conversationHistory() *ConversationHistoryInjection {
	var out *ConversationHistoryInjection
	for _, profile := range p.profiles {
		if profile == nil || profile.ConversationHistory == nil {
			continue
		}
		if out == nil || profile.ConversationHistory.TokenBudget > out.TokenBudget {
			out = profile.ConversationHistory
		}
	}
	return out
}

// A turn is one thing said in a conversation, as it appears in the prompt.
type turn struct {
	sequence int64
	at       time.Time
	speaker  *mnemonic.Speaker
	content  string

	// partial means the budget covered only some of this turn's chunks.
	partial bool
}

// history reads the turns of one conversation that fit the budget of this
// agent, oldest first.
//
// The configuration decides which turns the budget keeps. A recent history
// walks back from the newest turn and stops when the budget runs out, giving an
// unbroken run ending at the newest. A relevant history searches the
// conversation for what the request is about and keeps the turns that answer it
// best, from anywhere in the conversation, so it has gaps. Either way the turns
// come back in the order they were said.
func (p *AgentContextProvider) history(
	ctx context.Context,
	store *Store,
	conversationID string,
	request turnRequest,
	input serializable.Value,
) ([]turn, error) {
	history := p.conversationHistory()
	if history == nil || history.TokenBudget <= 0 {
		return nil, nil
	}
	query := mnemonic.RecallQuery{
		Conversation: mnemonic.ConversationID(conversationID),
		Types:        []mnemonic.RecordType{mnemonic.RecordChunk},
		Budget:       history.TokenBudget,

		// The turn the agent is answering is the input it was entered with,
		// which is in the prompt already, so the history leaves it out. The
		// engine drops it before it packs the budget, so the budget is spent
		// on the turns that come back.
		ExcludeExternalID: answering(request),
	}
	if history.Selection == HistorySelectionKindRelevant {
		text, err := history.Query.text(input)
		if err != nil {
			return nil, err
		}
		// A relevant history with nothing to search for behaves like a recent
		// one: a recall with no query walks back from the newest turn.
		query.Query = text
		query.Sort = mnemonic.SortSequence
	}

	partition := mnemonic.Partition(store.ID)
	found, err := p.service.engine.Recall(ctx, partition, query)
	if err != nil {
		return nil, fmt.Errorf("memory: read the conversation of store %s: %w",
			string(store.ID), err)
	}
	if len(found.Records) == 0 {
		return nil, nil
	}

	// A recall returns chunks, and a long turn has several. They come back in
	// the order they were said, so one turn's chunks are adjacent and its text
	// is those chunks joined in order.
	var turns []turn
	at := make(map[mnemonic.DocumentID]int, len(found.Records))
	chunks := make(map[mnemonic.DocumentID]int, len(found.Records))
	for _, record := range found.Records {
		memory := record.Record
		i, seen := at[memory.Document]
		if !seen {
			turns = append(turns, turn{
				sequence: memory.Sequence,
				at:       memory.At,
				speaker:  memory.Speaker,
				content:  memory.Text,
			})
			at[memory.Document] = len(turns) - 1
			chunks[memory.Document] = 1
			continue
		}
		turns[i].content += memory.Text
		chunks[memory.Document]++
	}

	if err := p.markPartial(ctx, partition, turns, at, chunks, query.Query != ""); err != nil {
		return nil, err
	}
	return turns, nil
}

// answering names the turn that holds the request an agent is answering, and is
// empty where there is no request.
//
// The request is recorded as a turn before the agent runs, so a read of the
// conversation finds it. It is the input the agent was entered with, and that
// is in the prompt already, so what reads the conversation leaves it out rather
// than saying it a second time. A relevant history is where this matters most:
// the query is derived from that input, so the turn that holds it answers best
// of all.
func answering(request turnRequest) string {
	if request == nil || request.ID() == "" {
		return ""
	}
	return conversation.RequestTurnExternalID(request.ID())
}

// chunkPage is how many chunks of one turn to read when checking whether the
// budget covered all of them. A conversation turn is one message, so it is well
// under this.
const chunkPage = 500

// markPartial flags the turns the budget only partly covered, so nothing reads
// a fragment as a whole turn.
//
// A recall with no query walks back from the newest turn and stops at the first
// chunk that does not fit, so only its oldest turn can be short. A recall that
// searched kept the best-answering chunks, and any of its turns can be short,
// so all of them are checked.
func (p *AgentContextProvider) markPartial(
	ctx context.Context,
	partition mnemonic.Partition,
	turns []turn,
	at map[mnemonic.DocumentID]int,
	chunks map[mnemonic.DocumentID]int,
	searched bool,
) error {
	if len(turns) == 0 {
		return nil
	}
	for document, i := range at {
		if !searched && i != 0 {
			continue
		}
		whole, err := p.service.engine.DocumentChunks(ctx, partition, document,
			mnemonic.ChunkSearch{Limit: chunkPage})
		if err != nil {
			return fmt.Errorf("memory: read the chunks of a turn: %w", err)
		}
		if !whole.Last || len(whole.Records) > chunks[document] {
			turns[i].partial = true
		}
	}
	return nil
}

// injections are the context injections of every profile on this agent, keyed
// by name.
//
// An agent can have any number of profiles, and two of them may configure an
// injection with the same name. The largest budget wins, as it does for the
// conversation history: profiles are edited independently, so a change to one
// cannot be checked against the others.
func (p *AgentContextProvider) injections() []ContextInjection {
	var out []ContextInjection
	indexByName := make(map[string]int)
	for _, profile := range p.profiles {
		if profile == nil {
			continue
		}
		for _, injection := range profile.ContextInjections {
			i, named := indexByName[injection.Name]
			if !named {
				indexByName[injection.Name] = len(out)
				out = append(out, injection)
				continue
			}
			if injection.TokenBudget > out[i].TokenBudget {
				out[i] = injection
			}
		}
	}
	return out
}

// inject reads what one injection asks for and builds a prompt part from it. It
// returns nil when there are no records to inject.
func (p *AgentContextProvider) inject(
	ctx context.Context,
	store *Store,
	injection ContextInjection,
	convo conversation.Conversation,
	request turnRequest,
	input serializable.Value,
) (model.MessagePart, error) {
	if injection.TokenBudget <= 0 || len(injection.RecordTypes) == 0 {
		return nil, nil
	}

	tags, ok := injection.Selection.tagMatches(convo, request)
	if !ok {
		// Neither the request nor its conversation has a tag with the key this
		// injection matches, so there is nothing for it to be about.
		return nil, nil
	}

	query, err := injection.Query.text(input)
	if err != nil {
		return nil, err
	}

	types, err := mnemonicRecordTypes(injection.RecordTypes)
	if err != nil {
		return nil, fmt.Errorf("memory: injection %q: %w", injection.Name, err)
	}

	found, err := p.service.engine.Recall(ctx, mnemonic.Partition(store.ID), mnemonic.RecallQuery{
		Query:  query,
		Types:  types,
		Tags:   tags,
		Budget: injection.TokenBudget,
		Boosts: mnemonic.DefaultBoosts(),
		Sort:   mnemonic.SortScore,

		// The three kinds of record say the same thing at different distances
		// from what was said, so an injection that returned all three would
		// spend its budget on one claim three times.
		OmitSources: true,

		// The turn the agent is answering is in the prompt already.
		ExcludeExternalID: answering(request),
	})
	if err != nil {
		return nil, fmt.Errorf("memory: injection %q of store %s: %w",
			injection.Name, string(store.ID), err)
	}
	if len(found.Records) == 0 {
		return nil, nil
	}

	return model.NewMemoryPart(injection.Description,
		modelMemoryRecords(found.Records, p.allowExpansion())), nil
}

// allowExpansion reports whether any profile on this agent lets it read further
// around what it was given. When one does, each record is given its ID so a
// tool can be pointed back at it.
func (p *AgentContextProvider) allowExpansion() bool {
	for _, profile := range p.profiles {
		if profile != nil && profile.AllowExpansion {
			return true
		}
	}
	return false
}

// GetAgentToolDefinitions returns the memory tools of this agent.
//
// A tool is offered only when it can actually be called. An agent in a mesh
// with no memory is not offered any, whatever its profiles say. A tool that
// reads the memory of whoever sent the request is left out when the request
// does not say who that is. A tool that reads around a record is left out when nothing this
// agent is configured with returns that kind of record. Offering a tool the
// agent cannot use costs it a call to find out.
//
// What a tool reads or writes is decided when it is called, not here. The
// request's tags are read twice — once to decide whether to offer the tool, and
// once to answer the call — but they are the same request both times.
//
// An agent can have several profiles, and two of them may define a tool with
// the same name. The first one wins, because a model calls a tool by name and
// cannot tell two of one name apart.
func (p *AgentContextProvider) GetAgentToolDefinitions(
	ctx context.Context,
	convo conversation.Conversation,
	request turnRequest,
) ([]*externaltool.Definition, error) {
	store, err := p.service.config.StoreForMesh(ctx, p.meshID)
	if err != nil {
		return nil, fmt.Errorf("memory: read the memory store of mesh %s: %w",
			string(p.meshID), err)
	}
	if store == nil {
		return nil, nil
	}

	var defs []*externaltool.Definition

	// A model calls a tool by name and cannot tell two of one name apart, so a
	// name that two profiles use goes to the first tool that has it.
	nameTaken := make(map[string]bool)

	for _, profile := range p.profiles {
		if profile == nil {
			continue
		}
		for _, tool := range profile.QueryTools {
			if _, matches := tool.Selection.tagMatches(convo, request); !matches {
				continue
			}
			if nameTaken[tool.ToolName] {
				continue
			}
			nameTaken[tool.ToolName] = true
			defs = append(defs, &externaltool.Definition{
				URL:         profileToolURL(QueryURLScheme, p.meshID, profile.ID, tool.ToolName),
				Name:        tool.ToolName,
				Description: tool.Description,
				MessageType: tool.input(),
			})
		}
		for _, tool := range profile.WriteTools {
			if nameTaken[tool.ToolName] {
				continue
			}
			nameTaken[tool.ToolName] = true
			defs = append(defs, &externaltool.Definition{
				URL:         profileToolURL(WriteURLScheme, p.meshID, profile.ID, tool.ToolName),
				Name:        tool.ToolName,
				Description: tool.Description,
				MessageType: writeToolType{},
			})
		}
	}

	// The tools that read around a record come last. Their names are fixed
	// rather than configured, so a profile that used one of those names does
	// not displace them.
	for _, def := range p.expansionTools(p.meshID) {
		if nameTaken[def.Name] {
			continue
		}
		nameTaken[def.Name] = true
		defs = append(defs, def)
	}
	return defs, nil
}

// expansionTools are the tools that read around what this agent was given.
//
// They are offered when the agent can name a record back: a profile allows
// expansion, so the records it is given include their identity, and something
// in its configuration returns records of that kind. An agent that reads only
// facts is offered the tool that reads the quote a fact came from and neither
// of the others.
func (p *AgentContextProvider) expansionTools(meshID string) []*externaltool.Definition {
	var expanding []InteractionProfileID
	for _, profile := range p.profiles {
		if profile != nil && profile.AllowExpansion {
			expanding = append(expanding, profile.ID)
		}
	}
	if len(expanding) == 0 {
		return nil
	}

	var defs []*externaltool.Definition
	for _, offer := range []struct {
		kind RecordType
		def  func() *externaltool.Definition
	}{
		{RecordTypeChunk, func() *externaltool.Definition {
			return expansionTool(meshID, aroundQuoteTool,
				"Reads what was said around a quote you have already been given: "+
					"the quotes before it and after it, in the conversation it came from. "+
					"Call it when a quote is the middle of something and you need the rest.",
				expansionToolInputs[aroundQuoteTool], expanding)
		}},
		{RecordTypeFact, func() *externaltool.Definition {
			return expansionTool(meshID, quoteOfFactTool,
				"Reads the quote that a fact was drawn from, so you can see it said in full "+
					"and in the words of whoever said it. Call it when you need more information about "+
					"the exact words spoken than the fact provides.",
				expansionToolInputs[quoteOfFactTool], expanding)
		}},
		{RecordTypeObservation, func() *externaltool.Definition {
			return expansionTool(meshID, factsOfSummaryTool,
				"Reads the facts that a summary was drawn from. A summary states what holds "+
					"across many occasions; this is the record of those occasions. "+
					"Call it when you need the particulars behind one.",
				expansionToolInputs[factsOfSummaryTool], expanding)
		}},
	} {
		if !p.readsRecordType(offer.kind) {
			continue
		}
		def := offer.def()
		if p.expandToolAllowed == nil || p.expandToolAllowed(def.Name) {
			defs = append(defs, def)
		}
	}
	return defs
}

// readsRecordType reports whether anything this agent is configured with
// returns records of one kind, which decides whether it can ever have one to
// expand.
func (p *AgentContextProvider) readsRecordType(kind RecordType) bool {
	for _, profile := range p.profiles {
		if profile == nil {
			continue
		}
		for _, injection := range profile.ContextInjections {
			if holdsRecordType(injection.RecordTypes, kind) {
				return true
			}
		}
		for _, tool := range profile.QueryTools {
			if holdsRecordType(tool.RecordTypes, kind) {
				return true
			}
		}
	}
	return false
}
