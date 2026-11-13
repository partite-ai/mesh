package memory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// readsRecords is an injection over the record kinds named, which is what
// decides whether an agent is offered the tools that read around them.
func readsRecords(kinds ...memory.RecordType) memory.ContextInjection {
	return memory.ContextInjection{
		Description: "What is remembered.",
		TokenBudget: 500,
		RecordTypes: kinds,
		Selection:   memory.Selection{Kind: memory.SelectionKindAll},
		Query: memory.QuerySource{
			Kind: memory.QuerySourceKindFixed,
			Text: "label printer",
		},
	}
}

// withExpansion seeds a mesh whose memory holds a conversation of five turns,
// and returns an agent's provider that reads the kinds named.
func withExpansion(
	t *testing.T,
	allowExpansion bool,
	kinds ...memory.RecordType,
) (recorded, []*memory.InteractionProfile) {
	t.Helper()
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                      "support",
		IngestConversations:       true,
		IndexConversationMessages: true,
		UserNameTagKey:            optional.Of("user"),
	})
	// One conversation, so that the turns are around each other. saidBy puts
	// each speaker in a conversation of their own, which is not what a
	// conversation of two people is.
	for i, said := range []struct {
		user, text string
		role       conversation.SpeakerRole
	}{
		{"Ada", "my label printer jams every few labels", conversation.SpeakerRoleUser},
		{"support", "which model is it", conversation.SpeakerRoleAgent},
		{"Ada", "the LP-400", conversation.SpeakerRoleUser},
		{"support", "have you cleaned the roller", conversation.SpeakerRoleAgent},
		{"Ada", "not yet", conversation.SpeakerRoleUser},
	} {
		turn := saidBy("request:"+said.text, said.user, said.text, int64(i+1))
		turn.ConversationID = "rcnv_Ada"
		turn.Role = said.role
		r.record(t, turn)
	}

	profile, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name:              "remembers",
				ContextInjections: []memory.ContextInjection{readsRecords(kinds...)},
				AllowExpansion:    allowExpansion,
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return r, memoryProfilesOf(profile)
}

// toolNamed is the tool of one name that the agent was offered.
func toolNamed(defs []*externaltool.Definition, name string) *externaltool.Definition {
	for _, def := range defs {
		if def.Name == name {
			return def
		}
	}
	return nil
}

// quoteOf is the identity of the quote holding the text named, as an agent is
// given it.
func quoteOf(t *testing.T, r recorded, want string) string {
	t.Helper()
	results, err := r.svc.Engine().Recall(t.Context(), mnemonic.Partition(r.storeID.ExternalRepresentation()), mnemonic.RecallQuery{
		Conversation: "rcnv_Ada",
		Budget:       5000,
	})
	if err != nil {
		t.Fatalf("Recall: %v", err)
	}
	for _, record := range results.Records {
		if strings.Contains(record.Record.Text, want) {
			return identityOf(record.Record.Ref)
		}
	}
	t.Fatalf("the conversation holds no quote of %q", want)
	return ""
}

// An agent that reads quotes is offered the tool that reads around one, and
// neither of the others.
func TestTheToolsOfferedFollowWhatTheAgentReads(t *testing.T) {
	for _, tc := range []struct {
		name  string
		kinds []memory.RecordType
		want  []string
	}{
		{
			name:  "quotes alone",
			kinds: []memory.RecordType{memory.RecordTypeChunk},
			want:  []string{"memory_read_around_quote"},
		},
		{
			name:  "facts alone",
			kinds: []memory.RecordType{memory.RecordTypeFact},
			want:  []string{"memory_read_source_quote_of_fact"},
		},
		{
			name:  "summaries alone",
			kinds: []memory.RecordType{memory.RecordTypeObservation},
			want:  []string{"memory_read_source_facts_of_summary"},
		},
		{
			name: "everything",
			kinds: []memory.RecordType{
				memory.RecordTypeChunk,
				memory.RecordTypeFact,
				memory.RecordTypeObservation,
			},
			want: []string{
				"memory_read_around_quote",
				"memory_read_source_quote_of_fact",
				"memory_read_source_facts_of_summary",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, profiles := withExpansion(t, true, tc.kinds...)
			defs := toolsOf(t, r, profiles, nil)

			names := make([]string, 0, len(defs))
			for _, def := range defs {
				names = append(names, def.Name)
			}
			if len(names) != len(tc.want) {
				t.Fatalf("the agent was offered %v, want %v", names, tc.want)
			}
			for _, want := range tc.want {
				if toolNamed(defs, want) == nil {
					t.Errorf("the agent was offered %v, want %v", names, tc.want)
				}
			}
		})
	}
}

