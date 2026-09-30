package mcp

import (
	"context"
	"fmt"
	"strings"
)

// Tag is a name and value pair carried by a queued message, taken from the
// conversation that produced it.
//
// Tags are a list of pairs and not a map, because one name may hold several
// values.
type Tag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// String renders a tag as the `name=value` form a queued message stores and the
// claim compares against.
//
// Only the name is escaped, because the split takes the first unescaped `=` and
// everything after it is the value. Without that a tag named `a=b` holding `c`
// and one named `a` holding `b=c` would both render as `a=b=c`, and a message
// would match a subscription it does not belong to.
func (t Tag) String() string {
	return escapeTagName(t.Name) + "=" + t.Value
}

func escapeTagName(name string) string {
	if !strings.ContainsAny(name, `\=`) {
		return name
	}
	var b strings.Builder
	b.Grow(len(name) + 2)
	for _, r := range name {
		if r == '\\' || r == '=' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ParseTag reads back what [Tag.String] wrote.
func ParseTag(s string) Tag {
	var name strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			// The escape covers whatever follows it, including a trailing one.
			if i+1 < len(s) {
				i++
				name.WriteByte(s[i])
			}
		case '=':
			return Tag{Name: name.String(), Value: s[i+1:]}
		default:
			name.WriteByte(s[i])
		}
	}
	// No separator at all: a name with no value, which is what an empty value
	// would have rendered as had the separator survived.
	return Tag{Name: name.String()}
}

// TagStrings renders tags for storage and comparison.
func TagStrings(tags []Tag) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		out = append(out, tag.String())
	}
	return out
}

// TagsFromStrings reads back what [TagStrings] wrote.
func TagsFromStrings(values []string) []Tag {
	out := make([]Tag, 0, len(values))
	for _, value := range values {
		out = append(out, ParseTag(value))
	}
	return out
}

// Subscription is a named set of selection criteria over conversation tags,
// defined in a connection's configuration.
//
// Subscriptions decide which relay serves which conversation. A conversation
// tagged env=dev reaches a development relay; one tagged developer=bob reaches
// Bob's workstation; one tagged region=eu reaches the deployment there.
//
// Matching happens when a relay polls, not when a message is queued, so a
// message is never bound to a subscription. A newly configured subscription
// immediately drains work already waiting, and overlapping subscriptions are
// eligibility rather than ambiguity: the first eligible poller wins.
type Subscription struct {
	ID   string
	Name string

	// Criteria must all be satisfied for a message to be eligible. An empty list
	// matches every message, which is the default for a connection that does no
	// routing.
	Criteria []Tag
}

// Subscriptions do not rank against each other. A conversation may be eligible for
// several, and every one of them can serve it: the relay that polls first takes
// the message. There is no precedence to resolve, which is what makes overlapping
// subscriptions redundancy rather than ambiguity.

// Matches reports whether a message carrying these tags is eligible for this
// subscription.
//
// Every criterion must be present. A criterion matches when the tags hold that
// name with that value, so a criterion of env=dev matches a conversation tagged
// both env=dev and env=staging: the tags contain what was asked for. This is set
// containment, and it is why a conversation can be eligible for more than one
// subscription at once.
func (s *Subscription) Matches(tags []Tag) bool {
	for _, want := range s.Criteria {
		if !containsTag(tags, want) {
			return false
		}
	}
	return true
}

func containsTag(tags []Tag, want Tag) bool {
	for _, t := range tags {
		if t.Name == want.Name && t.Value == want.Value {
			return true
		}
	}
	return false
}

// Unconstrained reports whether this subscription accepts everything on its
// connection. The queue has a cheaper path for that case.
func (s *Subscription) Unconstrained() bool { return len(s.Criteria) == 0 }

func (s *Subscription) String() string {
	if len(s.Criteria) == 0 {
		return fmt.Sprintf("%s (all conversations)", s.Name)
	}
	parts := make([]string, 0, len(s.Criteria))
	for _, c := range s.Criteria {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return fmt.Sprintf("%s (%s)", s.Name, strings.Join(parts, ", "))
}

// SubscriptionStore reads a connection's subscriptions.
type SubscriptionStore interface {
	// GetSubscriptions lists a connection's subscriptions, in the order they
	// should be considered.
	GetSubscriptions(ctx context.Context, connectionID string) ([]*Subscription, error)
}

// ErrNoMatchingSubscription reports that a conversation's tags match none of a
// connection's subscriptions.
//
// This is an error rather than something to wait on, and the distinction is the
// whole reason subscriptions are configured rather than declared by whoever
// attaches. A mistyped tag is a mistake and should say so. A relay that is
// merely offline is the good path: its work waits in the queue and the agent run
// suspends until it comes back.
type ErrNoMatchingSubscription struct {
	ConnectionID string
	Tags         []Tag
}

func (e *ErrNoMatchingSubscription) Error() string {
	if len(e.Tags) == 0 {
		return fmt.Sprintf("connection %s has no subscription matching a conversation with no tags", e.ConnectionID)
	}
	parts := make([]string, 0, len(e.Tags))
	for _, t := range e.Tags {
		parts = append(parts, t.Name+"="+t.Value)
	}
	return fmt.Sprintf("connection %s has no subscription matching a conversation tagged %s",
		e.ConnectionID, strings.Join(parts, ", "))
}

// MatchingSubscriptions returns every subscription a conversation is eligible for.
//
// All of them, not one: there is no precedence between subscriptions. The tool
// list offered for the conversation is the least common denominator across them,
// because any of their relays may take the message and a tool the agent is allowed
// to call has to exist wherever it lands.
func MatchingSubscriptions(subs []*Subscription, tags []Tag) []*Subscription {
	var out []*Subscription
	for _, s := range subs {
		if s.Matches(tags) {
			out = append(out, s)
		}
	}
	return out
}
