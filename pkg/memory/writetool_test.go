package memory_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
)

// remembers is a write tool that files what it is given under the tags stated.
func remembers(name string, mappings ...memory.TagMapping) memory.WriteTool {
	return memory.WriteTool{
		ToolName:    name,
		Description: "Remembers something about this customer for next time.",
		TagMappings: mappings,
	}
}

// withWriteTool seeds a mesh whose memory holds one scope that consolidates,
// which is what a written claim is filed under, and returns the provider of an
// agent holding one profile with the tool given.
func withWriteTool(
	t *testing.T,
	tool memory.WriteTool,
	consolidating bool,
) (recorded, []*memory.InteractionProfile) {
	t.Helper()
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
				ConsolidationEnabled:        consolidating,
				ConsolidationModelProfileID: optional.Of(r.modelProfileID),
			})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("create scope: %v", err)
	}

	profile, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name:       "remembers",
				WriteTools: []memory.WriteTool{tool},
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return r, memoryProfilesOf(profile)
}

// written are the facts a mesh's memory holds, with the tags of each one.
func written(t *testing.T, r recorded) []mnemonic.Fact {
	t.Helper()
	results, err := r.svc.Engine().Facts(t.Context(), mnemonic.Partition(r.storeID.ExternalRepresentation()), mnemonic.FactSearch{Parameters: page.Parameters[mnemonic.FactSort]{Limit: 100}})
	if err != nil {
		t.Fatalf("Facts: %v", err)
	}
	return results.Records
}

// tagsOf reads the tags of one fact as "key:value" strings.
func tagsOf(fact mnemonic.Fact) []string {
	out := make([]string, 0, len(fact.Tags))
	for _, tag := range fact.Tags {
		out = append(out, tag.Key+":"+tag.Value)
	}
	return out
}

func holds(tags []string, want string) bool {
	for _, one := range tags {
		if one == want {
			return true
		}
	}
	return false
}

// A write tool takes what to remember and nothing else. What it is filed under
// is the configuration's to say, not the agent's.
func TestAWriteToolTakesTheClaimAndNotItsTags(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	if len(defs) != 1 {
		t.Fatalf("%d tools offered, want 1", len(defs))
	}
	schema, err := json.Marshal(defs[0].MessageType.EncodeJSONSchema())
	if err != nil {
		t.Fatalf("marshal the schema: %v", err)
	}
	if !strings.Contains(string(schema), `"text"`) {
		t.Errorf("the tool takes nothing to remember: %s", schema)
	}
	for _, word := range []string{`"tag`, `"user"`, `"key"`} {
		if strings.Contains(string(schema), word) {
			t.Errorf("the tool lets the agent state %s: %s", word, schema)
		}
	}
}

// What the tool writes is filed under the tags of the request it was called in.
func TestAWriteToolFilesUnderTheTagsOfTheRequest(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	got := call(t, r, defs[0].URL,
		map[string]any{"text": "Ada prints on 4x6 thermal labels."},
		&conversation.Tag{Name: "user", Value: "Ada"},
		&conversation.Tag{Name: "channel", Value: "email"})
	if got.response.IsError {
		t.Fatalf("the write was refused: %s", got.text(t))
	}
	if !strings.Contains(got.text(t), "Remembered") {
		t.Errorf("the tool answered %q", got.text(t))
	}

	facts := written(t, r)
	if len(facts) != 1 {
		t.Fatalf("%d facts written, want 1", len(facts))
	}
	if facts[0].Text != "Ada prints on 4x6 thermal labels." {
		t.Errorf("the fact says %q", facts[0].Text)
	}
	tags := tagsOf(facts[0])
	if !holds(tags, "user:Ada") || !holds(tags, "channel:email") {
		t.Errorf("the fact carries %v, want every tag of the request", tags)
	}
}

