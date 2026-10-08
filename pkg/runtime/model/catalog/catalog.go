// Package catalog holds what mesh knows about a provider's models beyond
// what the provider APIs report: which models a listing hides, which parameters a
// model rejects or needs, the range of each numeric parameter, and the
// reasoning efforts and thinking settings a model accepts. The package
// defines the rows and the lookup and has no rows. A binary that has rows gives them to
// provider.Registry.UseCatalog. With no rows, the registry changes nothing.
package catalog

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// Role is what one model is for.
type Role string

const (
	RoleChat      Role = "chat"      // a model a ModelProfile can run
	RoleEmbedding Role = "embedding" // a model an EmbeddingProfile can run
	RoleOther     Role = "other"     // speech, image, video, live, transcription; hidden
)

// Bounds is the range a picker offers for one numeric parameter.
type Bounds struct {
	Min, Max, Step float64
}

// Entry is one row. The zero value of a field means "this row says
// nothing about it", so rows merge field by field.
type Entry struct {
	Provider model.ProviderType
	// ID is the model id, or the id prefix when Prefix is true. An empty
	// ID with Prefix true is the provider default row.
	ID     string
	Prefix bool

	Role Role

	// DropsParameters are parameters the provider accepts and this model
	// rejects. The merge removes them from the supported list.
	DropsParameters []model.Parameter
	// RequiredParameters are parameters a profile on this model must set.
	RequiredParameters []model.Parameter
	// Bounds are the ranges a picker offers. A bound is a limit, never a
	// prefill; no row suggests a value for a parameter.
	Bounds map[model.Parameter]Bounds
	// ReasoningEfforts are the values reasoningEffort accepts. Nil says
	// nothing; an empty non-nil slice says none.
	ReasoningEfforts []model.ReasoningEffort
	// ThinkingTypes are the values thinkingType accepts. Nil says nothing;
	// an empty non-nil slice says none.
	ThinkingTypes []model.ThinkingType
	// ThinkingDisplays are the values thinkingDisplay accepts. Nil says
	// nothing; an empty non-nil slice says none.
	ThinkingDisplays []model.ThinkingDisplay

	Flagship bool

	// Dimensions is the vector size an embedding model produces when the
	// request names none.
	Dimensions int
}

// Table is a set of rows. The zero Table has no rows, and Lookup on it
// returns the zero Entry.
type Table struct {
	Generated []Entry
	Overrides []Entry
}

// Lookup merges every row that matches the id into one Entry, least
// specific first: the provider default row, prefix rows from shortest to
// longest, then the exact row. Within one specificity the override row
// is applied after the generated row, and a later row in the same list
// after an earlier one. A later row sets a field only when its own value
// is not the zero value. A slice replaces the earlier slice. Bounds merge
// per parameter: a later row's bound replaces the earlier bound of that
// parameter only. The result's Provider, ID, and Prefix are zero.
func (t Table) Lookup(p model.ProviderType, id string) Entry {
	var matches []match
	for _, row := range t.Generated {
		if row.matches(p, id) {
			matches = append(matches, match{row: row})
		}
	}
	for _, row := range t.Overrides {
		if row.matches(p, id) {
			matches = append(matches, match{row: row, override: true})
		}
	}
	slices.SortStableFunc(matches, compareSpecificity)
	var out Entry
	for _, m := range matches {
		out.apply(m.row)
	}
	return out
}

func (e Entry) matches(p model.ProviderType, id string) bool {
	if e.Provider != p {
		return false
	}
	if e.Prefix {
		return strings.HasPrefix(id, e.ID)
	}
	return e.ID == id
}

// A match is one row that matches the id, and the list it came from.
type match struct {
	row      Entry
	override bool
}

// compareSpecificity puts the least specific match first: a prefix row
// before an exact row, a shorter prefix before a longer one, and a
// generated row before an override row of the same specificity.
func compareSpecificity(a, b match) int {
	return cmp.Or(
		cmp.Compare(rank(!a.row.Prefix), rank(!b.row.Prefix)),
		cmp.Compare(len(a.row.ID), len(b.row.ID)),
		cmp.Compare(rank(a.override), rank(b.override)),
	)
}

func rank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// apply sets each field that row says something about. apply copies what
// it keeps, so a caller that changes the result does not change the table.
func (e *Entry) apply(row Entry) {
	if row.Role != "" {
		e.Role = row.Role
	}
	if row.DropsParameters != nil {
		e.DropsParameters = slices.Clone(row.DropsParameters)
	}
	if row.RequiredParameters != nil {
		e.RequiredParameters = slices.Clone(row.RequiredParameters)
	}
	if row.Bounds != nil {
		if e.Bounds == nil {
			e.Bounds = make(map[model.Parameter]Bounds, len(row.Bounds))
		}
		maps.Copy(e.Bounds, row.Bounds)
	}
	if row.ReasoningEfforts != nil {
		e.ReasoningEfforts = slices.Clone(row.ReasoningEfforts)
	}
	if row.ThinkingTypes != nil {
		e.ThinkingTypes = slices.Clone(row.ThinkingTypes)
	}
	if row.ThinkingDisplays != nil {
		e.ThinkingDisplays = slices.Clone(row.ThinkingDisplays)
	}
	if row.Flagship {
		e.Flagship = true
	}
	if row.Dimensions != 0 {
		e.Dimensions = row.Dimensions
	}
}