// An agent whose profiles do not allow expansion is offered none of them: it is
// never told a record ID, so it could name none back.
func TestNoExpansionToolWhereExpansionIsNotAllowed(t *testing.T) {
	r, profiles := withExpansion(t, false,
		memory.RecordTypeChunk,
		memory.RecordTypeFact,
		memory.RecordTypeObservation)

	if defs := toolsOf(t, r, profiles, nil); len(defs) != 0 {
		t.Errorf("%d tools offered where expansion is not allowed, want none", len(defs))
	}
}

// The tool that reads around a quote reads the turns on either side of it, in
// the order they were said.
func TestReadingAroundAQuoteReadsBothSides(t *testing.T) {
	r, profiles := withExpansion(t, true, memory.RecordTypeChunk)

	middle := quoteOf(t, r, "the LP-400")

	defs := toolsOf(t, r, profiles, nil)
	tool := toolNamed(defs, "memory_read_around_quote")
	if tool == nil {
		t.Fatal("the agent was offered no tool to read around a quote")
	}

	got := call(t, r, tool.URL, map[string]any{"quote_id": middle, "before": 1, "after": 2})
	if got.response.IsError {
		t.Fatalf("the call was refused: %s", got.text(t))
	}
	text := got.text(t)
	for _, want := range []string{"which model is it", "have you cleaned the roller", "not yet"} {
		if !strings.Contains(text, want) {
			t.Errorf("the quotes around it leave out %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "the LP-400") {
		t.Errorf("the quotes around it hold the quote itself:\n%s", text)
	}
	if strings.Contains(text, "jams every few labels") {
		t.Errorf("the quotes around it reach further back than asked:\n%s", text)
	}
	// They read in the order they were said.
	if strings.Index(text, "which model is it") > strings.Index(text, "not yet") {
		t.Errorf("the quotes are out of order:\n%s", text)
	}
	// Each one says who said it, and carries its own ID.
	if !strings.Contains(text, `said_by="Ada"`) || !strings.Contains(text, ` id="chunk-`) {
		t.Errorf("a quote names neither its speaker nor its identity:\n%s", text)
	}
}

// A call that names the wrong kind of record is refused with what it should
// have named.
func TestReadingAroundTheWrongKindIsRefused(t *testing.T) {
	r, profiles := withExpansion(t, true,
		memory.RecordTypeChunk, memory.RecordTypeFact)

	defs := toolsOf(t, r, profiles, nil)
	tool := toolNamed(defs, "memory_read_around_quote")

	got := call(t, r, tool.URL, map[string]any{"quote_id": "fact-1", "before": 1, "after": 1})
	if !got.response.IsError {
		t.Fatalf("a call naming a fact was answered: %s", got.text(t))
	}
	if !strings.Contains(got.text(t), "quote") {
		t.Errorf("the refusal does not say what to name: %s", got.text(t))
	}

	unknown := call(t, r, tool.URL, map[string]any{"quote_id": "not an id", "before": 1, "after": 1})
	if !unknown.response.IsError {
		t.Errorf("a call naming nothing was answered: %s", unknown.text(t))
	}
}

// A quote at the head of a conversation has nothing after it, and the tool says
// so rather than answering with nothing at all.
func TestReadingAroundTheNewestQuoteSaysSo(t *testing.T) {
	r, profiles := withExpansion(t, true, memory.RecordTypeChunk)

	newest := quoteOf(t, r, "not yet")

	defs := toolsOf(t, r, profiles, nil)
	tool := toolNamed(defs, "memory_read_around_quote")
	got := call(t, r, tool.URL, map[string]any{"quote_id": newest, "before": 0, "after": 3})
	if got.response.IsError {
		t.Fatalf("the call was refused: %s", got.text(t))
	}
	if !strings.Contains(got.text(t), "Nothing was said around that") {
		t.Errorf("the tool answered %q", got.text(t))
	}
}

// The schema of the tool that reads around a quote gives the bounds of what it
// will read.
func TestTheSchemaOfReadingAroundAQuoteStatesItsBounds(t *testing.T) {
	r, profiles := withExpansion(t, true, memory.RecordTypeChunk)
	defs := toolsOf(t, r, profiles, nil)
	tool := toolNamed(defs, "memory_read_around_quote")

	schema, err := json.Marshal(tool.MessageType.EncodeJSONSchema())
	if err != nil {
		t.Fatalf("marshal the schema: %v", err)
	}
	for _, want := range []string{`"quote_id"`, `"before"`, `"after"`, `"maximum"`} {
		if !strings.Contains(string(schema), want) {
			t.Errorf("the schema does not state %s: %s", want, schema)
		}
	}
	if err := tool.MessageType.Validate(serializable.NewMap(
		serializable.ObjectProperty{Key: "quote_id", Value: serializable.VString("chunk-1")},
		serializable.ObjectProperty{Key: "before", Value: serializable.VInt(500)},
		serializable.ObjectProperty{Key: "after", Value: serializable.VInt(0)},
	)); err == nil {
		t.Error("a window wider than the tool reads was accepted")
	}
}

// A fact that was told to the memory directly came from nothing, and the tool
// that reads what a fact came from says so rather than answering with nothing.
func TestTheSourceOfAFactThatWasToldDirectly(t *testing.T) {
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                      "support",
		IngestConversations:       true,
		IndexConversationMessages: true,
		UserNameTagKey:            optional.Of("user"),
	})
	if _, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (struct{}, error) {
		_, err := configuration.NewMemoryStoreScopeQueries(r.db).CreateMemoryStoreScope(ctx,
			&configuration.MemoryStoreScopeCreateParams{
				MemoryStoreID:               r.storeID,
				Kind:                        configuration.MemoryStoreScopeKindSliced,
				Key:                         "user",
				Match:                       "user",
				ConsolidationEnabled:        true,
				ConsolidationModelProfileID: optional.Of(r.modelProfileID),
			})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("create scope: %v", err)
	}

	// One profile that writes facts, reads them back, and allows expansion.
	profile, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				ContextInjections: []memory.ContextInjection{readsRecords(memory.RecordTypeFact)},
				WriteTools: []memory.WriteTool{remembers("remember",
					memory.TagMapping{Kind: memory.TagMappingKindAllFromRequest})},
				AllowExpansion: true,
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	profiles := memoryProfilesOf(profile)

	defs := toolsOf(t, r, profiles, nil)
	write := toolNamed(defs, "remember")
	if write == nil {
		t.Fatal("the agent was offered no tool to remember with")
	}
	call(t, r, write.URL, map[string]any{"text": "Ada prints on 4x6 thermal labels."},
		&conversation.Tag{Name: "user", Value: "Ada"})

	facts := written(t, r)
	if len(facts) != 1 {
		t.Fatalf("%d facts written, want one", len(facts))
	}
	id := identityOf(mnemonic.RecordRef{Type: mnemonic.RecordFact, ID: int64(facts[0].ID)})

	source := toolNamed(defs, "memory_read_source_quote_of_fact")
	if source == nil {
		t.Fatal("the agent was offered no tool to read what a fact came from")
	}
	got := call(t, r, source.URL, map[string]any{"fact_id": id})
	if got.response.IsError {
		t.Fatalf("the call was refused: %s", got.text(t))
	}
	if !strings.Contains(got.text(t), "told to us directly") {
		t.Errorf("the tool answered %q", got.text(t))
	}
}

