package memory

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mnemonic"
)

// ToolExecutor runs an agent's memory tools, the ones that read memory and the
// ones that handleWrite it. It is registered under [URLScheme].
//
// The URL names the mesh, the profile and the tool, and that tool's
// configuration is read when the call arrives. A call may run in a different
// process from the one that offered the tool, so nothing from its turn is kept
// here.
// The scheme of a tool URL says what kind of tool it is, so a call is routed
// before anything is read.
//
// A query tool and a write tool are configured in a memory interaction profile,
// so their URLs name the profile as well as the tool. An expand tool has no
// profile: it takes the identity of a record, and the agent was given that
// identity because some profile allowed it.
//
//	memory-query://{mesh_id}/{memory_interaction_profile_id}/{tool_name}
//	memory-write://{mesh_id}/{memory_interaction_profile_id}/{tool_name}
//	memory-expand://{mesh_id}/{tool_name}
//
// None of them says anything about the turn the tool was offered in. A tool is
// identified by its URL, so one tool of one agent is always the same URL,
// whatever the request. What it reads is narrowed when it is called.
const (
	QueryURLScheme  = "memory-query"
	WriteURLScheme  = "memory-write"
	ExpandURLScheme = "memory-expand"
)

// profileToolURL names one tool that a memory interaction profile configures.
func profileToolURL(
	scheme string,
	meshID string,
	profileID InteractionProfileID,
	name string,
) *url.URL {
	return &url.URL{
		Scheme:  scheme,
		Host:    string(meshID),
		Path:    "/" + string(profileID) + "/" + name,
		RawPath: "/" + url.PathEscape(string(profileID)) + "/" + url.PathEscape(name),
	}
}

// ToolDescriber says what memory tool a URL of one of the memory schemes
// calls, as boundary rules see it, and what input it takes. profileNames are
// the names of the memory interaction profiles a mesh's agents have, by ID;
// the mesh fills it in as it is built. A tool's input is read as a call reads
// the tool: from its profile as it stands now.
func (s *Service) ToolDescriber(profileNames map[string]string) boundary.ToolDescriber {
	return toolDescriber{service: s, profileNames: profileNames}
}

type toolDescriber struct {
	service      *Service
	profileNames map[string]string
}

func (d toolDescriber) DescribeTool(toolURL *url.URL) (boundary.Tool, error) {
	operations := map[string]string{QueryURLScheme: boundary.MemoryOperationQuery, WriteURLScheme: boundary.MemoryOperationWrite, ExpandURLScheme: boundary.MemoryOperationExpand}
	operation, ok := operations[toolURL.Scheme]
	if !ok {
		return boundary.Tool{}, fmt.Errorf("not a memory tool: %s", toolURL)
	}
	if toolURL.Scheme == ExpandURLScheme {
		_, name, _, err := parseExpandToolURL(toolURL)
		if err != nil {
			return boundary.Tool{}, err
		}
		return boundary.MemoryTool(nil, operation, name), nil
	}
	_, profileID, name, err := parseProfileToolURL(toolURL)
	if err != nil {
		return boundary.Tool{}, err
	}
	return boundary.MemoryTool(&boundary.MemoryProfile{ID: string(profileID), Name: d.profileNames[string(profileID)]}, operation, name), nil
}

func (d toolDescriber) PrepareToolInput(_ context.Context, _ conversation.Conversation, toolURL *url.URL) (boundary.ToolInputFetch, error) {
	if toolURL.Scheme == ExpandURLScheme {
		_, name, _, err := parseExpandToolURL(toolURL)
		if err != nil {
			return nil, err
		}
		input, ok := expansionToolInputs[name]
		if !ok {
			return nil, fmt.Errorf("memory: no expand tool %q", name)
		}
		return boundary.FixedToolInput(input), nil
	}
	_, profileID, name, err := parseProfileToolURL(toolURL)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (messagetype.MessageType, error) {
		profile, err := d.service.config.InteractionProfile(ctx, profileID)
		if err != nil {
			return nil, fmt.Errorf("memory: read the memory interaction profile %s: %w", string(profileID), err)
		}
		if toolURL.Scheme == WriteURLScheme {
			if _, ok := profile.writeTool(name); ok {
				return writeToolType{}, nil
			}
		} else if tool, ok := profile.queryTool(name); ok {
			return tool.input(), nil
		}
		return nil, errors.New(toolGoneMessage(name))
	}, nil
}

