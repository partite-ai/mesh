package provider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

func rule(c optional.Optional[model.Complexity], tags []MatchTag, name string) Rule {
	return Rule{
		Complexity:     c,
		MatchTags:      tags,
		ProviderType:   model.ProviderTypeAnthropic,
		ProviderConfig: json.RawMessage(`{"key":"k"}`),
		ProfileConfig:  json.RawMessage(`{"model":"` + name + `"}`),
	}
}

func chosen(t *testing.T, r *Registry, p *fakeProvider, set model.Set, c model.Complexity, tags map[string]string) string {
	t.Helper()
	m := set.ModelFor(context.Background(), c, tags)
	if _, err := m.CountTokens(context.Background(), nil); err != nil {
		t.Fatalf("no model: %v", err)
	}
	return p.lastProfile.Model
}

func TestARuleWithAnErrorFailsTheRequestsThatMatchIt(t *testing.T) {
	r, p := newFake()
	broken := rule(optional.Of(model.ComplexityHigh), nil, "broken")
	broken.Err = errors.New("no such vendor")
	set := NewRuleSetIn(r, []Rule{broken, rule(optional.Uninitialized[model.Complexity](), nil, "fallback")})
	_, err := set.ModelFor(context.Background(), model.ComplexityHigh, nil).CountTokens(context.Background(), nil)
	if err == nil || err.Error() != "no such vendor" {
		t.Fatalf("got %v", err)
	}
	if got := chosen(t, r, p, set, model.ComplexityLow, nil); got != "fallback" {
		t.Fatalf("got %s", got)
	}
}

func TestTheFirstMatchingRuleWins(t *testing.T) {
	r, p := newFake()
	set := NewRuleSetIn(r, []Rule{
		rule(optional.Of(model.ComplexityHigh), nil, "first"),
		rule(optional.Of(model.ComplexityHigh), nil, "second"),
	})
	if got := chosen(t, r, p, set, model.ComplexityHigh, nil); got != "first" {
		t.Fatalf("got %s", got)
	}
}

func TestARuleWithNoComplexityAndNoTagsMatchesEverything(t *testing.T) {
	r, p := newFake()
	set := NewRuleSetIn(r, []Rule{rule(optional.Uninitialized[model.Complexity](), nil, "any")})
	if got := chosen(t, r, p, set, model.ComplexityLow, map[string]string{"x": "y"}); got != "any" {
		t.Fatalf("got %s", got)
	}
}

func TestEveryTagMustMatchIncludingADuplicatedName(t *testing.T) {
	r, p := newFake()
	set := NewRuleSetIn(r, []Rule{
		rule(optional.Uninitialized[model.Complexity](), []MatchTag{{"env", "a"}, {"env", "b"}}, "strict"),
		rule(optional.Uninitialized[model.Complexity](), nil, "fallback"),
	})
	if got := chosen(t, r, p, set, model.ComplexityLow, map[string]string{"env": "a"}); got != "fallback" {
		t.Fatalf("a duplicated tag name with two values can never match; got %s", got)
	}
}

func TestATagRuleNeedsTheTagPresent(t *testing.T) {
	r, p := newFake()
	set := NewRuleSetIn(r, []Rule{
		rule(optional.Uninitialized[model.Complexity](), []MatchTag{{"team", "ml"}}, "team"),
		rule(optional.Uninitialized[model.Complexity](), nil, "fallback"),
	})
	if got := chosen(t, r, p, set, model.ComplexityLow, map[string]string{"team": "ml"}); got != "team" {
		t.Fatalf("got %s", got)
	}
	if got := chosen(t, r, p, set, model.ComplexityLow, nil); got != "fallback" {
		t.Fatalf("got %s", got)
	}
}

func TestNoMatchReturnsAModelThatNamesTheComplexity(t *testing.T) {
	r, _ := newFake()
	set := NewRuleSetIn(r, []Rule{rule(optional.Of(model.ComplexityHigh), nil, "high")})
	m := set.ModelFor(context.Background(), model.ComplexityLow, nil)
	_, err := m.HandleRequest(context.Background(), model.NewRequest())
	if err == nil || !strings.Contains(err.Error(), "no model set rule matches") {
		t.Fatalf("got %v", err)
	}
}

func TestAFailedBuildReturnsAModelThatCarriesTheError(t *testing.T) {
	r, _ := newFake()
	bad := rule(optional.Uninitialized[model.Complexity](), nil, "x")
	bad.ProviderConfig = json.RawMessage(`{"key":""}`)
	set := NewRuleSetIn(r, []Rule{bad})
	m := set.ModelFor(context.Background(), model.ComplexityLow, nil)
	if _, err := m.CountTokens(context.Background(), nil); err == nil {
		t.Fatal("expected an error")
	}
}