// A write tool copies the tags of the conversation as well as the request's.
// A tag both carry is written once.
func TestAWriteToolFilesUnderTheTagsOfTheConversation(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	got := callIn(t, r, defs[0].URL, map[string]any{"text": "Ada prints on 4x6 thermal labels."},
		fakeConversation{
			id: "rcnv_Ada",
			conversationTags: []*conversation.Tag{
				{Name: "user", Value: "Ada"},
				{Name: "channel", Value: "email"},
			},
			tags: []*conversation.Tag{
				{Name: "channel", Value: "email"},
				{Name: "team", Value: "ui"},
			},
		})
	if got.response.IsError {
		t.Fatalf("the write was refused: %s", got.text(t))
	}

	facts := written(t, r)
	if len(facts) != 1 {
		t.Fatalf("%d facts written, want 1", len(facts))
	}
	tags := tagsOf(facts[0])
	slices.Sort(tags)
	want := []string{"channel:email", "team:ui", "user:Ada"}
	if !slices.Equal(tags, want) {
		t.Errorf("the fact carries %v, want %v", tags, want)
	}
}

// A mapping that names its keys copies those from the request and its
// conversation, and leaves the rest.
func TestAWriteToolCopiesTheKeysItNamesFromTheConversation(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindKeysFromRequest,
			Keys: []string{"user"},
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	callIn(t, r, defs[0].URL, map[string]any{"text": "Ada prefers email."},
		fakeConversation{
			id:               "rcnv_Ada",
			conversationTags: []*conversation.Tag{{Name: "user", Value: "Ada"}, {Name: "team", Value: "ui"}},
			tags:             []*conversation.Tag{{Name: "channel", Value: "email"}},
		})

	facts := written(t, r)
	if len(facts) != 1 {
		t.Fatalf("%d facts written, want 1", len(facts))
	}
	tags := tagsOf(facts[0])
	if strings.Join(tags, " ") != "user:Ada" {
		t.Errorf("the fact carries %v, want only the key the mapping names", tags)
	}
}

// A mapping that names its keys copies those and leaves the rest.
func TestAWriteToolCopiesOnlyTheKeysItNames(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindKeysFromRequest,
			Keys: []string{"user"},
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	call(t, r, defs[0].URL, map[string]any{"text": "Ada prefers email."},
		&conversation.Tag{Name: "user", Value: "Ada"},
		&conversation.Tag{Name: "channel", Value: "email"})

	facts := written(t, r)
	if len(facts) != 1 {
		t.Fatalf("%d facts written, want 1", len(facts))
	}
	tags := tagsOf(facts[0])
	if !holds(tags, "user:Ada") {
		t.Errorf("the fact carries %v, want the key the mapping names", tags)
	}
	if holds(tags, "channel:email") {
		t.Errorf("the fact carries %v, which the mapping does not name", tags)
	}
}

// The mappings apply in order, and a later one replaces every tag of a key an
// earlier one applied.
func TestALaterMappingReplacesTheKeyOfAnEarlierOne(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		},
		memory.TagMapping{
			Kind:     memory.TagMappingKindFixed,
			TagKey:   "source",
			TagValue: "the agent",
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	call(t, r, defs[0].URL, map[string]any{"text": "Ada prefers email."},
		&conversation.Tag{Name: "user", Value: "Ada"},
		&conversation.Tag{Name: "source", Value: "the customer"})

	facts := written(t, r)
	if len(facts) != 1 {
		t.Fatalf("%d facts written, want 1", len(facts))
	}
	tags := tagsOf(facts[0])
	if !holds(tags, "source:the agent") {
		t.Errorf("the fact carries %v, want the fixed tag of the later mapping", tags)
	}
	if holds(tags, "source:the customer") {
		t.Errorf("the fact carries %v, want the earlier value of that key replaced", tags)
	}
	if !holds(tags, "user:Ada") {
		t.Errorf("the fact carries %v, want the keys the later mapping left alone", tags)
	}
}

// What is written is found again by a search of the memory, which is the point
// of writing it.
func TestWhatIsWrittenIsFoundAgain(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	call(t, r, defs[0].URL, map[string]any{"text": "Ada prints on 4x6 thermal labels."},
		&conversation.Tag{Name: "user", Value: "Ada"})

	// A query tool over the same memory reads it back.
	reader, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				QueryTools: []memory.QueryTool{{
					ToolName:    "search_memory",
					Description: "Searches what is remembered.",
					RecordTypes: []memory.RecordType{memory.RecordTypeFact},
					Selection:   memory.Selection{Kind: memory.SelectionKindAll},
					TokenBudget: 500,
				}},
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}

	read := toolsOf(t, r, append(profiles, memoryProfilesOf(reader)...), nil)
	var searchURL = read[0].URL
	for _, def := range read {
		if def.Name == "search_memory" {
			searchURL = def.URL
		}
	}
	text := call(t, r, searchURL, map[string]any{"query": "thermal labels"}).text(t)
	if !strings.Contains(text, "4x6 thermal labels") {
		t.Errorf("what was written was not found again:\n%s", text)
	}
	if !strings.Contains(text, "<fact") {
		t.Errorf("what was written came back as something other than a fact:\n%s", text)
	}
}

