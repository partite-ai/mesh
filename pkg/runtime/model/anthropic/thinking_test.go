package anthropic

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

func TestModelRules(t *testing.T) {
	for _, c := range []struct {
		model                                      string
		thinkingOff, progressUpdates, betweenTools bool
	}{
		{"claude-fable-5-1", false, true, false},
		{"claude-opus-5-5", false, true, false},
		{"claude-sonnet-5-5", false, true, true},
		{"claude-opus-5", true, false, false},
		{"claude-sonnet-5", true, false, false},
		{"claude-mythos-5", false, false, false},
		{"claude-opus-4-8", true, false, false},
		{"claude-opus-4-5-20251101", true, false, false},
		{"claude-sonnet-4-6", true, false, false},
		{"claude-sonnet-4-5-20250929", true, false, false},
		{"claude-opus-4-20250514", true, false, false},
		{"claude-haiku-4-5", true, false, false},
		{"claude-3-7-sonnet-latest", true, false, false},
		{"claude-opus-6", false, true, false},
		{"claude-haiku-5-5", true, false, false},
		{"claude-mythos-preview", false, false, false},
		{"claude-mythos-5-1", false, true, false},
	} {
		if got := takesThinkingOff(c.model); got != c.thinkingOff {
			t.Errorf("takesThinkingOff(%q) = %v", c.model, got)
		}
		if got := writesProgressUpdates(c.model); got != c.progressUpdates {
			t.Errorf("writesProgressUpdates(%q) = %v", c.model, got)
		}
		if got := takesBetweenTools(c.model); got != c.betweenTools {
			t.Errorf("takesBetweenTools(%q) = %v", c.model, got)
		}
	}
}

func profile(modelID string, edit func(*model.ProfileConfig)) *model.ProfileConfig {
	p := &model.ProfileConfig{Model: modelID, MaxTokens: optional.Of(1000)}
	if edit != nil {
		edit(p)
	}
	return p
}

func TestValidateThinking(t *testing.T) {
	for _, c := range []struct {
		name    string
		profile *model.ProfileConfig
		wantErr string
	}{
		{"nothing set", profile("claude-opus-5-5", nil), ""},
		{"adaptive with updates", profile("claude-opus-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeAdaptive)
			p.ThinkingDisplay = optional.Of(thinkingDisplayUpdates)
		}), ""},
		{"budget alone", profile("claude-haiku-4-5", func(p *model.ProfileConfig) {
			p.ThinkingBudgetTokens = optional.Of(2048)
		}), ""},
		{"unknown type", profile("claude-opus-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(model.ThinkingType("deep"))
		}), "thinkingType"},
		{"enabled without budget", profile("claude-haiku-4-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeEnabled)
		}), "needs thinkingBudgetTokens"},
		{"budget with adaptive", profile("claude-opus-4-6", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeAdaptive)
			p.ThinkingBudgetTokens = optional.Of(2048)
		}), "needs thinkingType enabled"},
		{"disabled on a model that always thinks", profile("claude-opus-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeDisabled)
		}), "always thinks"},
		{"disabled on Opus 5 at max", profile("claude-opus-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeDisabled)
			p.ReasoningEffort = optional.Of(model.ReasoningEffort("max"))
		}), "high or below"},
		{"between_tools on Sonnet 5.5", profile("claude-sonnet-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeBetweenTools)
		}), ""},
		{"between_tools elsewhere", profile("claude-opus-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeBetweenTools)
		}), "between_tools"},
		{"between_tools at xhigh", profile("claude-sonnet-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeBetweenTools)
			p.ReasoningEffort = optional.Of(model.ReasoningEffort("xhigh"))
		}), "high or below"},
		{"display with between_tools", profile("claude-sonnet-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeBetweenTools)
			p.ThinkingDisplay = optional.Of(thinkingDisplaySummarized)
		}), "does not apply"},
		{"updates on a model without progress updates", profile("claude-opus-5", func(p *model.ProfileConfig) {
			p.ThinkingDisplay = optional.Of(thinkingDisplayUpdates)
		}), "no progress updates"},
		{"disabled on Haiku 5.5 at high", profile("claude-haiku-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeDisabled)
			p.ReasoningEffort = optional.Of(model.ReasoningEffort("high"))
		}), ""},
		{"disabled on Haiku 5.5 at xhigh", profile("claude-haiku-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeDisabled)
			p.ReasoningEffort = optional.Of(model.ReasoningEffort("xhigh"))
		}), "high or below"},
		{"between_tools on Haiku 5.5", profile("claude-haiku-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeBetweenTools)
		}), "does not accept thinkingType between_tools"},
		{"updates on Haiku 5.5", profile("claude-haiku-5-5", func(p *model.ProfileConfig) {
			p.ThinkingDisplay = optional.Of(thinkingDisplayUpdates)
		}), "no progress updates"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := anthropicProvider{}.ValidateProfile(c.profile)
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, c.wantErr)
			}
		})
	}
}

func TestThinkingParam(t *testing.T) {
	for _, c := range []struct {
		name        string
		profile     *model.ProfileConfig
		wantJSON    string
		wantUpdates bool
	}{
		{"nothing set", profile("claude-opus-5-5", nil), "", false},
		{"display alone is adaptive", profile("claude-opus-5-5", func(p *model.ProfileConfig) {
			p.ThinkingDisplay = optional.Of(thinkingDisplaySummarized)
		}), `{"display":"summarized","type":"adaptive"}`, false},
		{"updates needs the beta", profile("claude-opus-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeAdaptive)
			p.ThinkingDisplay = optional.Of(thinkingDisplayUpdates)
		}), `{"display":"updates","type":"adaptive"}`, true},
		{"budget is enabled", profile("claude-haiku-4-5", func(p *model.ProfileConfig) {
			p.ThinkingBudgetTokens = optional.Of(2048)
		}), `{"budget_tokens":2048,"type":"enabled"}`, false},
		{"disabled", profile("claude-opus-4-8", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeDisabled)
		}), `{"type":"disabled"}`, false},
		{"between_tools", profile("claude-sonnet-5-5", func(p *model.ProfileConfig) {
			p.ThinkingType = optional.Of(thinkingTypeBetweenTools)
		}), `{"type":"between_tools"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			thinking, updates := thinkingParam(c.profile)
			raw, err := json.Marshal(thinking)
			if err != nil {
				t.Fatal(err)
			}
			got := string(raw)
			if c.wantJSON == "" {
				if got != "{}" && got != "null" {
					t.Errorf("thinking = %s, want none", got)
				}
			} else if got != c.wantJSON {
				t.Errorf("thinking = %s, want %s", got, c.wantJSON)
			}
			if updates != c.wantUpdates {
				t.Errorf("needs the updates beta = %v, want %v", updates, c.wantUpdates)
			}
		})
	}
}