// A record the memory no longer holds is refused with a reason the agent can
// read, rather than failing the turn.
func TestReadingAroundARecordThatIsGoneIsRefused(t *testing.T) {
	r, profiles := withExpansion(t, true,
		memory.RecordTypeFact, memory.RecordTypeObservation)
	defs := toolsOf(t, r, profiles, nil)

	for _, tc := range []struct{ tool, parameter, id string }{
		{"memory_read_source_quote_of_fact", "fact_id", "fact-404"},
		{"memory_read_source_facts_of_summary", "summary_id", "observation-404"},
	} {
		def := toolNamed(defs, tc.tool)
		if def == nil {
			t.Fatalf("the agent was offered no %s", tc.tool)
		}
		got := call(t, r, def.URL, map[string]any{tc.parameter: tc.id})
		if !got.response.IsError {
			t.Errorf("%s answered for a record that is gone: %s", tc.tool, got.text(t))
		}
		if !strings.Contains(got.text(t), "no longer holds") {
			t.Errorf("%s answered %q", tc.tool, got.text(t))
		}
	}
}

// identityOf names a record the way an injected memory names it. The package
// writes that name into the prompt and reads it back off a tool call, so a test
// that calls a tool builds it the same way.
func identityOf(ref mnemonic.RecordRef) string {
	return fmt.Sprintf("%s-%d", ref.Type, ref.ID)
}

