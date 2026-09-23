package agent

import (
	"slices"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
)

func tags(pairs ...string) []*conversation.Tag {
	out := make([]*conversation.Tag, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, &conversation.Tag{Name: pairs[i], Value: pairs[i+1]})
	}
	return out
}

// values reads one name of one variable.
func values(t *testing.T, vars tagVariables, name, tag string) []string {
	t.Helper()
	held, ok := vars.Variable(name)
	if !ok {
		t.Fatalf("Variable(%q) resolved nothing", name)
	}
	return held.(map[string][]string)[tag]
}

// Each name reads the tags of its own side, and tags reads both.
func TestEachNameReadsTheTagsItIsFor(t *testing.T) {
	vars := newTagVariables(
		tags("team", "engineering", "channel", "slack"),
		tags("user", "bob", "team", "ui"))

	for _, c := range []struct {
		name, tag string
		want      []string
	}{
		{VarRequestTags, "user", []string{"bob"}},
		{VarRequestTags, "team", []string{"ui"}},
		{VarRequestTags, "channel", nil},
		{VarConversationTags, "team", []string{"engineering"}},
		{VarConversationTags, "channel", []string{"slack"}},
		{VarConversationTags, "user", nil},
		{VarTags, "user", []string{"bob"}},
		{VarTags, "channel", []string{"slack"}},
		// A name that both sides hold reads both values, the conversation
		// first.
		{VarTags, "team", []string{"engineering", "ui"}},
	} {
		if got := values(t, vars, c.name, c.tag); !slices.Equal(got, c.want) {
			t.Errorf("%s[%q] = %v, want %v", c.name, c.tag, got, c.want)
		}
	}
}

// A pair that a conversation and a request both carry is read one time.
func TestATagOnBothSidesIsReadOneTime(t *testing.T) {
	vars := newTagVariables(tags("team", "ui"), tags("team", "ui"))
	if got := values(t, vars, VarTags, "team"); !slices.Equal(got, []string{"ui"}) {
		t.Errorf("tags[\"team\"] = %v, want the one pair both sides carry", got)
	}
}

// A name no tag holds reads as an empty list, so an expression over a tag that
// is absent is false rather than an error. A name that is not a variable of an
// agent resolves nothing.
func TestAnAbsentTagReadsEmptyAndAnUnknownNameResolvesNothing(t *testing.T) {
	vars := newTagVariables(nil, tags("user", "bob"))
	for _, name := range []string{VarTags, VarRequestTags, VarConversationTags} {
		held, ok := vars.Variable(name)
		if !ok {
			t.Fatalf("Variable(%q) resolved nothing", name)
		}
		if got := held.(map[string][]string)["team"]; len(got) != 0 {
			t.Errorf("%s[\"team\"] = %v, want nothing", name, got)
		}
	}
	if _, ok := vars.Variable("something_else"); ok {
		t.Error("a name that is not a variable of an agent resolved to a value")
	}
}

// A tag that is nil is passed over rather than read as a pair of empty strings.
func TestANilTagIsPassedOver(t *testing.T) {
	vars := newTagVariables([]*conversation.Tag{nil}, append(tags("user", "bob"), nil))
	if got := values(t, vars, VarTags, ""); len(got) != 0 {
		t.Errorf("tags[\"\"] = %v, want nothing", got)
	}
	if got := values(t, vars, VarTags, "user"); !slices.Equal(got, []string{"bob"}) {
		t.Errorf("tags[\"user\"] = %v, want the tag beside the nil one", got)
	}
}
