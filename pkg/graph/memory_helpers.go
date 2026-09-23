package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mnemonic"
	"github.com/partite-ai/mnemonic/page"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/runtime/model/google"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
)

// memoryRecordID renders the identity of a memory record. The engine assigns
// them as numbers, and the API uses strings, the same way it names
// every other identity.
func memoryRecordID[T ~int64](id T) string {
	return strconv.FormatInt(int64(id), 10)
}

// memoryRecordIDOf reads the identity of a memory record from what a caller
// gave.
func memoryRecordIDOf[T ~int64](id string) (T, error) {
	held, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a memory record ID", id)
	}
	return T(held), nil
}

// optionalMemoryRecordID renders an identity that a record may not hold.
func optionalMemoryRecordID[T ~int64](id T) *string {
	if id == 0 {
		return nil
	}
	held := memoryRecordID(id)
	return &held
}

// optionalScopeID is the scope a record belongs to, and nothing for a record
// that belongs to none. A scope identity is text the application chose, so it
// goes out as it stands.
func optionalScopeID(id mnemonic.ScopeID) *string {
	if id == "" {
		return nil
	}
	held := string(id)
	return &held
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func memoryTags(tags []mnemonic.Tag) []*model.MemoryTag {
	out := make([]*model.MemoryTag, len(tags))
	for i, tag := range tags {
		out[i] = &model.MemoryTag{Key: tag.Key, Value: tag.Value}
	}
	return out
}

func memoryTagOf(in *model.MemoryTagInput) optional.Optional[mnemonic.Tag] {
	if in == nil {
		return optional.Uninitialized[mnemonic.Tag]()
	}
	return optional.Of(mnemonic.Tag{Key: in.Key, Value: in.Value})
}

// documentPreviewChars is how much of a document a list reads to show what it
// says. It is a constant rather than a field argument, so every document of a
// page is cut to the same length.
const documentPreviewChars = 200

func memoryDocumentOf(store configuration.MemoryStoreID, d mnemonic.Document) *model.MemoryDocument {
	out := &model.MemoryDocument{
		ID:               memoryRecordID(d.ID),
		MemoryStoreID:    store,
		ExternalID:       optionalString(d.ExternalID),
		MediaType:        optionalString(d.MediaType),
		Time:             d.Time,
		IngestedAt:       d.IngestedAt,
		ConversationID:   optionalString(string(d.Conversation)),
		Sequence:         int(d.Sequence),
		Tags:             memoryTags(d.Tags),
		Preview:          d.Preview,
		PreviewTruncated: d.PreviewTruncated,
	}
	if d.Speaker != nil {
		out.Speaker = &model.MemorySpeaker{Name: d.Speaker.Name, Role: string(d.Speaker.Role)}
	}
	return out
}

// readMemoryDocument reads one document of a store, and returns nothing for a
// document the store no longer holds.
//
// A document read on its own has no preview, because only a list of documents
// reads one, so this reads the first chunk to make it. It is one document at a
// time, where a list is a page.
func readMemoryDocument(
	ctx context.Context,
	engine *mnemonic.Engine,
	partition mnemonic.Partition,
	store configuration.MemoryStoreID,
	id mnemonic.DocumentID,
) (*model.MemoryDocument, error) {
	document, err := engine.Document(ctx, partition, id)
	if errors.Is(err, mnemonic.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	document.Preview, document.PreviewTruncated, err = documentPreview(ctx, engine, partition, id)
	if err != nil {
		return nil, err
	}
	return memoryDocumentOf(store, document), nil
}

// documentPreview is the start of the text of one document, and whether the
// document has more text than that. It answers what a list answers in SQL: the
// first chunk cut to the preview length, and more text where that chunk is
// longer or another chunk follows it.
func documentPreview(
	ctx context.Context,
	engine *mnemonic.Engine,
	partition mnemonic.Partition,
	id mnemonic.DocumentID,
) (string, bool, error) {
	first, err := engine.DocumentChunks(ctx, partition, id, mnemonic.ChunkSearch{Limit: 1})
	if err != nil {
		return "", false, err
	}
	if len(first.Records) == 0 {
		return "", false, nil
	}
	text := []rune(first.Records[0].Text)
	if len(text) > documentPreviewChars {
		return string(text[:documentPreviewChars]), true, nil
	}
	return string(text), !first.Last, nil
}

func memoryChunkOf(store configuration.MemoryStoreID, c mnemonic.Chunk) *model.MemoryChunk {
	return &model.MemoryChunk{
		ID:            memoryRecordID(c.ID),
		MemoryStoreID: store,
		DocumentID:    memoryRecordID(c.Document),
		Index:         c.Index,
		Text:          c.Text,
		Sequence:      int(c.Sequence),
		Time:          c.Time,
		Tags:          memoryTags(c.Tags),
	}
}

func memoryFactOf(store configuration.MemoryStoreID, f mnemonic.Fact) *model.MemoryFact {
	entities := make([]string, len(f.Entities))
	for i, id := range f.Entities {
		entities[i] = memoryRecordID(id)
	}
	return &model.MemoryFact{
		ID:            memoryRecordID(f.ID),
		MemoryStoreID: store,
		Text:          f.Text,
		Class:         memoryClassOf(f.Class),
		Origin:        memoryOriginOf(f.Origin),
		State:         memoryFactStateOf(f.State),
		MergedIntoID:  optionalMemoryRecordID(f.MergedInto),
		MergedReason:  optionalString(f.MergedReason),
		ObservedAt:    f.ObservedAt,
		PeriodStart:   optionalTime(f.Period.Start),
		PeriodEnd:     optionalTime(f.Period.End),
		ChunkID:       optionalMemoryRecordID(f.Chunk),
		ScopeID:       optionalScopeID(f.Scope),
		Tags:          memoryTags(f.Tags),
		EntityIDs:     entities,
	}
}

func memoryObservationOf(store configuration.MemoryStoreID, o mnemonic.Observation) *model.MemoryObservation {
	facts := make([]string, len(o.Facts))
	for i, id := range o.Facts {
		facts[i] = memoryRecordID(id)
	}
	out := &model.MemoryObservation{
		ID:            memoryRecordID(o.ID),
		MemoryStoreID: store,
		Text:          o.Text,
		Topic:         o.Topic,
		Class:         memoryClassOf(o.Class),
		ScopeID:       optionalScopeID(o.Scope),
		FactIDs:       facts,
		PeriodStart:   optionalTime(o.Period.Start),
		PeriodEnd:     optionalTime(o.Period.End),
		UpdatedAt:     o.UpdatedAt,
		SaidAt:        optionalTime(o.SaidAt),
	}
	if o.ScopeTag.Key != "" {
		out.ScopeTag = &model.MemoryTag{Key: o.ScopeTag.Key, Value: o.ScopeTag.Value}
	}
	return out
}

func memoryClassOf(c mnemonic.Class) model.MemoryClass {
	if c == mnemonic.ClassExperience {
		return model.MemoryClassExperience
	}
	return model.MemoryClassWorld
}

func memoryOriginOf(o mnemonic.Origin) model.MemoryOrigin {
	if o == mnemonic.OriginStated {
		return model.MemoryOriginStated
	}
	return model.MemoryOriginInferred
}

func memoryFactStateOf(s mnemonic.FactState) model.MemoryFactState {
	if s == mnemonic.FactMerged {
		return model.MemoryFactStateMerged
	}
	return model.MemoryFactStateActive
}

func storeClassOf(c *model.MemoryClass) optional.Optional[mnemonic.Class] {
	if c == nil {
		return optional.Uninitialized[mnemonic.Class]()
	}
	if *c == model.MemoryClassExperience {
		return optional.Of(mnemonic.ClassExperience)
	}
	return optional.Of(mnemonic.ClassWorld)
}

func storeOriginOf(o *model.MemoryOrigin) optional.Optional[mnemonic.Origin] {
	if o == nil {
		return optional.Uninitialized[mnemonic.Origin]()
	}
	if *o == model.MemoryOriginStated {
		return optional.Of(mnemonic.OriginStated)
	}
	return optional.Of(mnemonic.OriginInferred)
}

func storeFactStateOf(s *model.MemoryFactState) optional.Optional[mnemonic.FactState] {
	if s == nil {
		return optional.Uninitialized[mnemonic.FactState]()
	}
	if *s == model.MemoryFactStateMerged {
		return optional.Of(mnemonic.FactMerged)
	}
	return optional.Of(mnemonic.FactActive)
}

// memoryOrder turns the direction a caller asked for into the one the memory
// engine takes.
func memoryOrder(order model.Order) page.Order {
	if order == model.OrderDesc {
		return page.Descending
	}
	return page.Ascending
}

// memoryPage is what the connection builder below takes, so that every list of
// memory records reads its page the same way.
type memoryPage[T any] struct {
	// count returns how many records the search matches over every page. It is
	// called only where the caller asked for a total.
	count func(ctx context.Context) (int, error)

	// list returns one page, from the cursor and the limit given.
	list func(ctx context.Context, cursor string, limit int) (page.Set[T], error)
}

// memoryConnection reads one page of memory records and builds the connection
// that answers a list.
//
// The memory engine says where a page ends and whether another follows, and
// it does not page backwards, so the connection never reports a previous page. A
// caller that asked for neither the edges nor the page information reads only
// the total.
func memoryConnection[T any, E any](
	ctx context.Context,
	p memoryPage[T],
	first int,
	after *string,
	edge func(record T, cursor string) E,
) (int, *model.PageInfo, []E, error) {
	fields := graphql.CollectAllFields(ctx)

	var total int
	if slices.Contains(fields, "totalCount") {
		held, err := p.count(ctx)
		if err != nil {
			return 0, nil, nil, err
		}
		total = held
	}
	if !slices.Contains(fields, "edges") && !slices.Contains(fields, "pageInfo") {
		return total, nil, nil, nil
	}

	var cursor string
	if after != nil {
		cursor = *after
	}
	set, err := p.list(ctx, cursor, first)
	if err != nil {
		return 0, nil, nil, err
	}

	edges := make([]E, len(set.Records))
	for i, record := range set.Records {
		// The engine returns one cursor for a page rather than one for each
		// record, and it is the place that page ended at.
		edges[i] = edge(record, set.Cursor)
	}

	info := &model.PageInfo{HasNextPage: !set.Last}
	if set.Cursor != "" {
		end := set.Cursor
		info.EndCursor = &end
	}
	if after != nil && *after != "" {
		start := *after
		info.StartCursor = &start
	}
	return total, info, edges, nil
}

// embeddingProfileConfigOf reads the configuration of an embedding profile into
// what the API returns, which differs for each provider type.
func embeddingProfileConfigOf(providerType configuration.ModelProviderType, raw json.RawMessage) (model.EmbeddingProfileConfig, error) {
	switch providerType {
	case configuration.ModelProviderTypeOpenAI:
		var conf openai.EmbeddingProfileConfig
		if err := json.Unmarshal(raw, &conf); err != nil {
			return nil, fmt.Errorf("failed to unmarshal openai embedding profile config: %w", err)
		}
		return &model.EmbeddingProfileConfigOpenAi{
			Model:          conf.Model,
			Dimensions:     conf.Dimensions,
			SendDimensions: conf.SendDimensions,
		}, nil
	case configuration.ModelProviderTypeGoogleGenAI:
		var conf google.EmbeddingProfileConfig
		if err := json.Unmarshal(raw, &conf); err != nil {
			return nil, fmt.Errorf("failed to unmarshal google embedding profile config: %w", err)
		}
		return &model.EmbeddingProfileConfigGoogle{
			Model:          conf.Model,
			Dimensions:     conf.Dimensions,
			SendDimensions: conf.SendDimensions,
			TaskType:       optionalString(conf.TaskType),
		}, nil
	default:
		return nil, fmt.Errorf("model provider type %v serves no embedding model", providerType)
	}
}

// embeddingProfileInput is what a create or an update of an embedding profile
// gives: the configuration document to write, and the size of the vectors it
// produces.
type embeddingProfileInput struct {
	config     json.RawMessage
	dimensions int
}

// readEmbeddingProfileConfig reads the single configuration in an input. The
// input must give exactly one, matching the type of its provider.
func readEmbeddingProfileConfig(
	providerType configuration.ModelProviderType,
	openAI graphql.Omittable[*model.EmbeddingProfileConfigInputOpenAi],
	googleAI graphql.Omittable[*model.EmbeddingProfileConfigInputGoogle],
) (embeddingProfileInput, error) {
	var out embeddingProfileInput
	held := 0
	if openAI.IsSet() && openAI.Value() != nil {
		held++
	}
	if googleAI.IsSet() && googleAI.Value() != nil {
		held++
	}
	if held != 1 {
		return out, fmt.Errorf("an embedding profile takes one configuration, and this one names %d", held)
	}

	switch providerType {
	case configuration.ModelProviderTypeOpenAI:
		in := openAI.Value()
		if in == nil {
			return out, fmt.Errorf("an embedding profile of an OpenAI provider needs configurationOpenAI")
		}
		if in.Dimensions <= 0 {
			return out, fmt.Errorf("an embedding profile of %d dimensions, want a positive number", in.Dimensions)
		}
		conf := openai.EmbeddingProfileConfig{
			Model:          in.Model,
			Dimensions:     in.Dimensions,
			SendDimensions: boolOf(in.SendDimensions),
		}
		encoded, err := json.Marshal(conf)
		if err != nil {
			return out, err
		}
		return embeddingProfileInput{config: encoded, dimensions: in.Dimensions}, nil
	case configuration.ModelProviderTypeGoogleGenAI:
		in := googleAI.Value()
		if in == nil {
			return out, fmt.Errorf("an embedding profile of a Google provider needs configurationGoogle")
		}
		if in.Dimensions <= 0 {
			return out, fmt.Errorf("an embedding profile of %d dimensions, want a positive number", in.Dimensions)
		}
		conf := google.EmbeddingProfileConfig{
			Model:          in.Model,
			Dimensions:     in.Dimensions,
			SendDimensions: boolOf(in.SendDimensions),
			TaskType:       stringOf(googleAI.Value().TaskType),
		}
		encoded, err := json.Marshal(conf)
		if err != nil {
			return out, err
		}
		return embeddingProfileInput{config: encoded, dimensions: in.Dimensions}, nil
	default:
		return out, fmt.Errorf("model provider type %v serves no embedding model", providerType)
	}
}

func boolOf(v graphql.Omittable[*bool]) bool {
	if !v.IsSet() || v.Value() == nil {
		return false
	}
	return *v.Value()
}

func stringOf(v graphql.Omittable[*string]) string {
	if !v.IsSet() || v.Value() == nil {
		return ""
	}
	return *v.Value()
}

// memoryScopeKindOf turns the kind a caller asked for into the one the
// configuration holds.
func memoryScopeKindOf(kind model.MemoryScopeKind) configuration.MemoryStoreScopeKind {
	if kind == model.MemoryScopeKindUnsliced {
		return configuration.MemoryStoreScopeKindUnsliced
	}
	return configuration.MemoryStoreScopeKindSliced
}

// checkMemoryScopeInput checks what a caller gave to create a scope.
//
// These are the memory engine's own rules, checked here so the caller can fix
// the input: every scope needs a key for its records, a sliced scope needs the
// key it slices by, and an unsliced scope needs the value it applies.
func checkMemoryScopeInput(in *model.NewMemoryStoreScope) error {
	if in.Key == "" {
		return fmt.Errorf("a memory scope with no key")
	}
	switch memoryScopeKindOf(in.Kind) {
	case configuration.MemoryStoreScopeKindSliced:
		if stringOf(in.Value) != "" {
			return fmt.Errorf("a sliced scope with the value %q, which only an unsliced scope holds", stringOf(in.Value))
		}
		if stringOf(in.Match) == "" {
			return fmt.Errorf("a sliced scope with no match, which is the key it slices by")
		}
	case configuration.MemoryStoreScopeKindUnsliced:
		if stringOf(in.Value) == "" {
			return fmt.Errorf("an unsliced scope with no value")
		}
	}
	if in.ExtractionEnabled && !in.ExtractionModelProfileID.IsSet() {
		return fmt.Errorf("a scope that extracts facts with no extraction model profile")
	}
	if in.ConsolidationEnabled && !in.ConsolidationModelProfileID.IsSet() {
		return fmt.Errorf("a scope that consolidates with no consolidation model profile")
	}
	return nil
}

// stringValue reads what a caller gave for an optional string.
func stringValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// memoryEngine returns the engine and the partition that the records of one
// memory store are read and removed through.
//
// It fails where this process runs no memory engine, and where the store the
// caller named is not a store of this mesh.
func (r *Resolver) memoryEngine(ctx context.Context, id configuration.MemoryStoreID) (*mnemonic.Engine, mnemonic.Partition, error) {
	if r.memoryService == nil {
		return nil, "", fmt.Errorf("this mesh runs no memory engine")
	}
	if _, err := r.memoryStoreQueries.GetMemoryStore(ctx, id); err != nil {
		return nil, "", fmt.Errorf("memory store %s: %w", id.ExternalRepresentation(), err)
	}
	return r.memoryService.Engine(), mnemonic.Partition(id.ExternalRepresentation()), nil
}

// memoryScopeCreateParams turns what a caller gave into the scope to write.
func memoryScopeCreateParams(storeID configuration.MemoryStoreID, in *model.NewMemoryStoreScope) *configuration.MemoryStoreScopeCreateParams {
	return &configuration.MemoryStoreScopeCreateParams{
		MemoryStoreID:               storeID,
		Description:                 OptOfOmittable(in.Description),
		Kind:                        memoryScopeKindOf(in.Kind),
		Key:                         in.Key,
		Value:                       stringOf(in.Value),
		Match:                       stringOf(in.Match),
		ExtractionEnabled:           in.ExtractionEnabled,
		ExtractionPrompt:            OptOfOmittable(in.ExtractionPrompt),
		ExtractionModelProfileID:    OptOfOmittable(in.ExtractionModelProfileID),
		ConsolidationEnabled:        in.ConsolidationEnabled,
		ConsolidationPrompt:         OptOfOmittable(in.ConsolidationPrompt),
		ConsolidationModelProfileID: OptOfOmittable(in.ConsolidationModelProfileID),
	}
}

// A memoryScopeWork is what one scope makes its store do, under the key that
// names it.
type memoryScopeWork struct {
	key         string
	extract     bool
	consolidate bool
}

// memoryScopeWorkOfInput reads what a caller asked a new scope to do.
func memoryScopeWorkOfInput(in *model.NewMemoryStoreScope) memoryScopeWork {
	return memoryScopeWork{
		key:         in.Key,
		extract:     in.ExtractionEnabled,
		consolidate: in.ConsolidationEnabled,
	}
}

// memoryScopeWorkOf reads what a scope does as it stands.
func memoryScopeWorkOf(scope *configuration.MemoryStoreScope) memoryScopeWork {
	return memoryScopeWork{
		key:         scope.Key,
		extract:     scope.ExtractionEnabled,
		consolidate: scope.ConsolidationEnabled,
	}
}

// memoryScopeWorkAfter returns what a scope will do once an update is applied.
// Fields the update leaves out keep their current values. This is what the
// rules are checked against.
func memoryScopeWorkAfter(held *configuration.MemoryStoreScope, in model.UpdateMemoryStoreScope) memoryScopeWork {
	out := memoryScopeWorkOf(held)
	if on := in.ExtractionEnabled.Value(); in.ExtractionEnabled.IsSet() && on != nil {
		out.extract = *on
	}
	if on := in.ConsolidationEnabled.Value(); in.ConsolidationEnabled.IsSet() && on != nil {
		out.consolidate = *on
	}
	return out
}

// memoryStoreWork reads what every scope of a store makes it do.
func (r *Resolver) memoryStoreWork(ctx context.Context, id configuration.MemoryStoreID) ([]memoryScopeWork, error) {
	held, err := r.memoryStoreScopeQueries.FindMemoryStoreScopes(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]memoryScopeWork, 0, len(held))
	for _, scope := range held {
		out = append(out, memoryScopeWorkOf(scope))
	}
	return out, nil
}

// checkMemoryStoreEmbedding reports whether a store that must embed names an
// embedding profile.
//
// A store embeds where it indexes the messages of a conversation, and where any
// scope extracts facts or consolidates them: a fact and an observation each
// take a vector, and one written without it is a record that no search by
// meaning returns.
//
// Callers pass the store as it will be after their change, so one rule covers
// creating a store, creating or changing a scope, and clearing an embedding
// profile.
func checkMemoryStoreEmbedding(indexMessages, hasProfile bool, scopes ...memoryScopeWork) error {
	if hasProfile {
		return nil
	}
	if indexMessages {
		return fmt.Errorf("a memory store that indexes conversation messages needs an embedding profile")
	}
	for _, scope := range scopes {
		if scope.extract {
			return fmt.Errorf("a memory store whose scope %q extracts facts needs an embedding profile", scope.key)
		}
		if scope.consolidate {
			return fmt.Errorf("a memory store whose scope %q consolidates facts needs an embedding profile", scope.key)
		}
	}
	return nil
}

// backfillMemoryScope reads the content a store held before a scope was
// declared.
//
// A planning run reads each document one time, so a scope declared after a
// document arrived never sees it. This is what covers what came before, and it
// queues the work rather than running it.
func (r *Resolver) backfillMemoryScope(ctx context.Context, id configuration.MemoryStoreScopeID) error {
	if r.memoryService == nil {
		return nil
	}
	if err := r.memoryService.BackfillScope(ctx, memory.ScopeID(id.ExternalRepresentation())); err != nil {
		log.Error(ctx, "failed to backfill a memory scope", "memoryStoreScopeID", id, "error", err)
		return err
	}
	return nil
}

// clearMemoryScope removes the facts and the observations that a scope
// produced. It runs before the configuration row goes, because it reads that
// row to know what the scope was.
func (r *Resolver) clearMemoryScope(ctx context.Context, id configuration.MemoryStoreScopeID) error {
	if r.memoryService == nil {
		return nil
	}
	if err := r.memoryService.ClearScope(ctx, memory.ScopeID(id.ExternalRepresentation())); err != nil {
		log.Error(ctx, "failed to clear a memory scope", "memoryStoreScopeID", id, "error", err)
		return err
	}
	return nil
}

// A memoryScopePlan is what one update does to a store's scopes, worked
// out against the scopes it already has.
//
// It is built before anything is written, so a plan naming a scope of another
// store, or the same scope twice, is rejected with nothing changed.
type memoryScopePlan struct {
	// remove, change and add run in that order, so one call can delete a scope
	// and create another with the same key.
	remove []configuration.MemoryStoreScopeID
	change []memoryScopeChange
	add    []*model.NewMemoryStoreScope

	// works is every scope the store will have once the plan runs, which the
	// store's rules are checked against.
	works []memoryScopeWork
}

// A memoryScopeChange is one scope to change, with the change to write.
type memoryScopeChange struct {
	id     configuration.MemoryStoreScopeID
	params *configuration.MemoryStoreScopeUpdateParams
}

// planMemoryStoreScopes reads what an update of a store does to its scopes.
//
// held is the store's current scopes. Every ID in the input must be one of
// them, and may appear only once: an ID from another store, or one both removed
// and changed, is rejected.
func planMemoryStoreScopes(held []*configuration.MemoryStoreScope,
	in model.UpdateMemoryStore,
) (*memoryScopePlan, error) {
	standing := make(map[configuration.MemoryStoreScopeID]*configuration.MemoryStoreScope, len(held))
	for _, scope := range held {
		standing[scope.ID] = scope
	}

	out := &memoryScopePlan{}
	// named collects every scope the input mentions, so one named twice is
	// rejected whichever lists it appears in.
	named := make(map[configuration.MemoryStoreScopeID]bool)
	// gone and changed are read when the scopes that are left are worked out.
	gone := make(map[configuration.MemoryStoreScopeID]bool)
	changed := make(map[configuration.MemoryStoreScopeID]memoryScopeWork)

	claim := func(id configuration.MemoryStoreScopeID) error {
		if _, ok := standing[id]; !ok {
			return fmt.Errorf("memory scope %s is not a scope of this store", id.ExternalRepresentation())
		}
		if named[id] {
			return fmt.Errorf("memory scope %s is named more than one time by this update",
				id.ExternalRepresentation())
		}
		named[id] = true
		return nil
	}

	for _, id := range in.DeleteScopeIDs.Value() {
		if err := claim(id); err != nil {
			return nil, err
		}
		gone[id] = true
		out.remove = append(out.remove, id)
	}

	for _, edit := range in.UpdateScopes.Value() {
		if edit == nil || edit.Changes == nil {
			return nil, fmt.Errorf("a memory scope to change with no changes")
		}
		if err := claim(edit.ID); err != nil {
			return nil, err
		}
		scope := standing[edit.ID]
		params, err := memoryScopeUpdateParams(*edit.Changes)
		if err != nil {
			return nil, err
		}
		changed[edit.ID] = memoryScopeWorkAfter(scope, *edit.Changes)
		out.change = append(out.change, memoryScopeChange{id: edit.ID, params: params})
	}

	for _, scope := range in.CreateScopes.Value() {
		if scope == nil {
			return nil, fmt.Errorf("a memory scope to write with no fields")
		}
		if err := checkMemoryScopeInput(scope); err != nil {
			return nil, err
		}
		out.add = append(out.add, scope)
	}

	// A removed scope does nothing, a changed one does what the change makes of
	// it, and an untouched one keeps doing what it did.
	for _, scope := range held {
		if gone[scope.ID] {
			continue
		}
		if work, ok := changed[scope.ID]; ok {
			out.works = append(out.works, work)
			continue
		}
		out.works = append(out.works, memoryScopeWorkOf(scope))
	}
	for _, scope := range out.add {
		out.works = append(out.works, memoryScopeWorkOfInput(scope))
	}
	return out, nil
}

// memoryScopeUpdateParams turns what a caller gave into the change to write.
//
// The key, value and kind of a scope cannot change, because the records it
// already produced carry that tag, so an update never sets them.
func memoryScopeUpdateParams(in model.UpdateMemoryStoreScope,
) (*configuration.MemoryStoreScopeUpdateParams, error) {
	return &configuration.MemoryStoreScopeUpdateParams{
		Description:                 OptOfOmittable(in.Description),
		Match:                       OptOfOmittable(in.Match),
		ExtractionEnabled:           OptOfOmittable(in.ExtractionEnabled),
		ExtractionPrompt:            OptOfOmittable(in.ExtractionPrompt),
		ExtractionModelProfileID:    OptOfOmittable(in.ExtractionModelProfileID),
		ConsolidationEnabled:        OptOfOmittable(in.ConsolidationEnabled),
		ConsolidationPrompt:         OptOfOmittable(in.ConsolidationPrompt),
		ConsolidationModelProfileID: OptOfOmittable(in.ConsolidationModelProfileID),
	}, nil
}

// runMemoryScopePlan writes the plan, in the order it holds.
//
// It runs in the transaction of the update that built it, so the store and its
// scopes commit together. A new scope backfills over the content the store
// already has, while its own row is still uncommitted. That is safe: a planning
// run reads scopes on its own connection and so cannot see this one yet, and
// the two sets of documents do not overlap.
func (r *Resolver) runMemoryScopePlan(ctx context.Context,
	storeID configuration.MemoryStoreID, plan *memoryScopePlan,
) error {
	for _, id := range plan.remove {
		// The records the scope produced go before the row does: the clear
		// reads that row to know what the scope was.
		if err := r.clearMemoryScope(ctx, id); err != nil {
			return err
		}
		if err := r.memoryStoreScopeQueries.DeleteMemoryStoreScope(ctx, id); err != nil {
			log.Error(ctx, "failed to delete memory scope", "memoryStoreScopeID", id, "error", err)
			return err
		}
	}
	for _, change := range plan.change {
		if _, err := r.memoryStoreScopeQueries.UpdateMemoryStoreScope(ctx, change.id, change.params); err != nil {
			log.Error(ctx, "failed to update memory scope", "memoryStoreScopeID", change.id, "error", err)
			return err
		}
	}
	for _, scope := range plan.add {
		made, err := r.memoryStoreScopeQueries.CreateMemoryStoreScope(ctx,
			memoryScopeCreateParams(storeID, scope))
		if err != nil {
			log.Error(ctx, "failed to create memory scope",
				"memoryStoreID", storeID, "key", scope.Key, "error", err)
			return err
		}
		if err := r.backfillMemoryScope(ctx, made.ID); err != nil {
			return err
		}
	}
	return nil
}

// memoryRecallResultOf reads what one recall found, for a caller working out
// why a record did or did not come back.
func memoryRecallResultOf(found mnemonic.Recall[mnemonic.Memory]) *model.MemoryRecallResult {
	out := &model.MemoryRecallResult{
		Weighed:       found.Weighed,
		Budget:        found.Budget,
		Spent:         found.Spent,
		Depth:         found.Depth,
		TextFound:     found.TextFound,
		MeaningFound:  found.MeaningFound,
		MinSimilarity: found.MinSimilarity,
		Took: &model.MemoryRecallTiming{
			Total:   milliseconds(found.Took.Total),
			Embed:   milliseconds(found.Took.Embed),
			Meaning: milliseconds(found.Took.Meaning),
			Text:    milliseconds(found.Took.Text),
			Read:    milliseconds(found.Took.Read),
		},
		Records: memoryRecallRecords(found.Records),
		Dropped: memoryRecallRecords(found.Dropped),
	}
	if found.EmbedError != nil {
		out.EmbedError = optionalString(found.EmbedError.Error())
	}
	return out
}

func memoryRecallRecords(scored []mnemonic.Scored[mnemonic.Memory]) []*model.MemoryRecallRecord {
	out := make([]*model.MemoryRecallRecord, 0, len(scored))
	for _, held := range scored {
		record := held.Record
		kind, err := apiMemoryRecordType(memory.RecordType(record.Ref.Type))
		if err != nil {
			// A kind this API does not name is left out rather than failing a
			// read that is for working out what a recall did.
			continue
		}
		out = append(out, &model.MemoryRecallRecord{
			ID:           memoryRecordID(record.Ref.ID),
			Type:         kind,
			Text:         record.Text,
			Topic:        optionalString(record.Topic),
			Score:        held.Score,
			TextScore:    held.Scores.Text,
			MeaningScore: held.Scores.Meaning,
			Tokens:       held.Tokens,
			TextRank:     held.Ranks.Text,
			MeaningRank:  held.Ranks.Meaning,
			Recent:       held.Ranks.Recent,
			FactCount:    len(record.Facts),
			Tags:         memoryTags(record.Tags),
		})
	}
	return out
}

func milliseconds(d time.Duration) int {
	return int(d.Milliseconds())
}