type ToolExecutor struct {
	service *Service
}

var _ externaltool.ToolExecutor = (*ToolExecutor)(nil)

func (e *ToolExecutor) ResumeToolRequest(context.Context, *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return nil, externaltool.ErrNeverSuspends
}

func (e *ToolExecutor) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	if req.ToolURL == nil {
		return nil, fmt.Errorf("memory: a tool call with no URL")
	}
	call := &toolCall{CallRequest: req}
	if req.Conversation != nil {
		requestTags, err := req.Conversation.RequestTags(ctx, req.RequestID)
		if err != nil {
			return nil, fmt.Errorf("memory: read the tags of request %s: %w", req.RequestID, err)
		}
		call.mergedTags = conversation.MergeTags(req.Conversation.Tags(), requestTags)
	}
	return externaltool.NoCommitToolRequest(func(ctx context.Context) (*externaltool.CallResponse, error) {
		var err error
		if req.ToolURL.Scheme == ExpandURLScheme {
			err = e.handleExpandCall(ctx, call)
		} else {
			err = e.handleProfileCall(ctx, call)
		}
		if err != nil {
			return nil, err
		}
		if call.response == nil {
			return nil, fmt.Errorf("memory: the tool %q gave no reply", req.ToolURL)
		}
		return call.response, nil
	}), nil
}

// toolCall is one call to a memory tool: the request, the tags it was read
// with, and the reply once there is one.
type toolCall struct {
	*externaltool.CallRequest
	mergedTags []*conversation.Tag
	response   *externaltool.CallResponse
}

func (c *toolCall) reply(response *externaltool.CallResponse) error {
	c.response = response
	return nil
}

// handleExpandCall runs a tool that reads around a record the agent already
// holds.
//
// A record is read around only when the selection of a memory search or query
// tool the URL names, of a profile that allows expansion, would read it,
// resolved against this request as a query tool's is. Record IDs are numbered
// in order, so without this an agent could read any record of the store, such
// as another user's, by guessing its ID. The URL names only the parts the
// conversation's boundaries allowed when the tool was offered; each profile is
// read as it stands now, so a part since removed reads nothing.
func (e *ToolExecutor) handleExpandCall(ctx context.Context, req *toolCall) error {
	meshID, name, parts, err := parseExpandToolURL(req.ToolURL)
	if err != nil {
		return fmt.Errorf("memory: %w", err)
	}
	store, err := e.storeOfMesh(ctx, req, meshID)
	if err != nil || store == nil {
		return err
	}
	var readable readableSelections
	for _, id := range parts.profiles {
		profile, err := e.service.config.InteractionProfile(ctx, id)
		if err != nil {
			return fmt.Errorf("memory: read the memory interaction profile %s: %w", string(id), err)
		}
		if !profile.AllowExpansion {
			continue
		}
		var selections []Selection
		for _, injection := range profile.ContextInjections {
			if parts.named[expandPart{id, expandSearchParameter, injection.Name}] {
				selections = append(selections, injection.Selection)
			}
		}
		for _, tool := range profile.QueryTools {
			if parts.named[expandPart{id, expandQueryParameter, tool.ToolName}] {
				selections = append(selections, tool.Selection)
			}
		}
		for _, selection := range selections {
			tags, ok, err := e.tagMatchesForCall(ctx, req, selection)
			if err != nil {
				return err
			}
			if ok {
				readable = append(readable, tags)
			}
		}
	}
	if len(readable) == 0 {
		return renderToolReplyError(req, "this request reads no memory that can be read around")
	}
	return e.runExpandTool(ctx, req, store, name, readable, true)
}

// readableSelections are the tag matches of the selections an expand call may
// read through. A selection that reads every record has no matches.
type readableSelections [][]mnemonic.TagMatch

// hold reports whether a record with tags is one that some selection reads.
func (r readableSelections) hold(tags []mnemonic.Tag) bool {
	return slices.ContainsFunc(r, func(matches []mnemonic.TagMatch) bool {
		return mnemonic.TagsMatch(tags, matches)
	})
}

