package memory_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool/externaltooltest"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// captureReplier keeps what a tool answered.
type captureReplier struct {
	response *externaltool.CallResponse
}

// text is what the tool wrote, as one string.
func (c *captureReplier) text(t *testing.T) string {
	t.Helper()
	if c.response == nil {
		t.Fatal("the tool answered nothing")
	}
	var sb strings.Builder
	for _, out := range c.response.Output {
		part, ok := out.(serializable.VString)
		if !ok {
			t.Fatalf("the tool answered with %T, want text", out)
		}
		sb.WriteString(string(part))
	}
	return sb.String()
}

// withQueryTool seeds a mesh whose memory holds what two people said, and
// returns an agent's provider holding one profile with the tool given.
func withQueryTool(
	t *testing.T,
	tool memory.QueryTool,
	allowExpansion bool,
) (recorded, []*memory.InteractionProfile) {
	t.Helper()
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                      "support",
		IngestConversations:       true,
		IndexConversationMessages: true,
		UserNameTagKey:            optional.Of("user"),
	})
	r.record(t, saidBy("request:1", "Ada", "my label printer jams every few labels", 1))
	r.record(t, saidBy("request:2", "Bo", "my label printer is out of ribbon", 1))

	profile, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name:           "remembers",
				QueryTools:     []memory.QueryTool{tool},
				AllowExpansion: allowExpansion,
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return r, memoryProfilesOf(profile)
}

// toolsOf runs the provider and returns the tools it offered.
func toolsOf(
	t *testing.T,
	r recorded,
	profiles []*memory.InteractionProfile,
	request conversation.Request,
) []*externaltool.Definition {
	t.Helper()
	return toolsIn(t, r, profiles, fakeConversation{id: "rcnv_Ada"}, request)
}

// toolsIn is toolsOf for a request of the conversation given.
func toolsIn(
	t *testing.T,
	r recorded,
	profiles []*memory.InteractionProfile,
	convo conversation.Conversation,
	request conversation.Request,
) []*externaltool.Definition {
	t.Helper()
	defs, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]*externaltool.Definition, error) {
		return r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
			GetAgentToolDefinitions(ctx, convo, request)
	})
	if err != nil {
		t.Fatalf("GetAgentToolDefinitions: %v", err)
	}
	return defs
}

// call runs one tool through the executor and returns what it answered. The
// tags are the ones of the request the call came from.
func call(t *testing.T, r recorded, toolURL *url.URL, args map[string]any, tags ...*conversation.Tag) *captureReplier {
	t.Helper()
	return callIn(t, r, toolURL, args, fakeConversation{id: "rcnv_Ada", tags: tags})
}

// callIn is call for a request of the conversation given.
func callIn(t *testing.T, r recorded, toolURL *url.URL, args map[string]any, convo fakeConversation) *captureReplier {
	t.Helper()
	props := make([]serializable.ObjectProperty, 0, len(args))
	for k, v := range args {
		switch arg := v.(type) {
		case string:
			props = append(props, serializable.ObjectProperty{Key: k, Value: serializable.VString(arg)})
		case int:
			props = append(props, serializable.ObjectProperty{Key: k, Value: serializable.VInt(arg)})
		default:
			t.Fatalf("an argument of type %T", v)
		}
	}
	executors := r.svc.ToolExecutors()
	executor, ok := executors[memory.QueryURLScheme]
	if !ok {
		t.Fatal("memory answers no tool scheme")
	}
	result, err := externaltooltest.Run(t.Context(), executor, &externaltool.CallRequest{
		Conversation: convo,
		ToolURL:      toolURL,
		Input:        serializable.NewMap(props...),
	}, nil, func(ctx context.Context, readOnly bool, fn func(context.Context) error) error {
		_, err := tx.DoTx(ctx, r.db, &tx.Opts{ReadOnly: readOnly}, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, fn(ctx)
		})
		return err
	})
	if err != nil {
		t.Fatalf("tool call: %v", err)
	}
	return &captureReplier{response: result.Response}
}

// searches is a tool that reads what was said.
func searches(name string, selection memory.Selection) memory.QueryTool {
	return memory.QueryTool{
		ToolName:    name,
		Description: "Searches what this customer has said before.",
		RecordTypes: []memory.RecordType{memory.RecordTypeChunk},
		Selection:   selection,
		TokenBudget: 500,
	}
}

// An agent holding a query tool is offered it, with the description it was
// configured with and a query to fill in.
func TestAQueryToolIsOfferedToTheAgent(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{Kind: memory.SelectionKindAll}), false)

	defs := toolsOf(t, r, profiles, nil)
	if len(defs) != 1 {
		t.Fatalf("%d tools offered, want 1", len(defs))
	}
	def := defs[0]
	if def.Name != "search_memory" {
		t.Errorf("the tool is called %q, want %q", def.Name, "search_memory")
	}
	if def.Description != "Searches what this customer has said before." {
		t.Errorf("the tool is described as %q", def.Description)
	}
	if def.URL.Scheme != memory.QueryURLScheme {
		t.Errorf("the tool is at %s, want the query tool scheme", def.URL)
	}

	schema, err := json.Marshal(def.MessageType.EncodeJSONSchema())
	if err != nil {
		t.Fatalf("marshal the schema: %v", err)
	}
	if !strings.Contains(string(schema), `"query"`) {
		t.Errorf("the tool takes no query: %s", schema)
	}
	if strings.Contains(string(schema), `"effort"`) {
		t.Errorf("a tool of one budget asks for an effort: %s", schema)
	}
}