// Record IDs are numbered in order, so an agent could name a record it was
// never given. Reading around one is allowed only when a selection of a
// profile that allows expansion reads it for this request.
func TestReadingAroundARecordOutsideTheSelectionIsRefused(t *testing.T) {
	injection := chunksOf(
		"what this customer said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{Source: memory.TagSourceKindRequestTag, TagKey: "user"}},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, true)
	bo := []*conversation.Tag{{Name: "user", Value: "Bo"}}

	tool := toolNamed(toolsOf(t, r, profiles, fakeRequest{tags: bo}), "memory_read_around_quote")
	if tool == nil {
		t.Fatal("the agent was offered no tool to read around a quote")
	}

	others := call(t, r, tool.URL, map[string]any{"quote_id": quoteSaying(t, r, "jams every few labels"), "before": 1, "after": 1}, bo...)
	if !others.response.IsError || !strings.Contains(others.text(t), "no longer holds") {
		t.Errorf("reading around another user's quote answered %q", others.text(t))
	}

	own := call(t, r, tool.URL, map[string]any{"quote_id": quoteSaying(t, r, "out of ribbon"), "before": 1, "after": 1}, bo...)
	if own.response.IsError {
		t.Errorf("reading around the user's own quote was refused: %s", own.text(t))
	}
}

// quoteSaying is the identity of the quote about label printers that holds
// text.
func quoteSaying(t *testing.T, r recorded, text string) string {
	t.Helper()
	found, err := r.svc.Engine().Recall(t.Context(), mnemonic.Partition(r.storeID.ExternalRepresentation()),
		mnemonic.RecallQuery{Query: "label printer", Types: []mnemonic.RecordType{mnemonic.RecordChunk}, Budget: 5000})
	if err != nil {
		t.Fatalf("Recall: %v", err)
	}
	for _, record := range found.Records {
		if strings.Contains(record.Record.Text, text) {
			return identityOf(record.Record.Ref)
		}
	}
	t.Fatalf("memory holds no quote of %q", text)
	return ""
}

// A memory search the conversation's boundaries refused authorises no
// reading around: the expand tools read only through the searches and query
// tools the agent was allowed.
func TestReadingAroundIsLimitedToWhatTheBoundariesAllowed(t *testing.T) {
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                      "support",
		IngestConversations:       true,
		IndexConversationMessages: true,
		UserNameTagKey:            optional.Of("user"),
	})
	r.record(t, saidBy("request:1", "Ada", "my label printer jams every few labels", 1))
	r.record(t, saidBy("request:2", "Bo", "my label printer is out of ribbon", 1))
	row, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name: "remembers",
				ContextInjections: []memory.ContextInjection{chunksOf("everyone",
					memory.Selection{Kind: memory.SelectionKindAll},
					memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"})},
				QueryTools: []memory.QueryTool{searches("my_memory", memory.Selection{
					Kind: memory.SelectionKindTags,
					Tags: []memory.SelectionTag{{Source: memory.TagSourceKindRequestTag, TagKey: "user"}},
				})},
				AllowExpansion: true,
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	profiles := memoryProfilesOf(row)
	bo := []*conversation.Tag{{Name: "user", Value: "Bo"}}

	readAround := func(allowed func(boundary.Provided) bool) *url.URL {
		t.Helper()
		defs, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]*externaltool.Definition, error) {
			c, err := r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
				PrepareAllowedContext(ctx, fakeConversation{id: "rcnv_Bo", tags: bo}, "", allowed)
			if err != nil {
				return nil, err
			}
			return c.ToolDefinitions(ctx)
		})
		if err != nil {
			t.Fatal(err)
		}
		tool := toolNamed(defs, "memory_read_around_quote")
		if tool == nil {
			t.Fatal("the agent was offered no tool to read around a quote")
		}
		return tool.URL
	}
	adas := map[string]any{"quote_id": quoteSaying(t, r, "jams every few labels"), "before": 1, "after": 1}
	bos := map[string]any{"quote_id": quoteSaying(t, r, "out of ribbon"), "before": 1, "after": 1}

	refused := readAround(func(p boundary.Provided) bool {
		search, ok := p.(boundary.MemorySearch)
		return !ok || search.Name != "everyone"
	})
	if got := call(t, r, refused, adas, bo...); !got.response.IsError {
		t.Errorf("reading around a quote only the refused search reads answered %q", got.text(t))
	}
	if got := call(t, r, refused, bos, bo...); got.response.IsError {
		t.Errorf("reading around a quote the allowed query tool reads was refused: %s", got.text(t))
	}

	allowed := readAround(func(boundary.Provided) bool { return true })
	if got := call(t, r, allowed, adas, bo...); got.response.IsError {
		t.Errorf("reading around a quote the allowed search reads was refused: %s", got.text(t))
	}

	// A URL from before the parts were named names none, so reads nothing.
	old := &url.URL{Scheme: memory.ExpandURLScheme, Host: allowed.Host, Path: allowed.Path,
		RawQuery: url.Values{"profile": {string(profiles[0].ID)}}.Encode()}
	if got := call(t, r, old, bos, bo...); !got.response.IsError {
		t.Errorf("an expand URL naming only a profile answered %q", got.text(t))
	}
}