// handleProfileCall runs a query tool or a write tool of one memory interaction
// profile. The profile is read as it stands now, so a tool that is no longer in
// it is refused.
func (e *ToolExecutor) handleProfileCall(ctx context.Context, req *toolCall) error {
	meshID, profileID, name, err := parseProfileToolURL(req.ToolURL)
	if err != nil {
		return fmt.Errorf("memory: %w", err)
	}
	store, err := e.storeOfMesh(ctx, req, meshID)
	if err != nil || store == nil {
		return err
	}
	profile, err := e.service.config.InteractionProfile(ctx, profileID)
	if err != nil {
		return fmt.Errorf("memory: read the memory interaction profile %s: %w",
			string(profileID), err)
	}
	switch req.ToolURL.Scheme {
	case WriteURLScheme:
		tool, ok := profile.writeTool(name)
		if !ok {
			return renderToolReplyError(req, toolGoneMessage(name))
		}
		return e.handleWrite(ctx, req, store, tool)
	case QueryURLScheme:
		tool, ok := profile.queryTool(name)
		if !ok {
			return renderToolReplyError(req, toolGoneMessage(name))
		}
		return e.handleQuery(ctx, req, store, profile, tool)
	}
	return fmt.Errorf("memory: a tool call of scheme %q", req.ToolURL.Scheme)
}

// toolGoneMessage is what an agent is told about a tool its profile no longer
// configures.
func toolGoneMessage(name string) string {
	return fmt.Sprintf("the memory tool %q is no longer configured", name)
}

// storeOfMesh is the memory store of the mesh a call names.
//
// When the mesh has none it replies to the agent and returns nil, because a
// tool offered before that store was removed is something the agent should be
// told about rather than an error of the mesh.
func (e *ToolExecutor) storeOfMesh(
	ctx context.Context,
	req *toolCall,
	meshID string,
) (*Store, error) {
	store, err := e.service.config.StoreForMesh(ctx, meshID)
	if err != nil {
		return nil, fmt.Errorf("memory: read the memory store of mesh %s: %w", meshID, err)
	}
	if store == nil {
		return nil, renderToolReplyError(req, "this mesh holds no memory")
	}
	return store, nil
}

// handleQuery answers one query tool: it narrows what the call may read, asks
// the engine for it, and replies with the records.
func (e *ToolExecutor) handleQuery(
	ctx context.Context,
	req *toolCall,
	store *Store,
	profile *InteractionProfile,
	tool QueryTool,
) error {
	// What this call may read. A selection that reads a request tag is resolved
	// here, against the request the call came from.
	tags, ok, err := e.tagMatchesForCall(ctx, req, tool.Selection)
	if err != nil {
		return err
	}
	if !ok {
		return renderToolReplyError(req, fmt.Sprintf(
			"this request carries no %s tag, and the memory the tool %q reads is kept under one",
			tool.Selection.requestTagKeys(), tool.ToolName))
	}

	query, err := readStringArgument(req.Input, queryParameter)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}
	budget, err := tool.budget(req.Input)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}
	types, err := mnemonicRecordTypes(tool.RecordTypes)
	if err != nil {
		return fmt.Errorf("memory: the tool %q: %w", tool.ToolName, err)
	}

	found, err := e.service.engine.Recall(ctx, mnemonic.Partition(store.ID), mnemonic.RecallQuery{
		Query:  query,
		Types:  types,
		Tags:   tags,
		Budget: budget,
		Boosts: mnemonic.DefaultBoosts(),
		Sort:   mnemonic.SortScore,
	})
	if err != nil {
		return fmt.Errorf("memory: the tool %q of store %s: %w",
			tool.ToolName, string(store.ID), err)
	}
	if len(found.Records) == 0 {
		return req.reply(&externaltool.CallResponse{
			Output: []any{serializable.VString("Nothing is remembered about that.")},
		})
	}

	text := renderToolReplyRecords(found.Records, profile.AllowExpansion)
	return req.reply(&externaltool.CallResponse{
		Output: []any{serializable.VString(text)},
	})
}

// tagMatchesForCall are the tags that narrow one call, and whether the call reads
// anything at all. A selection that reads a request tag looks up the tags of
// the request this call came from, and reads them with the tags of its
// conversation.
func (e *ToolExecutor) tagMatchesForCall(
	ctx context.Context,
	req *toolCall,
	selection Selection,
) ([]mnemonic.TagMatch, bool, error) {
	if !selection.readsRequest() {
		tags, ok := selection.tagMatches(nil, nil)
		return tags, ok, nil
	}
	if req.Conversation == nil {
		return nil, false, nil
	}
	tags, ok := selection.tagMatchesOf(req.mergedTags)
	return tags, ok, nil
}