// Calling the tool searches the memory and answers with what it found.
func TestAQueryToolAnswersWithWhatItFound(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{Kind: memory.SelectionKindAll}), false)

	defs := toolsOf(t, r, profiles, nil)
	got := call(t, r, defs[0].URL, map[string]any{"query": "label printer"})
	if got.response.IsError {
		t.Fatalf("the tool answered with an error: %s", got.text(t))
	}
	text := got.text(t)
	if !strings.Contains(text, "jams every few labels") || !strings.Contains(text, "out of ribbon") {
		t.Errorf("the tool left out what it should have found:\n%s", text)
	}
	if !strings.Contains(text, "<quote") {
		t.Errorf("the tool answered in the words of the store:\n%s", text)
	}
	if strings.Contains(text, " id=") {
		t.Errorf("a record states its identity to an agent that cannot read further:\n%s", text)
	}
}

// A tool that selects by a tag of the request reads what the request that
// called it carries under that key, and one tool is one URL whatever that is.
func TestAQueryToolMatchesTheTagOfTheRequest(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		}), false)

	request := fakeRequest{tags: []*conversation.Tag{{Name: "user", Value: "Bo"}}}
	defs := toolsOf(t, r, profiles, request)
	if len(defs) != 1 {
		t.Fatalf("%d tools offered, want 1", len(defs))
	}

	text := call(t, r, defs[0].URL, map[string]any{"query": "label printer"},
		&conversation.Tag{Name: "user", Value: "Bo"}).text(t)
	if !strings.Contains(text, "out of ribbon") {
		t.Errorf("the tool left out what the tag of the request reads:\n%s", text)
	}
	if strings.Contains(text, "jams every few labels") {
		t.Errorf("the tool read another value of that key:\n%s", text)
	}

	// The same tool, called under another request, reads that one.
	other := call(t, r, defs[0].URL, map[string]any{"query": "label printer"},
		&conversation.Tag{Name: "user", Value: "Ada"}).text(t)
	if !strings.Contains(other, "jams every few labels") || strings.Contains(other, "out of ribbon") {
		t.Errorf("the tool read the same records for another request:\n%s", other)
	}

}

// A query tool reads the tags of the conversation as well as the request's,
// both when it is offered and when a call is answered.
func TestAQueryToolMatchesTheTagOfTheConversation(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		}), false)

	convo := fakeConversation{id: "rcnv_Ada", conversationTags: []*conversation.Tag{{Name: "user", Value: "Bo"}}}
	defs := toolsIn(t, r, profiles, convo, fakeRequest{})
	if len(defs) != 1 {
		t.Fatalf("%d tools offered, want 1", len(defs))
	}

	text := callIn(t, r, defs[0].URL, map[string]any{"query": "label printer"}, convo).text(t)
	if !strings.Contains(text, "out of ribbon") {
		t.Errorf("the tool left out what the tag of the conversation reads:\n%s", text)
	}
	if strings.Contains(text, "jams every few labels") {
		t.Errorf("the tool read another value of that key:\n%s", text)
	}
}

// A request that says nothing of who it came from is offered no tool that reads
// the memory of whoever that is: an agent given a tool it cannot use spends a
// call to find that out.
func TestAQueryToolIsNotOfferedWhereTheRequestMatchesNoTag(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		}), false)

	request := fakeRequest{tags: []*conversation.Tag{{Name: "channel", Value: "email"}}}
	if defs := toolsOf(t, r, profiles, request); len(defs) != 0 {
		t.Errorf("%d tools offered to a request with no such tag, want none", len(defs))
	}
}

// A call can still arrive for a request with no such tag: the tags are
// read again when the call is answered, and a call dispatched onto a queue is
// answered later. It is refused rather than answered from the whole store.
func TestACallForARequestThatMatchesNoTagIsRefused(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		}), false)

	defs := toolsOf(t, r, profiles, fakeRequest{tags: []*conversation.Tag{{Name: "user", Value: "Bo"}}})
	got := call(t, r, defs[0].URL, map[string]any{"query": "label printer"},
		&conversation.Tag{Name: "channel", Value: "email"})
	if !got.response.IsError {
		t.Errorf("a request with no such tag was answered: %s", got.text(t))
	}
	if strings.Contains(got.text(t), "label printer") {
		t.Errorf("a request with no such tag was answered from the store: %s", got.text(t))
	}
}