// A memory whose scopes distill nothing still keeps what it is told to keep.
// The agent asked for the claim to be remembered, and a recall returns it.
func TestAMemoryThatConsolidatesNothingStillKeepsWhatIsWritten(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		}), false)

	defs := toolsOf(t, r, profiles, nil)
	if len(defs) != 1 {
		t.Fatalf("%d tools offered, want the one that writes", len(defs))
	}
	got := call(t, r, defs[0].URL, map[string]any{"text": "Ada prefers email."},
		&conversation.Tag{Name: "user", Value: "Ada"})
	if got.response.IsError {
		t.Fatalf("the write was refused: %s", got.text(t))
	}
	if facts := written(t, r); len(facts) != 1 {
		t.Errorf("%d facts written, want the one the agent asked to remember", len(facts))
	}
}

// A claim that no scope of the store takes is kept under none of them, with the
// tags it was given.
func TestAWriteThatBelongsToNoScopeIsStillKept(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindKeysFromRequest,
			Keys: []string{"user"},
		}), true)

	// The only scope of this memory is sliced on "user", so a request that
	// with no such tag writes a claim that belongs to no slice.
	defs := toolsOf(t, r, profiles, nil)
	got := call(t, r, defs[0].URL, map[string]any{"text": "The LP-400 jams on 4x6 labels."},
		&conversation.Tag{Name: "channel", Value: "email"})
	if got.response.IsError {
		t.Fatalf("a write that belongs to no scope was refused: %s", got.text(t))
	}
	facts := written(t, r)
	if len(facts) != 1 {
		t.Fatalf("%d facts written, want one", len(facts))
	}
	if len(tagsOf(facts[0])) != 0 {
		t.Errorf("the fact carries %v, want the tags the mapping gave it, which are none", tagsOf(facts[0]))
	}
}

// An empty claim is refused before it reaches the memory.
func TestAnEmptyClaimIsRefused(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		}), true)

	defs := toolsOf(t, r, profiles, nil)
	if err := defs[0].MessageType.Validate(nil); err == nil {
		t.Error("a call with no text was accepted")
	}

	got := call(t, r, defs[0].URL, map[string]any{"text": "   "},
		&conversation.Tag{Name: "user", Value: "Ada"})
	if !got.response.IsError {
		t.Errorf("an empty claim was written: %s", got.text(t))
	}
	if len(written(t, r)) != 0 {
		t.Error("an empty claim left a fact behind")
	}
}

// Two profiles that name one tool are one tool to the model, so the name is
// claimed one time.
func TestTwoProfilesNamingOneToolOfferItOnce(t *testing.T) {
	r, profiles := withWriteTool(t, remembers("remember",
		memory.TagMapping{
			Kind: memory.TagMappingKindAllFromRequest,
		}), true)

	second, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				WriteTools: []memory.WriteTool{remembers("remember",
					memory.TagMapping{
						Kind:     memory.TagMappingKindFixed,
						TagKey:   "user",
						TagValue: "somebody else",
					})},
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}

	defs := toolsOf(t, r, append(profiles, memoryProfilesOf(second)...), nil)
	names := make(map[string]int, len(defs))
	for _, def := range defs {
		names[def.Name]++
	}
	if names["remember"] != 1 {
		t.Errorf("the tool is offered %d times, want once", names["remember"])
	}

	// The first profile to name it is the one that answers.
	call(t, r, defs[0].URL, map[string]any{"text": "Ada prefers email."},
		&conversation.Tag{Name: "user", Value: "Ada"})
	facts := written(t, r)
	if len(facts) != 1 || !holds(tagsOf(facts[0]), "user:Ada") {
		t.Errorf("the fact carries %v, want the mapping of the first profile", tagsOf(facts[0]))
	}
}