// parseProfileToolURL reads the mesh, the profile and the tool name off the URL
// of a tool that a profile configures.
func parseProfileToolURL(u *url.URL) (string, InteractionProfileID, string, error) {
	meshID, path, err := meshAndPath(u)
	if err != nil {
		return "", "", "", err
	}
	profile, name, ok := strings.Cut(path, "/")
	if !ok || profile == "" || name == "" {
		return "", "", "", fmt.Errorf("%q names no memory tool of a profile", u)
	}
	return meshID, InteractionProfileID(profile), name, nil
}

// expandParts are the memory searches and query tools an expand tool's URL
// names: the profiles they belong to, in the order the URL first names them,
// and each part.
type expandParts struct {
	profiles []InteractionProfileID
	named    map[expandPart]bool
}

// expandPart is one memory search or query tool of a profile. kind is the URL
// parameter that names it: expandSearchParameter or expandQueryParameter.
type expandPart struct {
	profile InteractionProfileID
	kind    string
	name    string
}

// parseExpandToolURL reads the mesh, the tool name and the parts that may be
// read through off the URL of a tool that reads around a record.
func parseExpandToolURL(u *url.URL) (string, string, expandParts, error) {
	parts := expandParts{named: map[expandPart]bool{}}
	meshID, path, err := meshAndPath(u)
	if err != nil {
		return "", "", parts, err
	}
	if path == "" || strings.Contains(path, "/") {
		return "", "", parts, fmt.Errorf("%q names no memory tool of a record", u)
	}
	query := u.Query()
	for _, kind := range []string{expandSearchParameter, expandQueryParameter} {
		for _, value := range query[kind] {
			profile, name, ok := strings.Cut(value, "/")
			if !ok || profile == "" {
				return "", "", parts, fmt.Errorf("%q names a %s of no profile", u, kind)
			}
			id := InteractionProfileID(profile)
			if !slices.Contains(parts.profiles, id) {
				parts.profiles = append(parts.profiles, id)
			}
			parts.named[expandPart{id, kind, name}] = true
		}
	}
	return meshID, path, parts, nil
}

// meshAndPath reads the mesh a tool URL names, and what follows it.
func meshAndPath(u *url.URL) (string, string, error) {
	host, err := url.PathUnescape(u.Host)
	if err != nil {
		return "", "", fmt.Errorf("%q names no mesh: %w", u.Host, err)
	}
	if host == "" {
		return "", "", fmt.Errorf("%q names no mesh", u.Host)
	}
	return host, strings.TrimPrefix(u.Path, "/"), nil
}

// renderToolReplyError replies to a call by telling the agent what it did wrong, rather than
// failing the turn. The agent can read it and call again.
func renderToolReplyError(req *toolCall, message string) error {
	return req.reply(&externaltool.CallResponse{
		Output:  []any{serializable.VString(message)},
		IsError: true,
	})
}

// readStringArgument reads one string argument of a call.
func readStringArgument(args serializable.VMap, name string) (string, error) {
	if args == nil {
		return "", fmt.Errorf("missing %s", name)
	}
	value, ok := args.Get(name)
	if !ok {
		return "", fmt.Errorf("missing %s", name)
	}
	text, ok := value.(serializable.VString)
	if !ok {
		return "", fmt.Errorf("%s is not a string", name)
	}
	return string(text), nil
}

// readIntArgument reads one whole number argument of a call.
func readIntArgument(args serializable.VMap, name string) (int, error) {
	if args == nil {
		return 0, fmt.Errorf("missing %s", name)
	}
	value, ok := args.Get(name)
	if !ok {
		return 0, fmt.Errorf("missing %s", name)
	}
	switch number := value.(type) {
	case serializable.VInt:
		return int(number), nil
	case serializable.VFloat:
		if float64(number) != float64(int(number)) {
			return 0, fmt.Errorf("%s is not a whole number", name)
		}
		return int(number), nil
	default:
		return 0, fmt.Errorf("%s is not a number", name)
	}
}