// A tool with effort levels asks the model which one it wants, and returns what
// that level allows.
func TestAQueryToolWithEffortLevelsAsksForOne(t *testing.T) {
	tool := searches("search_memory", memory.Selection{Kind: memory.SelectionKindAll})
	tool.TokenBudget = 0
	tool.EffortLevels = []memory.QueryEffortLevel{
		{Level: "quick", TokenBudget: 30},
		{Level: "deep", TokenBudget: 2000},
	}
	r, profiles := withQueryTool(t, tool, false)

	defs := toolsOf(t, r, profiles, nil)
	schema, err := json.Marshal(defs[0].MessageType.EncodeJSONSchema())
	if err != nil {
		t.Fatalf("marshal the schema: %v", err)
	}
	for _, want := range []string{`"effort"`, `"quick"`, `"deep"`, `"enum"`} {
		if !strings.Contains(string(schema), want) {
			t.Errorf("the schema does not state %s: %s", want, schema)
		}
	}

	// The schema lists the levels; what the model sends is checked again.
	if err := defs[0].MessageType.Validate(serializable.NewMap(
		serializable.ObjectProperty{Key: "query", Value: serializable.VString("label printer")},
		serializable.ObjectProperty{Key: "effort", Value: serializable.VString("exhaustive")},
	)); err == nil {
		t.Error("a level the tool does not hold was accepted")
	}

	deep := call(t, r, defs[0].URL, map[string]any{"query": "label printer", "effort": "deep"}).text(t)
	quick := call(t, r, defs[0].URL, map[string]any{"query": "label printer", "effort": "quick"}).text(t)
	if len(quick) >= len(deep) {
		t.Errorf("a quick read returned as much as a deep one:\nquick:\n%s\ndeep:\n%s", quick, deep)
	}

	got := call(t, r, defs[0].URL, map[string]any{"query": "label printer", "effort": "exhaustive"})
	if !got.response.IsError {
		t.Errorf("a call of a level the tool does not hold was answered: %s", got.text(t))
	}
}

// An agent that can read further around what it was given is told what each
// record is, so that it can name one back.
func TestAQueryToolStatesIdentitiesWhereExpansionIsAllowed(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{Kind: memory.SelectionKindAll}), true)

	defs := toolsOf(t, r, profiles, nil)
	text := call(t, r, defs[0].URL, map[string]any{"query": "label printer"}).text(t)
	if !strings.Contains(text, ` id="chunk-`) {
		t.Errorf("a record states no identity to an agent that can read further:\n%s", text)
	}
}

// A search that finds nothing says so, rather than answering with an empty
// section that reads as if the memory holds nothing at all.
func TestAQueryToolThatFindsNothingSaysSo(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{Kind: memory.SelectionKindAll}), false)

	defs := toolsOf(t, r, profiles, nil)
	got := call(t, r, defs[0].URL, map[string]any{"query": "the quarterly revenue forecast"})
	if got.response.IsError {
		t.Fatalf("a search that found nothing is an error: %s", got.text(t))
	}
	if !strings.Contains(got.text(t), "Nothing is remembered") {
		t.Errorf("the tool answered %q", got.text(t))
	}
}

// A mesh that has no memory offers no memory tool.
func TestAnAgentOfAMeshWithNoMemoryIsOfferedNoTool(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{Kind: memory.SelectionKindAll}), false)

	defs := toolsOf(t, r, profiles, nil)
	if _, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (struct{}, error) {
		_, err := configuration.NewMeshQueries(r.db).UpdateMesh(ctx, r.meshID,
			&configuration.MeshUpdateParams{MemoryStoreID: optional.Nil[configuration.MemoryStoreID]()})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("ClearMeshMemoryStore: %v", err)
	}

	if defs := toolsOf(t, r, profiles, nil); len(defs) != 0 {
		t.Errorf("%d tools offered by a mesh with no memory, want none", len(defs))
	}

	// A call that was in flight when the mesh's memory store was unset is refused rather
	// than answered with nothing.
	got := call(t, r, defs[0].URL, map[string]any{"query": "label printer"})
	if !got.response.IsError {
		t.Errorf("a call against a mesh with no memory was answered: %s", got.text(t))
	}
}

// A tool that the profile no longer holds is refused, because the definition
// the model was given was written before the profile changed.
func TestACallOfAToolThatIsGoneIsRefused(t *testing.T) {
	r, profiles := withQueryTool(t, searches("search_memory",
		memory.Selection{Kind: memory.SelectionKindAll}), false)

	defs := toolsOf(t, r, profiles, nil)
	if _, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).UpdateMemoryInteractionProfile(ctx,
			profileRowID(t, profiles[0].ID), &configuration.MemoryInteractionProfileUpdateParams{
				QueryTools: optional.Of([]memory.QueryTool{}),
			})
	}); err != nil {
		t.Fatalf("UpdateMemoryInteractionProfile: %v", err)
	}

	got := call(t, r, defs[0].URL, map[string]any{"query": "label printer"})
	if !got.response.IsError {
		t.Errorf("a call of a tool that is gone was answered: %s", got.text(t))
	}
}
