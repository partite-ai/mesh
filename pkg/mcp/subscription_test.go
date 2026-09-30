package mcp

import "testing"

// A criterion is satisfied when the tags contain what it asks for. That is set
// containment, which is why a conversation can match several subscriptions.
func TestSubscriptionMatches(t *testing.T) {
	tests := []struct {
		name     string
		criteria []Tag
		tags     []Tag
		want     bool
	}{
		{
			name: "no criteria matches everything",
			tags: []Tag{{Name: "env", Value: "prod"}},
			want: true,
		},
		{
			name:     "no criteria matches an untagged conversation",
			criteria: nil,
			tags:     nil,
			want:     true,
		},
		{
			name:     "a single criterion matches",
			criteria: []Tag{{Name: "env", Value: "dev"}},
			tags:     []Tag{{Name: "env", Value: "dev"}},
			want:     true,
		},
		{
			name:     "every criterion has to match",
			criteria: []Tag{{Name: "env", Value: "dev"}, {Name: "developer", Value: "bob"}},
			tags:     []Tag{{Name: "env", Value: "dev"}},
			want:     false,
		},
		{
			name:     "a tag with several values matches a criterion naming one of them",
			criteria: []Tag{{Name: "env", Value: "dev"}},
			tags:     []Tag{{Name: "env", Value: "dev"}, {Name: "env", Value: "staging"}},
			want:     true,
		},
		{
			name:     "a value mismatch does not match",
			criteria: []Tag{{Name: "env", Value: "dev"}},
			tags:     []Tag{{Name: "env", Value: "prod"}},
			want:     false,
		},
		{
			name:     "criteria are not satisfied by an untagged conversation",
			criteria: []Tag{{Name: "env", Value: "dev"}},
			tags:     nil,
			want:     false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sub := &Subscription{ID: "sub", Name: "sub", Criteria: test.criteria}
			if got := sub.Matches(test.tags); got != test.want {
				t.Fatalf("Matches() = %v, want %v", got, test.want)
			}
		})
	}
}

// Every eligible subscription is returned, not one. Subscriptions do not rank
// against each other: a conversation can be eligible for several, and any of their
// relays may take the message.
func TestMatchingSubscriptionsReturnsEveryMatch(t *testing.T) {
	subs := []*Subscription{
		{ID: "sub-dev", Name: "dev", Criteria: []Tag{{Name: "env", Value: "dev"}}},
		{ID: "sub-prod", Name: "prod", Criteria: []Tag{{Name: "env", Value: "prod"}}},
		{ID: "sub-all", Name: "all"},
	}

	matching := MatchingSubscriptions(subs, []Tag{{Name: "env", Value: "dev"}})
	if len(matching) != 2 || matching[0].ID != "sub-dev" || matching[1].ID != "sub-all" {
		t.Fatalf("expected both the dev and the catch-all subscription, got %v", matching)
	}

	// An overlapping pair is two eligible routes, not a conflict to resolve.
	both := []*Subscription{
		{ID: "sub-dev", Name: "dev", Criteria: []Tag{{Name: "env", Value: "dev"}}},
		{ID: "sub-bob", Name: "bob", Criteria: []Tag{{Name: "developer", Value: "bob"}}},
	}
	matching = MatchingSubscriptions(both, []Tag{
		{Name: "env", Value: "dev"},
		{Name: "developer", Value: "bob"},
	})
	if len(matching) != 2 {
		t.Fatalf("expected a conversation matching both to be eligible for both, got %d", len(matching))
	}
}

func TestUnconstrained(t *testing.T) {
	if !(&Subscription{}).Unconstrained() {
		t.Fatal("a subscription with no criteria should be unconstrained")
	}
	if (&Subscription{Criteria: []Tag{{Name: "env", Value: "dev"}}}).Unconstrained() {
		t.Fatal("a subscription with criteria should not be unconstrained")
	}
}

// A tag has to survive the trip through storage unchanged, because the claim
// compares the rendered form and a collision would route a message to a
// subscription it does not belong to.
func TestTagRoundTrip(t *testing.T) {
	cases := []Tag{
		{Name: "env", Value: "dev"},
		{Name: "env", Value: ""},
		{Name: "", Value: "dev"},
		{Name: "a=b", Value: "c"},
		{Name: "a", Value: "b=c"},
		{Name: `back\slash`, Value: `and\=more`},
		{Name: `trailing\`, Value: "v"},
	}

	seen := make(map[string]Tag, len(cases))
	for _, tag := range cases {
		rendered := tag.String()
		if other, clash := seen[rendered]; clash {
			t.Fatalf("%+v and %+v both render as %q", tag, other, rendered)
		}
		seen[rendered] = tag

		if got := ParseTag(rendered); got != tag {
			t.Errorf("%q parsed back as %+v, want %+v", rendered, got, tag)
		}
	}
}