// runExpandTool runs one of the tools that read around what an agent was given.
func (e *ToolExecutor) runExpandTool(
	ctx context.Context,
	req *toolCall,
	store *Store,
	name string,
	readable readableSelections,
	withIdentity bool,
) error {
	partition := mnemonic.Partition(store.ID)
	switch name {
	case aroundQuoteTool:
		return e.handleAroundQuote(ctx, req, partition, readable, withIdentity)
	case quoteOfFactTool:
		return e.handleQuoteOfFact(ctx, req, partition, readable, withIdentity)
	case factsOfSummaryTool:
		return e.handleFactsOfSummary(ctx, req, partition, readable, withIdentity)
	default:
		return fmt.Errorf("memory: %q is not a memory tool", name)
	}
}

// handleAroundQuote reads the quotes on either side of one quote.
func (e *ToolExecutor) handleAroundQuote(
	ctx context.Context,
	req *toolCall,
	partition mnemonic.Partition,
	readable readableSelections,
	withIdentity bool,
) error {
	ref, err := readRecordArgument(req, quoteParameter, mnemonic.RecordChunk)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}
	quote, err := e.service.engine.Chunks(ctx, partition, []mnemonic.ChunkID{mnemonic.ChunkID(ref.ID)})
	if err != nil {
		return fmt.Errorf("memory: read a quote: %w", err)
	}
	if len(quote) == 0 || !readable.hold(quote[0].Tags) {
		return renderToolReplyRecordGone(req, mnemonic.ErrNotFound, "that quote")
	}
	before, err := readIntArgument(req.Input, beforeParameter)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}
	after, err := readIntArgument(req.Input, afterParameter)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}
	before = min(max(before, 0), aroundLimit)
	after = min(max(after, 0), aroundLimit)

	value, err := e.service.engine.ChunksBefore(ctx, partition, mnemonic.ChunkID(ref.ID), before)
	if err != nil {
		return fmt.Errorf("memory: read the quotes before a quote: %w", err)
	}
	// They come back nearest first, and a prompt reads them in the order they
	// were said.
	chunks := make([]mnemonic.Chunk, 0, len(value)+after)
	for i := len(value) - 1; i >= 0; i-- {
		chunks = append(chunks, value[i])
	}
	following, err := e.service.engine.ChunksAfter(ctx, partition, mnemonic.ChunkID(ref.ID), after)
	if err != nil {
		return fmt.Errorf("memory: read the quotes after a quote: %w", err)
	}
	chunks = append(chunks, following...)

	if len(chunks) == 0 {
		return renderToolReplyText(req, "Nothing was said around that.")
	}
	return renderToolReplyText(req, renderToolReplyChunks(chunks, withIdentity))
}

// handleQuoteOfFact reads the quote that one fact was drawn from.
func (e *ToolExecutor) handleQuoteOfFact(
	ctx context.Context,
	req *toolCall,
	partition mnemonic.Partition,
	readable readableSelections,
	withIdentity bool,
) error {
	ref, err := readRecordArgument(req, factParameter, mnemonic.RecordFact)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}

	fact, err := e.service.engine.Fact(ctx, partition, mnemonic.FactID(ref.ID))
	if err != nil {
		return renderToolReplyRecordGone(req, err, "that fact")
	}
	if !readable.hold(fact.Tags) {
		return renderToolReplyRecordGone(req, mnemonic.ErrNotFound, "that fact")
	}
	if fact.Chunk == 0 {
		return renderToolReplyText(req, "That was told to us directly, so there is nothing it was drawn from.")
	}

	value, err := e.service.engine.Chunks(ctx, partition, []mnemonic.ChunkID{fact.Chunk})
	if err != nil {
		return fmt.Errorf("memory: read the quote a fact came from: %w", err)
	}
	if len(value) == 0 {
		return renderToolReplyText(req, "What that was drawn from is no longer kept.")
	}
	return renderToolReplyText(req, renderToolReplyChunks(value, withIdentity))
}

