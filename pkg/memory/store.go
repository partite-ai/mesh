package memory

import "github.com/partite-ai/mnemonic"

// A StoreID names one memory store. It is the identity the application gave
// that store, and it is also the partition the engine keeps its records in.
type StoreID string

// A ScopeID names one scope of a store. Facts and observations are tagged with
// it, so it never changes for a scope that already produced records.
type ScopeID string

// An InteractionProfileID names one memory interaction profile.
type InteractionProfileID string

// A Store is one memory store, as the engine reads it.
type Store struct {
	ID   StoreID
	Name string

	// IngestConversations says the turns of a conversation are written into
	// this store, and IndexConversationMessages says those turns are indexed
	// and embedded as well as kept.
	IngestConversations       bool
	IndexConversationMessages bool

	// EmbeddingProfileID names the embedder. A store without one is not
	// embedded, and a recall over it searches words only.
	EmbeddingProfileID string

	// UserNameTagKey is the tag whose value names whoever is not the agent. A
	// store without one leaves those speakers unnamed.
	UserNameTagKey string

	// ExtractIntervalSeconds and ConsolidateIntervalSeconds are how often each
	// layer of this store is planned. Zero takes the default.
	ExtractIntervalSeconds     int
	ConsolidateIntervalSeconds int
}

// A ScopeKind is how a scope divides the memory it produces.
type ScopeKind int

const (
	// ScopeKindSliced makes one pass for each value of the tag it matches, so
	// a store keeps a memory of each of them apart.
	ScopeKindSliced ScopeKind = iota + 1

	// ScopeKindUnsliced makes one pass over everything it matches.
	ScopeKindUnsliced
)

// A Scope is one scope of a store, as the engine reads it.
type Scope struct {
	ID      ScopeID
	StoreID StoreID

	Kind ScopeKind

	// Key is the tag key that every record of this scope takes. Value is what
	// an unsliced scope writes with it, and Match is the tag key that selects
	// the documents a scope reads.
	Key   string
	Value string
	Match string

	ExtractionEnabled        bool
	ExtractionPrompt         string
	ExtractionModelProfileID string

	ConsolidationEnabled        bool
	ConsolidationPrompt         string
	ConsolidationModelProfileID string
}

// An InteractionProfile is what one agent reads from memory and writes to it.
type InteractionProfile struct {
	ID   InteractionProfileID
	Name string

	// ConversationHistory is what this profile asks for of the conversation,
	// and it is nil where it asks for none.
	ConversationHistory *ConversationHistoryInjection

	ContextInjections []ContextInjection
	QueryTools        []QueryTool
	WriteTools        []WriteTool

	// AllowExpansion lets the agent read further around a record it was given.
	AllowExpansion bool
}

// Scopes are one store's scopes, split by the layer that uses them.
//
// The engine does not store scopes; they are passed in on every call. So the
// memory configuration lives only in the configuration database, and there is
// nothing to keep in sync.
//
// A scope with a layer turned off is left out of that layer's list, which is
// how the engine knows not to run it.
type Scopes struct {
	// Extract are the scopes whose facts are extracted from content, and
	// Consolidate the ones whose facts are folded into observations.
	Extract     []mnemonic.Scope
	Consolidate []mnemonic.Scope
}

// All is every scope of the store, whichever layers it runs. Writing a fact
// uses this, because a written fact does not belong to a layer.
func (s Scopes) All() []mnemonic.Scope {
	out := make([]mnemonic.Scope, 0, len(s.Extract)+len(s.Consolidate))
	seen := make(map[mnemonic.ScopeID]bool, len(s.Extract)+len(s.Consolidate))
	for _, one := range [][]mnemonic.Scope{s.Extract, s.Consolidate} {
		for _, scope := range one {
			if !seen[scope.ID] {
				seen[scope.ID] = true
				out = append(out, scope)
			}
		}
	}
	return out
}

// ForWork returns the scopes that one kind of work runs with.
func (s Scopes) ForWork(kind mnemonic.WorkType) []mnemonic.Scope {
	if kind == mnemonic.WorkTypeConsolidate {
		return s.Consolidate
	}
	return s.Extract
}

// mnemonicScope turns a configured scope into what the engine reads.
//
// The ID comes from the configuration database and never changes for a given
// scope, because the facts and observations it produced are tagged with it.
func mnemonicScope(scope *Scope) mnemonic.Scope {
	out := mnemonic.Scope{
		ID:                        mnemonic.ScopeID(scope.ID),
		Kind:                      mnemonicScopeKind(scope.Kind),
		Key:                       scope.Key,
		Match:                     scope.Match,
		ExtractionInstructions:    scope.ExtractionPrompt,
		ConsolidationInstructions: scope.ConsolidationPrompt,
	}
	// A sliced scope takes each pass's value from the document, so it does not
	// have one of its own.
	if scope.Kind == ScopeKindUnsliced {
		out.Value = scope.Value
	}
	if scope.ExtractionModelProfileID != "" {
		out.ExtractionModel = scope.ExtractionModelProfileID
	}
	if scope.ConsolidationModelProfileID != "" {
		out.ConsolidationModel = scope.ConsolidationModelProfileID
	}
	return out
}

// mnemonicScopeKind turns the kind of a configured scope into the one the engine
// reads.
func mnemonicScopeKind(kind ScopeKind) mnemonic.ScopeKind {
	if kind == ScopeKindUnsliced {
		return mnemonic.ScopeUnsliced
	}
	return mnemonic.ScopeSliced
}

// queryTool is the query tool of this profile that a call names.
func (profile *InteractionProfile) queryTool(name string) (QueryTool, bool) {
	if profile == nil {
		return QueryTool{}, false
	}
	for _, tool := range profile.QueryTools {
		if tool.ToolName == name {
			return tool, true
		}
	}
	return QueryTool{}, false
}

// writeTool is the write tool of this profile that a call names. Tool names
// are unique within a profile, so a name is either a query tool or a write
// tool.
func (profile *InteractionProfile) writeTool(name string) (WriteTool, bool) {
	if profile == nil {
		return WriteTool{}, false
	}
	for _, tool := range profile.WriteTools {
		if tool.ToolName == name {
			return tool, true
		}
	}
	return WriteTool{}, false
}