// handleFactsOfSummary reads the facts that one summary was drawn from.
func (e *ToolExecutor) handleFactsOfSummary(
	ctx context.Context,
	req *toolCall,
	partition mnemonic.Partition,
	readable readableSelections,
	withIdentity bool,
) error {
	ref, err := readRecordArgument(req, summaryParameter, mnemonic.RecordObservation)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}

	observation, err := e.service.engine.Observation(ctx, partition, mnemonic.ObservationID(ref.ID))
	if err != nil {
		return renderToolReplyRecordGone(req, err, "that summary")
	}
	if !readable.hold([]mnemonic.Tag{observation.ScopeTag}) {
		return renderToolReplyRecordGone(req, mnemonic.ErrNotFound, "that summary")
	}
	if len(observation.Facts) == 0 {
		return renderToolReplyText(req, "That summary holds no facts any more.")
	}

	// A fact removed since the summary was written is left out of this read
	// rather than failing the ones that remain.
	facts, err := e.service.engine.FactsByID(ctx, partition, observation.Facts)
	if err != nil {
		return renderToolReplyRecordGone(req, err, "the facts of that summary")
	}
	var sb strings.Builder
	for _, fact := range facts {
		model.WriteMemoryXML(&sb, modelMemoryRecord(memoryOfFact(fact), withIdentity))
	}
	if sb.Len() == 0 {
		return renderToolReplyText(req, "The facts of that summary are no longer kept.")
	}
	return renderToolReplyText(req, sb.String())
}

// readRecordArgument reads a record ID off a call, and says what
// went wrong in words the agent can act on.
func readRecordArgument(req *toolCall, name string, want mnemonic.RecordType) (mnemonic.RecordRef, error) {
	id, err := readStringArgument(req.Input, name)
	if err != nil {
		return mnemonic.RecordRef{}, err
	}
	ref, err := parseRecordIdentity(id)
	if err != nil {
		return mnemonic.RecordRef{}, fmt.Errorf("%q names no record you were given", id)
	}
	if ref.Type != want {
		return mnemonic.RecordRef{}, fmt.Errorf("%q names a %s, and %s takes a %s",
			id, modelMemoryKind(ref.Type), name, modelMemoryKind(want))
	}
	return ref, nil
}

// renderToolReplyText replies with what a tool read.
func renderToolReplyText(req *toolCall, text string) error {
	return req.reply(&externaltool.CallResponse{
		Output: []any{serializable.VString(text)},
	})
}

// renderToolReplyRecordGone is the reply to a call that named a record the memory no longer
// holds.
func renderToolReplyRecordGone(req *toolCall, err error, what string) error {
	if errors.Is(err, mnemonic.ErrNotFound) {
		return renderToolReplyError(req, "This memory no longer holds "+what+".")
	}
	return fmt.Errorf("memory: read %s: %w", what, err)
}

// handleWrite puts one claim in a mesh's memory, under the tool's tags.
func (e *ToolExecutor) handleWrite(
	ctx context.Context,
	req *toolCall,
	store *Store,
	tool WriteTool,
) error {
	text, err := readStringArgument(req.Input, textParameter)
	if err != nil {
		return renderToolReplyError(req, err.Error())
	}
	if strings.TrimSpace(text) == "" {
		return renderToolReplyError(req, fmt.Sprintf("%s is empty", textParameter))
	}

	tags, err := e.tagsToWrite(ctx, req, tool)
	if err != nil {
		return err
	}

	// The claim is kept whether or not any scope of this store consolidates it.
	// The agent asked for it, and a recall returns it either way.
	scopes, err := e.service.ScopesOf(ctx, store.ID)
	if err != nil {
		return err
	}
	if err := e.service.engine.WriteFact(ctx, mnemonic.Partition(store.ID), scopes.All(), mnemonic.WrittenFact{
		Text:       text,
		Class:      mnemonic.ClassWorld,
		ObservedAt: time.Now().UTC(),
		Tags:       tags,
	}); err != nil {
		return fmt.Errorf("memory: handleWrite into store %s: %w", string(store.ID), err)
	}
	return req.reply(&externaltool.CallResponse{
		Output: []any{serializable.VString("Remembered.")},
	})
}

// tagsToWrite are the tags to put on what one handleWrite tool writes. It reads the
// tags of the request and of its conversation where a mapping of the tool asks
// for them.
//
// The mappings apply in order, and a later one replaces every tag of a key an
// earlier one set. A key can have several values, so a mapping that brings two
// values for one key applies both.
func (e *ToolExecutor) tagsToWrite(
	ctx context.Context,
	req *toolCall,
	tool WriteTool,
) ([]mnemonic.Tag, error) {
	var mergedTags []*conversation.Tag
	if tool.readsRequest() {
		mergedTags = req.mergedTags
	}
	return tool.tagsFor(mergedTags), nil
}
