package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/google"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
	"github.com/partite-ai/optional"
	credentials "github.com/partite-ai/particles/credentials"
	prt "github.com/partite-ai/particles/runtime"
	"golang.org/x/oauth2"
)

func OptOfOmittable[T any](value graphql.Omittable[*T]) optional.Optional[T] {
	if !value.IsSet() {
		return optional.Uninitialized[T]()
	}
	return optional.OfPtr(value.Value())
}

func OptOfOmittablePtr[T any](value graphql.Omittable[*T]) optional.Optional[*T] {
	if !value.IsSet() {
		return optional.Uninitialized[*T]()
	}
	return optional.Of(value.Value())
}

func routeSegmentsFromInput(input []*model.NewRouteSegment) ([]configuration.RouteSegment, error) {
	segments := make([]configuration.RouteSegment, 0, len(input))
	for i, segment := range input {
		if segment == nil {
			return nil, fmt.Errorf("route segment %d is nil", i)
		}
		if !segment.MeshVersionID.IsSet() || segment.MeshVersionID.Value() == nil {
			return nil, fmt.Errorf("route segment %d missing meshVersionID", i)
		}
		if !segment.Weight.IsSet() || segment.Weight.Value() == nil {
			return nil, fmt.Errorf("route segment %d missing weight", i)
		}

		segments = append(segments, configuration.RouteSegment{
			MeshVersionID: *segment.MeshVersionID.Value(),
			Weight:        *segment.Weight.Value(),
		})
	}
	return segments, nil
}

func translateMemoryScope(input model.MemoryScope) memory.Scope {
	var scope memory.Scope
	switch input {
	case model.MemoryScopeRequest:
		scope = memory.ScopeRequest
	case model.MemoryScopeGlobal:
		scope = memory.ScopeGlobal
	case model.MemoryScopeLocal:
		scope = memory.ScopeLocal
	}
	return scope
}

func parseParticleToolFilter(assoc *model.NewParticleAgentAssociation) (*configuration.InstalledParticleToolFilterSpec, error) {
	switch assoc.FilterType {
	case model.ToolFilterTypeNone:
		return &configuration.InstalledParticleToolFilterSpec{
			FilterType: configuration.InstalledParticleToolFilterTypeNone,
		}, nil
	case model.ToolFilterTypeList:
		toolNames, ok := assoc.ToolNames.ValueOK()
		if !ok || len(toolNames) < 1 {
			return nil, fmt.Errorf("when filterType is LIST, toolNames must be populated")
		}
		return &configuration.InstalledParticleToolFilterSpec{
			FilterType: configuration.InstalledParticleToolFilterTypeList,
			ToolList:   toolNames,
		}, nil
	case model.ToolFilterTypePattern:
		pattern, ok := assoc.ToolNamePattern.ValueOK()
		if !ok || pattern == nil {
			return nil, fmt.Errorf("when filterType is PATTERN, toolNamePattern must be populated")
		}
		if _, err := regexp.Compile(*pattern); err != nil {
			return nil, fmt.Errorf("invalid pattern: %w", err)
		}
		return &configuration.InstalledParticleToolFilterSpec{
			FilterType:  configuration.InstalledParticleToolFilterTypePattern,
			ToolPattern: *pattern,
		}, nil
	default:
		return nil, fmt.Errorf("unknown filterType: %v", assoc.FilterType)
	}
}

func OptionalToPointer[T any](opt optional.Optional[T]) *T {
	if !opt.IsSet() || opt.IsNil() {
		return nil
	}
	v := opt.Value()
	return &v
}

type PaginatedQueryAdapter[T, C, E any] interface {
	TotalCount(ctx context.Context) (int, error)
	List(ctx context.Context, pp *common.PageParameters[C]) (common.PagedRowSet[T, C], error)
	CursorToPageInfo(cursor C) string
	MakeEdge(row *common.PagedRow[T, C]) E
}

type OrderByDefaultPaginatedQueryAdapter[T, C, E any] interface {
	TotalCount(ctx context.Context) (int, error)
	List(ctx context.Context, pp *common.OrderByDefaultPageParameters[C]) (common.PagedRowSet[T, C], error)
	CursorToPageInfo(cursor C) string
	MakeEdge(row *common.PagedRow[T, C]) E
}

type PaginatedConnection[E any] struct {
	TotalCount int             `json:"totalCount"`
	PageInfo   *model.PageInfo `json:"pageInfo"`
	Edges      []E             `json:"edges"`
}

func PaginatedQuery[T, C, E any](ctx context.Context, adapter PaginatedQueryAdapter[T, C, E], count int, cursor *C) (*PaginatedConnection[E], error) {
	fields := graphql.CollectAllFields(ctx)

	var conn PaginatedConnection[E]
	if slices.Contains(fields, "totalCount") {
		count, err := adapter.TotalCount(ctx)
		if err != nil {
			return nil, err
		}
		conn.TotalCount = count
	}

	if slices.Contains(fields, "edges") || slices.Contains(fields, "pageInfo") {
		page := &common.PageParameters[C]{
			Limit: optional.Of(count),
		}

		if cursor != nil {
			page.Cursor = optional.Of(*cursor)
		}

		rowset, err := adapter.List(ctx, page)
		if err != nil {
			return nil, err
		}

		conn.Edges = make([]E, len(rowset))
		for i, row := range rowset {
			conn.Edges[i] = adapter.MakeEdge(row)
		}

		var startCursor *string
		if startDBCursor, ok := rowset.StartCursor(); ok {
			start := adapter.CursorToPageInfo(startDBCursor)
			startCursor = &start
		}

		var endCursor *string
		if endDBCursor, ok := rowset.EndCursor(); ok {
			end := adapter.CursorToPageInfo(endDBCursor)
			endCursor = &end
		}

		conn.PageInfo = &model.PageInfo{
			HasNextPage: !rowset.IsLast(),
			StartCursor: startCursor,
			EndCursor:   endCursor,
		}
	}

	return &conn, nil
}

func OrderByDefaultPaginatedQuery[T, C, E any](ctx context.Context, adapter OrderByDefaultPaginatedQueryAdapter[T, C, E], count int, cursor *C, order model.Order) (*PaginatedConnection[E], error) {
	fields := graphql.CollectAllFields(ctx)

	var conn PaginatedConnection[E]
	if slices.Contains(fields, "totalCount") {
		count, err := adapter.TotalCount(ctx)
		if err != nil {
			return nil, err
		}
		conn.TotalCount = count
	}

	if slices.Contains(fields, "edges") || slices.Contains(fields, "pageInfo") {
		var dbOrder common.Order
		switch order {
		case model.OrderAsc:
			dbOrder = common.OrderAsc
		case model.OrderDesc:
			dbOrder = common.OrderDesc
		}

		page := &common.OrderByDefaultPageParameters[C]{
			Limit: optional.Of(count),
			Order: dbOrder,
		}

		if cursor != nil {
			page.Cursor = optional.Of(*cursor)
		}

		rowset, err := adapter.List(ctx, page)
		if err != nil {
			return nil, err
		}

		conn.Edges = make([]E, len(rowset))
		for i, row := range rowset {
			conn.Edges[i] = adapter.MakeEdge(row)
		}

		var startCursor *string
		if startDBCursor, ok := rowset.StartCursor(); ok {
			start := adapter.CursorToPageInfo(startDBCursor)
			startCursor = &start
		}

		var endCursor *string
		if endDBCursor, ok := rowset.EndCursor(); ok {
			end := adapter.CursorToPageInfo(endDBCursor)
			endCursor = &end
		}

		conn.PageInfo = &model.PageInfo{
			HasNextPage: !rowset.IsLast(),
			StartCursor: startCursor,
			EndCursor:   endCursor,
		}
	}

	return &conn, nil
}

func getModelProfileConfig(ctx context.Context, providerID configuration.ModelProviderType, profileConfig json.RawMessage) (model.ModelProfileConfig, error) {
	switch providerID {
	case configuration.ModelProviderTypeAnthropic:
		var conf anthropic.ModelProfileConfig
		if err := json.Unmarshal(profileConfig, &conf); err != nil {
			log.Error(ctx, "failed to unmarshal anthropic model profile config", "error", err)
			return nil, fmt.Errorf("failed to unmarshal anthropic model profile config: %w", err)
		}
		return &model.ModelProfileConfigAnthropic{
			Model:                conf.Model,
			MaxTokens:            &conf.MaxTokens,
			Temperature:          OptionalToPointer(conf.Temperature),
			TopP:                 OptionalToPointer(conf.TopP),
			TopK:                 OptionalToPointer(conf.TopK),
			ThinkingBudgetTokens: OptionalToPointer(conf.ThinkingBudgetTokens),
		}, nil

	case configuration.ModelProviderTypeOpenAI, configuration.ModelProviderTypeOpenAICompatible:
		var conf openai.ModelProfileConfig
		if err := json.Unmarshal(profileConfig, &conf); err != nil {
			log.Error(ctx, "failed to unmarshal openai model profile config", "error", err)
			return nil, fmt.Errorf("failed to unmarshal openai model profile config: %w", err)
		}
		var reasoningEffort *model.OpenAIReasoningEffort
		if conf.ReasoningEffort.HasValue() {
			var reasoningEffortValue model.OpenAIReasoningEffort
			switch conf.ReasoningEffort.Value() {
			case "low":
				reasoningEffortValue = model.OpenAIReasoningEffortLow
			case "medium":
				reasoningEffortValue = model.OpenAIReasoningEffortMedium
			case "high":
				reasoningEffortValue = model.OpenAIReasoningEffortHigh
			}

			if reasoningEffortValue != "" {
				reasoningEffort = &reasoningEffortValue
			}
		}
		return &model.ModelProfileConfigOpenAi{
			Model:           conf.Model,
			MaxTokens:       OptionalToPointer(conf.MaxTokens),
			Temperature:     OptionalToPointer(conf.Temperature),
			TopP:            OptionalToPointer(conf.TopP),
			ReasoningEffort: reasoningEffort,
		}, nil
	case configuration.ModelProviderTypeGoogleGenAI:
		var conf google.ModelProfileConfig
		if err := json.Unmarshal(profileConfig, &conf); err != nil {
			log.Error(ctx, "failed to unmarshal google model profile config", "error", err)
			return nil, fmt.Errorf("failed to unmarshal google model profile config: %w", err)
		}
		return &model.ModelProfileConfigGoogle{
			Model:                conf.Model,
			Temperature:          OptionalToPointer(conf.Temperature),
			MaxTokens:            OptionalToPointer(conf.MaxTokens),
			TopP:                 OptionalToPointer(conf.TopP),
			TopK:                 OptionalToPointer(conf.TopK),
			ThinkingBudgetTokens: OptionalToPointer(conf.ThinkingBudgetTokens),
		}, nil
	default:
		return nil, fmt.Errorf("unknown model provider type: %v", providerID)
	}
}

func getModelProviderType(providerType configuration.ModelProviderType) (model.ModelProviderType, error) {
	switch providerType {
	case configuration.ModelProviderTypeAnthropic:
		return model.ModelProviderTypeAnthropic, nil
	case configuration.ModelProviderTypeOpenAI:
		return model.ModelProviderTypeOpenAi, nil
	case configuration.ModelProviderTypeGoogleGenAI:
		return model.ModelProviderTypeGoogleGenAi, nil
	case configuration.ModelProviderTypeOpenAICompatible:
		return model.ModelProviderTypeOpenAiCompatible, nil
	default:
		return "", fmt.Errorf("unknown model provider type: %v", providerType)
	}
}

// parsedParticleCredential carries everything the store needs to Put one credential
// for one install: the manifest credential name (e.g. "github"), the
// user-selected method within that credential (e.g. "pat" or "oauth"),
// the typed metadata and any initial secrets.
type parsedParticleCredential struct {
	name    string
	method  string
	meta    credentials.Metadata
	secrets []credentials.Secret
}

// resolveParticleCredential maps a ParticleCredentialInput to the metadata + secrets
// that mesh's credentials store accepts. OAuth variants require manifest
// context (to learn the TokenURL/Scopes for the method) and may perform a
// synchronous network call (client_credentials grant) or consume a pending
// exchange (oauth2ExchangeId).
//
// Returns (zero, false, nil) when no variant is set — the caller decides
// whether that's an error.
func resolveParticleCredential(
	ctx context.Context,
	r *Resolver,
	manifest prt.Manifest,
	in *model.ParticleCredentialInput,
) (parsedParticleCredential, bool, error) {
	if in == nil {
		return parsedParticleCredential{}, false, nil
	}
	p := parsedParticleCredential{name: in.CredentialName, method: in.Method}
	switch {
	case in.Basic.Value() != nil:
		b := in.Basic.Value()
		p.meta = credentials.BasicMeta{Username: b.Username}
		p.secrets = []credentials.Secret{{Role: credentials.SecretRolePassword, Value: []byte(b.Password)}}
		return p, true, nil
	case in.Apikey.Value() != nil:
		k := in.Apikey.Value()
		method, err := particleMethodFromManifest(manifest, in.CredentialName, in.Method)
		if err != nil {
			return parsedParticleCredential{}, false, err
		}
		if method.Kind != prt.MethodAPIKey || method.APIKey == nil || method.APIKey.Location == nil {
			return parsedParticleCredential{}, false, fmt.Errorf("credential method %q is not a fully-declared apikey method (manifest must set location)", in.Method)
		}
		spec, err := apikeyApplySpec(method.APIKey.Location)
		if err != nil {
			return parsedParticleCredential{}, false, err
		}
		p.meta = credentials.APIKeyMeta{Location: spec}
		p.secrets = []credentials.Secret{{Role: credentials.SecretRoleKey, Value: []byte(k.Key)}}
		return p, true, nil
	case in.SigningKey.Value() != nil:
		s := in.SigningKey.Value()
		p.meta = credentials.SigningKeyMeta{Algorithm: s.Algorithm}
		p.secrets = []credentials.Secret{{Role: credentials.SecretRoleKey, Value: []byte(s.Key)}}
		return p, true, nil
	case in.Raw.Value() != nil:
		raw := in.Raw.Value()
		p.meta = credentials.RawMeta{}
		p.secrets = []credentials.Secret{{Role: credentials.SecretRoleValue, Value: []byte(raw.Value)}}
		return p, true, nil
	case in.Oauth2ClientCredentials.Value() != nil:
		return resolveParticleClientCredentials(ctx, manifest, in.CredentialName, in.Method, in.Oauth2ClientCredentials.Value())
	case in.Oauth2ExchangeID.Value() != nil:
		return resolveParticleOAuth2Exchange(ctx, r, manifest, in.CredentialName, in.Method, *in.Oauth2ExchangeID.Value())
	}
	return parsedParticleCredential{}, false, nil
}

// particleMethodFromManifest finds the manifest declaration for (credentialName,
// methodName). credentialName is the top-level credentials map key (e.g.
// "github"); methodName is the key under that credential's methods map.
func particleMethodFromManifest(manifest prt.Manifest, credentialName, methodName string) (*prt.CredentialMethod, error) {
	cred, ok := manifest.Credentials[credentialName]
	if !ok {
		return nil, fmt.Errorf("manifest declares no credential named %q", credentialName)
	}
	method, ok := cred.Methods[methodName]
	if !ok {
		return nil, fmt.Errorf("credential %q has no method named %q", credentialName, methodName)
	}
	return &method, nil
}

func resolveParticleClientCredentials(
	ctx context.Context,
	manifest prt.Manifest,
	credentialName, methodName string,
	in *model.OAuth2ClientCredentialsParticleCredentialInput,
) (parsedParticleCredential, bool, error) {
	method, err := particleMethodFromManifest(manifest, credentialName, methodName)
	if err != nil {
		return parsedParticleCredential{}, false, err
	}
	if method.Kind != prt.MethodOAuth2 || method.OAuth2 == nil {
		return parsedParticleCredential{}, false, fmt.Errorf("credential method %q is type %q, not oauth2", methodName, method.Kind)
	}
	tokenURL := pickParticleURL(in.TokenURL.Value(), method.OAuth2.TokenURL)
	if tokenURL == "" {
		return parsedParticleCredential{}, false, fmt.Errorf("tokenUrl is required: manifest declares none for method %q and input did not supply one", methodName)
	}
	token, err := particle.FetchClientCredentialsToken(ctx, particle.ClientCredentialsRequest{
		TokenURL:     tokenURL,
		ClientID:     in.ClientID,
		ClientSecret: in.ClientSecret,
		Scopes:       method.OAuth2.Scopes,
	})
	if err != nil {
		return parsedParticleCredential{}, false, fmt.Errorf("client-credentials grant: %w", err)
	}
	return particleOAuth2ParsedCredentials(credentialName, methodName, method.OAuth2.AuthorizationURL, tokenURL, method.OAuth2.Scopes, in.ClientID, in.ClientSecret, token), true, nil
}

func resolveParticleOAuth2Exchange(
	ctx context.Context,
	r *Resolver,
	manifest prt.Manifest,
	credentialName, methodName, exchangeID string,
) (parsedParticleCredential, bool, error) {
	method, err := particleMethodFromManifest(manifest, credentialName, methodName)
	if err != nil {
		return parsedParticleCredential{}, false, err
	}
	if method.Kind != prt.MethodOAuth2 || method.OAuth2 == nil {
		return parsedParticleCredential{}, false, fmt.Errorf("credential method %q is type %q, not oauth2", methodName, method.Kind)
	}
	clientInfo, token, err := r.oauthExchangeStore.Consume(ctx, exchangeID)
	if err != nil {
		return parsedParticleCredential{}, false, fmt.Errorf("consume OAuth exchange: %w", err)
	}
	// TokenURL is the value supplied at exchange begin time (input override
	// or manifest default), round-tripped through ClientInfo. AuthorizationURL
	// falls back to the manifest — overrides at begin time are not persisted.
	return particleOAuth2ParsedCredentials(credentialName, methodName, method.OAuth2.AuthorizationURL, clientInfo.TokenURL, method.OAuth2.Scopes, clientInfo.ClientID, clientInfo.ClientSecret, token), true, nil
}

func particleOAuth2ParsedCredentials(
	credentialName, methodName string,
	authorizationURL, tokenURL string,
	scopes []string,
	clientID, clientSecret string,
	token *oauth2.Token,
) parsedParticleCredential {
	p := parsedParticleCredential{name: credentialName, method: methodName}
	p.meta = credentials.OAuth2Meta{
		AuthorizationURL: authorizationURL,
		TokenURL:         tokenURL,
		ClientID:         clientID,
		Scopes:           scopes,
	}
	secrets := []credentials.Secret{
		{Role: credentials.SecretRoleAccessToken, Value: []byte(token.AccessToken)},
	}
	if token.RefreshToken != "" {
		secrets = append(secrets, credentials.Secret{Role: credentials.SecretRoleRefreshToken, Value: []byte(token.RefreshToken)})
	}
	if clientSecret != "" {
		secrets = append(secrets, credentials.Secret{Role: credentials.SecretRoleClientSecret, Value: []byte(clientSecret)})
	}
	p.secrets = secrets
	return p
}

// apikeyApplySpec maps the manifest's APIKeyLocation onto the credentials
// store's ApplySpec. Returns an error for unknown kinds — letting an
// invalid ApplyKind through would silently break HTTP substitution
// downstream.
func apikeyApplySpec(loc *prt.APIKeyLocation) (credentials.ApplySpec, error) {
	switch loc.Kind {
	case prt.APIKeyLocationHeader:
		if loc.Name == "" {
			return credentials.ApplySpec{}, fmt.Errorf("apikey location header requires name")
		}
		return credentials.ApplySpec{Kind: credentials.ApplyHeader, Name: loc.Name}, nil
	case prt.APIKeyLocationAuthScheme:
		if loc.Scheme == "" {
			return credentials.ApplySpec{}, fmt.Errorf("apikey location auth-scheme requires scheme")
		}
		return credentials.ApplySpec{Kind: credentials.ApplyAuthScheme, Scheme: loc.Scheme}, nil
	case prt.APIKeyLocationQueryParam:
		if loc.Name == "" {
			return credentials.ApplySpec{}, fmt.Errorf("apikey location query-param requires name")
		}
		return credentials.ApplySpec{Kind: credentials.ApplyQueryParam, Name: loc.Name}, nil
	}
	return credentials.ApplySpec{}, fmt.Errorf("apikey location: unknown kind %q", loc.Kind)
}

// pickParticleURL returns the input override when non-nil/non-empty, otherwise
// the manifest fallback. Used to resolve user-overridable OAuth endpoints.
func pickParticleURL(override *string, fallback string) string {
	if override != nil && *override != "" {
		return *override
	}
	return fallback
}

// particleManifestHasCredentials reports whether the manifest declares any
// credentials at all.
func particleManifestHasCredentials(manifest prt.Manifest) bool {
	return len(manifest.Credentials) > 0
}

// validateParticleCredentialAgainstManifest checks that the (name, method) pair
// the caller supplied is actually declared in the manifest.
func validateParticleCredentialAgainstManifest(manifest prt.Manifest, p parsedParticleCredential) error {
	if p.name == "" {
		return fmt.Errorf("credentialName is required")
	}
	if p.method == "" {
		return fmt.Errorf("method is required")
	}
	if _, err := particleMethodFromManifest(manifest, p.name, p.method); err != nil {
		return err
	}
	return nil
}

// resolveParticleCredentialList resolves and validates a list of credential
// inputs against the manifest. Duplicate credentialNames in the input are
// rejected. Each entry is resolved via resolveParticleCredential (may perform
// network calls for OAuth variants) and its (name, method) is checked against
// the manifest. The returned slice is in input order.
func resolveParticleCredentialList(
	ctx context.Context,
	r *Resolver,
	manifest prt.Manifest,
	inputs []*model.ParticleCredentialInput,
) ([]parsedParticleCredential, error) {
	out := make([]parsedParticleCredential, 0, len(inputs))
	seen := make(map[string]struct{}, len(inputs))
	for i, in := range inputs {
		if in == nil {
			return nil, fmt.Errorf("credentials[%d]: entry is null", i)
		}
		if _, dup := seen[in.CredentialName]; dup {
			return nil, fmt.Errorf("credentials[%d]: duplicate credentialName %q", i, in.CredentialName)
		}
		seen[in.CredentialName] = struct{}{}

		creds, ok, err := resolveParticleCredential(ctx, r, manifest, in)
		if err != nil {
			return nil, fmt.Errorf("credentials[%d] (%s): %w", i, in.CredentialName, err)
		}
		if !ok {
			return nil, fmt.Errorf("credentials[%d] (%s): no variant specified", i, in.CredentialName)
		}
		if err := validateParticleCredentialAgainstManifest(manifest, creds); err != nil {
			return nil, fmt.Errorf("credentials[%d] (%s): %w", i, in.CredentialName, err)
		}
		out = append(out, creds)
	}
	return out, nil
}

// validPreExistingParticleCredentials returns the set of credentialNames whose
// configured (method, shape) is still satisfied under newManifest — i.e. the
// install can keep using them without the caller resupplying a value. Names
// whose credential is gone in newManifest, whose method is gone, or whose
// method shape changed are omitted from the result.
func validPreExistingParticleCredentials(
	ctx context.Context,
	r *Resolver,
	install *configuration.InstalledParticle,
	newManifest prt.Manifest,
) (map[string]struct{}, error) {
	configured, err := r.particleCredentialQueries.FindParticleCredentials(ctx, install.ID)
	if err != nil {
		return nil, err
	}
	if len(configured) == 0 {
		return map[string]struct{}{}, nil
	}

	activeArtifact, err := r.particleArtifactQueries.GetParticleArtifact(ctx, install.ActiveArtifactID)
	if err != nil {
		return nil, err
	}
	activeManifest, err := prt.ParseManifest(bytes.NewReader(activeArtifact.ManifestJSON))
	if err != nil {
		return nil, err
	}

	out := make(map[string]struct{}, len(configured))
	for _, c := range configured {
		newDecl, ok := newManifest.Credentials[c.Name]
		if !ok {
			continue
		}
		newMethod, ok := newDecl.Methods[c.MethodName]
		if !ok {
			continue
		}
		activeDecl, ok := activeManifest.Credentials[c.Name]
		if !ok {
			continue
		}
		activeMethod, ok := activeDecl.Methods[c.MethodName]
		if !ok {
			continue
		}
		if !particleCredentialMethodShapeEqual(activeMethod, newMethod) {
			continue
		}
		out[c.Name] = struct{}{}
	}
	return out, nil
}

// missingRequiredParticleCredentials returns the names of every credential the
// manifest marks as required that is not satisfied by either preExisting (an
// optional map of credentialName → bool from a prior install) or supplied (the
// input list resolved by resolveParticleCredentialList). Names returned in
// sorted order for deterministic error messages.
func missingRequiredParticleCredentials(
	manifest prt.Manifest,
	preExisting map[string]struct{},
	supplied []parsedParticleCredential,
) ([]string, error) {
	suppliedByName := make(map[string]struct{}, len(supplied))
	for _, s := range supplied {
		suppliedByName[s.name] = struct{}{}
	}
	var missing []string
	for name, d := range manifest.Credentials {
		if !d.Required {
			continue
		}
		if _, ok := suppliedByName[name]; ok {
			continue
		}
		if _, ok := preExisting[name]; ok {
			continue
		}
		missing = append(missing, name)
	}
	sort.Strings(missing)
	return missing, nil
}

// particleCredentialMethodToGraphQL builds the GraphQL view of a manifest
// credential method. name is the method's key in the credential's Methods map.
func particleCredentialMethodToGraphQL(name string, m prt.CredentialMethod) *model.ParticleCredentialMethod {
	out := &model.ParticleCredentialMethod{
		Name: name,
		Type: particleCredentialMethodKindToGraphQL(m.Kind),
	}
	if m.Description != "" {
		d := m.Description
		out.Description = &d
	}
	switch m.Kind {
	case prt.MethodAPIKey:
		if m.APIKey != nil && m.APIKey.Location != nil {
			loc := m.APIKey.Location
			out.APIKeyLocation = &model.ParticleAPIKeyLocation{
				Kind: particleAPIKeyLocationKindToGraphQL(loc.Kind),
			}
			if loc.Name != "" {
				n := loc.Name
				out.APIKeyLocation.Name = &n
			}
			if loc.Scheme != "" {
				s := loc.Scheme
				out.APIKeyLocation.Scheme = &s
			}
		}
	case prt.MethodOAuth2:
		if m.OAuth2 != nil {
			details := &model.ParticleOAuth2MethodDetails{
				Scopes: append([]string(nil), m.OAuth2.Scopes...),
				Flows:  particleOAuth2FlowsToGraphQL(m.OAuth2.Flows),
			}
			if m.OAuth2.AuthorizationURL != "" {
				a := m.OAuth2.AuthorizationURL
				details.AuthorizationURL = &a
			}
			if m.OAuth2.TokenURL != "" {
				t := m.OAuth2.TokenURL
				details.TokenURL = &t
			}
			if m.OAuth2.DeviceAuthURL != "" {
				d := m.OAuth2.DeviceAuthURL
				details.DeviceAuthURL = &d
			}
			out.Oauth2 = details
		}
	case prt.MethodSigningKey:
		if m.SigningKey != nil {
			out.SigningKey = &model.ParticleSigningKeyMethodDetails{Algorithm: string(m.SigningKey.Algorithm)}
		}
	}
	return out
}

func particleCredentialMethodKindToGraphQL(k prt.CredentialMethodKind) model.ParticleCredentialMethodType {
	switch k {
	case prt.MethodBasic:
		return model.ParticleCredentialMethodTypeBasic
	case prt.MethodAPIKey:
		return model.ParticleCredentialMethodTypeAPIKey
	case prt.MethodOAuth2:
		return model.ParticleCredentialMethodTypeOauth2
	case prt.MethodSigningKey:
		return model.ParticleCredentialMethodTypeSigningKey
	case prt.MethodRaw:
		return model.ParticleCredentialMethodTypeRaw
	}
	return ""
}

func particleAPIKeyLocationKindToGraphQL(kind prt.APIKeyLocationKind) model.ParticleAPIKeyLocationKind {
	switch kind {
	case prt.APIKeyLocationHeader:
		return model.ParticleAPIKeyLocationKindHeader
	case prt.APIKeyLocationQueryParam:
		return model.ParticleAPIKeyLocationKindQueryParam
	case prt.APIKeyLocationAuthScheme:
		return model.ParticleAPIKeyLocationKindAuthScheme
	}
	return ""
}

func particlePingStatusToGraphQL(s prt.PingStatus) model.ParticlePingStatus {
	switch s {
	case prt.PingStatusOK:
		return model.ParticlePingStatusOk
	case prt.PingStatusDegraded:
		return model.ParticlePingStatusDegraded
	case prt.PingStatusUnhealthy:
		return model.ParticlePingStatusUnhealthy
	}
	return model.ParticlePingStatusUnhealthy
}

// particleOAuth2FlowsToGraphQL maps manifest flow values to ParticleOAuth2Flow
// enum values, dropping unknown values and preserving input order while
// deduping. Always returns a non-nil slice.
func particleOAuth2FlowsToGraphQL(flows []prt.OAuth2Flow) []model.ParticleOAuth2Flow {
	out := make([]model.ParticleOAuth2Flow, 0, len(flows))
	seen := make(map[model.ParticleOAuth2Flow]struct{}, len(flows))
	for _, f := range flows {
		var v model.ParticleOAuth2Flow
		switch f {
		case prt.OAuth2FlowAuthorizationCode:
			v = model.ParticleOAuth2FlowAuthCode
		case prt.OAuth2FlowAuthorizationCodePKCE:
			v = model.ParticleOAuth2FlowAuthCodePkce
		case prt.OAuth2FlowDeviceCode:
			v = model.ParticleOAuth2FlowDeviceCode
		default:
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// canonicalParticleCapabilitiesJSON serializes the manifest's capability block
// as canonical JSON so equal-by-shape comparisons in replacementRequirements
// yield byte-equal results.
func canonicalParticleCapabilitiesJSON(m prt.Manifest) ([]byte, error) {
	return json.Marshal(particleCapabilitiesShape(m))
}

// particleCapabilitiesShape returns the manifest's capability block as a
// canonical Go map. Empty lists are normalized to nil and host lists are
// sorted so byte-equal comparisons mean what they look like. The KV
// capability is normalized: nil and `enabled: false` are both written
// as `{"enabled": false}`, matching the runtime's KVGranted semantics.
func particleCapabilitiesShape(m prt.Manifest) map[string]any {
	out := map[string]any{}
	hosts := append([]string(nil), m.Capabilities.HTTP.AllowedHosts...)
	sort.Strings(hosts)
	out["http"] = map[string]any{"allowedHosts": hosts}
	out["kv"] = map[string]any{"enabled": m.Capabilities.KVGranted()}
	return out
}

// particleManifestCapabilitiesToGraphQL builds the GraphQL
// ParticleCapabilities view. Mount entries are sorted by name so the
// UI sees a stable order across calls; map iteration on the manifest
// side has no inherent order. KV is surfaced only when the manifest
// declares the block — a nil pointer in the manifest maps to a null
// `kv` field, distinct from `enabled: false`.
func particleManifestCapabilitiesToGraphQL(m prt.Manifest) *model.ParticleCapabilities {
	out := &model.ParticleCapabilities{
		HTTP: &model.ParticleHTTPCapability{
			AllowedHosts: append([]string(nil), m.Capabilities.HTTP.AllowedHosts...),
		},
	}
	if mounts := m.Capabilities.Filesystem.Mounts; len(mounts) > 0 {
		names := make([]string, 0, len(mounts))
		for name := range mounts {
			names = append(names, name)
		}
		sort.Strings(names)
		out.Filesystem = &model.ParticleFilesystemCapability{
			Mounts: make([]*model.ParticleFilesystemMount, 0, len(names)),
		}
		for _, name := range names {
			d := mounts[name]
			out.Filesystem.Mounts = append(out.Filesystem.Mounts, &model.ParticleFilesystemMount{
				Name:        name,
				Description: d.Description,
				Path:        d.Path,
				Access:      mountAccessToGraphQL(d.Access),
				Required:    d.Required,
			})
		}
	}
	if m.Capabilities.KV != nil {
		out.Kv = &model.ParticleKVCapability{
			Enabled: m.Capabilities.KV.Enabled,
		}
	}
	return out
}

func mountAccessToGraphQL(a prt.MountAccess) model.ParticleFilesystemMountAccess {
	switch a {
	case prt.MountReadWrite:
		return model.ParticleFilesystemMountAccessReadwrite
	default:
		return model.ParticleFilesystemMountAccessReadonly
	}
}

// computeParticleReplacementRequirements computes what's needed to replace the
// install's active artifact with `newArtifactID`.
func computeParticleReplacementRequirements(
	ctx context.Context,
	r *installedParticleResolver,
	install *configuration.InstalledParticle,
	newArtifactID configuration.ParticleArtifactID,
) (*model.ParticleReplacementRequirements, error) {
	newArtifact, err := r.particleArtifactQueries.GetParticleArtifact(ctx, newArtifactID)
	if err != nil {
		return nil, err
	}
	if newArtifact == nil {
		return nil, fmt.Errorf("artifact %s not found", newArtifactID.ExternalRepresentation())
	}
	newManifest, err := prt.ParseManifest(bytes.NewReader(newArtifact.ManifestJSON))
	if err != nil {
		return nil, err
	}

	// Capability additions (additions-only prompt policy).
	diff, err := particleCapabilityAdditionsDiff(install.AcceptedCapabilitiesJSON, newManifest)
	if err != nil {
		return nil, err
	}

	credsToReconfigure, err := particleCredentialsNeedingReconfiguration(ctx, r.Resolver, install, newManifest)
	if err != nil {
		return nil, err
	}

	mountsToBind, err := particleMountsNeedingBinding(ctx, r.Resolver, install, newManifest)
	if err != nil {
		return nil, err
	}

	kvBindingNeeded, err := particleKVBindingNeeded(ctx, r.Resolver, install, newManifest)
	if err != nil {
		return nil, err
	}

	return &model.ParticleReplacementRequirements{
		CapabilityChanges:        diff,
		CredentialsToReconfigure: credsToReconfigure,
		MountsToBind:             mountsToBind,
		KvWorkspaceBindingNeeded: kvBindingNeeded,
	}, nil
}

// particleKVBindingNeeded reports whether the new manifest grants the
// KV capability and the install lacks a binding. The swap will reject
// otherwise (when granted with no binding, the user has to supply
// kvWorkspaceID on updateInstalledParticle). When the new manifest
// stops granting KV, this returns false — the swap drops the existing
// binding automatically, no user action needed.
func particleKVBindingNeeded(
	_ context.Context,
	_ *Resolver,
	install *configuration.InstalledParticle,
	newManifest prt.Manifest,
) (bool, error) {
	if !newManifest.Capabilities.KVGranted() {
		return false, nil
	}
	return !install.KvWorkspaceID.IsSet(), nil
}

// particleMountsNeedingBinding returns the mount slots in newManifest
// whose names aren't already bound on the install. The UI uses this to
// know which mounts to prompt the operator for when swapping
// artifacts; mounts whose names also exist in the new manifest carry
// their existing bindings over.
func particleMountsNeedingBinding(
	ctx context.Context,
	r *Resolver,
	install *configuration.InstalledParticle,
	newManifest prt.Manifest,
) ([]*model.ParticleFilesystemMount, error) {
	declared := newManifest.Capabilities.Filesystem.Mounts
	if len(declared) == 0 {
		return []*model.ParticleFilesystemMount{}, nil
	}
	existing, err := r.installedParticleMountQueries.FindInstalledParticleMountsForInstall(ctx, install.ID)
	if err != nil {
		return nil, fmt.Errorf("find existing mounts: %w", err)
	}
	bound := make(map[string]struct{}, len(existing))
	for _, b := range existing {
		bound[b.MountName] = struct{}{}
	}

	names := make([]string, 0, len(declared))
	for name := range declared {
		if _, ok := bound[name]; ok {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]*model.ParticleFilesystemMount, 0, len(names))
	for _, name := range names {
		d := declared[name]
		out = append(out, &model.ParticleFilesystemMount{
			Name:        name,
			Description: d.Description,
			Path:        d.Path,
			Access:      mountAccessToGraphQL(d.Access),
			Required:    d.Required,
		})
	}
	return out, nil
}

// missingRequiredParticleMounts returns the names of every required
// mount declared in `manifest` that isn't covered by `boundNames`. The
// install create/update flows call this to reject incomplete bindings
// before committing — same shape as missingRequiredParticleCredentials.
func missingRequiredParticleMounts(manifest prt.Manifest, boundNames map[string]struct{}) []string {
	declared := manifest.Capabilities.Filesystem.Mounts
	if len(declared) == 0 {
		return nil
	}
	var missing []string
	for name, d := range declared {
		if !d.Required {
			continue
		}
		if _, ok := boundNames[name]; ok {
			continue
		}
		missing = append(missing, name)
	}
	sort.Strings(missing)
	return missing
}

// particleCapabilityAdditionsDiff compares the install's accepted capabilities against
// the new manifest and returns the additions.
func particleCapabilityAdditionsDiff(acceptedJSON []byte, newManifest prt.Manifest) (*model.ParticleCapabilityDiff, error) {
	var accepted map[string]any
	if len(acceptedJSON) > 0 {
		if err := json.Unmarshal(acceptedJSON, &accepted); err != nil {
			return nil, fmt.Errorf("decode accepted capabilities: %w", err)
		}
	}
	newShape := particleCapabilitiesShape(newManifest)

	diff := &model.ParticleCapabilityDiff{
		AddedHTTPHosts: []string{},
	}

	acceptedHosts := map[string]bool{}
	if accepted != nil {
		if h, ok := accepted["http"].(map[string]any); ok {
			if list, ok := h["allowedHosts"].([]any); ok {
				for _, v := range list {
					if s, ok := v.(string); ok {
						acceptedHosts[s] = true
					}
				}
			}
		}
	}
	if h, ok := newShape["http"].(map[string]any); ok {
		if hosts, ok := h["allowedHosts"].([]string); ok {
			for _, host := range hosts {
				if !acceptedHosts[host] {
					diff.AddedHTTPHosts = append(diff.AddedHTTPHosts, host)
				}
			}
		}
	}
	return diff, nil
}

// particleCredentialsNeedingReconfiguration returns sorted credential names
// the caller must supply when swapping to newManifest. A name appears when:
//   - the new manifest marks it required and the install hasn't configured
//     it yet; OR
//   - the install has it configured but the matching declaration is gone in
//     the new manifest, the configured method is gone, or the method's
//     shape changed.
//
// Returns an empty slice (non-nil) when no reconfiguration is needed.
func particleCredentialsNeedingReconfiguration(
	ctx context.Context,
	r *Resolver,
	install *configuration.InstalledParticle,
	newManifest prt.Manifest,
) ([]string, error) {
	configured, err := r.particleCredentialQueries.FindParticleCredentials(ctx, install.ID)
	if err != nil {
		return nil, err
	}

	needs := map[string]struct{}{}

	configuredByName := make(map[string]*configuration.ParticleCredential, len(configured))
	for _, c := range configured {
		configuredByName[c.Name] = c
	}
	for name, d := range newManifest.Credentials {
		if d.Required {
			if _, ok := configuredByName[name]; !ok {
				needs[name] = struct{}{}
			}
		}
	}

	if len(configured) > 0 {
		// Parse the active manifest once for shape comparison.
		activeArtifact, err := r.particleArtifactQueries.GetParticleArtifact(ctx, install.ActiveArtifactID)
		if err != nil {
			return nil, err
		}
		activeManifest, err := prt.ParseManifest(bytes.NewReader(activeArtifact.ManifestJSON))
		if err != nil {
			return nil, err
		}

		for _, c := range configured {
			newDecl, ok := newManifest.Credentials[c.Name]
			if !ok {
				// New manifest no longer declares this credential.
				needs[c.Name] = struct{}{}
				continue
			}
			newMethod, ok := newDecl.Methods[c.MethodName]
			if !ok {
				needs[c.Name] = struct{}{}
				continue
			}
			activeDecl, ok := activeManifest.Credentials[c.Name]
			if !ok {
				// Stored credential row whose declaration vanished from the
				// active manifest — anomalous; require reconfiguration.
				needs[c.Name] = struct{}{}
				continue
			}
			activeMethod, ok := activeDecl.Methods[c.MethodName]
			if !ok {
				needs[c.Name] = struct{}{}
				continue
			}
			if !particleCredentialMethodShapeEqual(activeMethod, newMethod) {
				needs[c.Name] = struct{}{}
			}
		}
	}

	out := make([]string, 0, len(needs))
	for name := range needs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func particleCredentialMethodShapeEqual(a, b prt.CredentialMethod) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case prt.MethodBasic, prt.MethodRaw:
		return true
	case prt.MethodAPIKey:
		aLoc, bLoc := apiKeyLocation(a), apiKeyLocation(b)
		if aLoc == nil || bLoc == nil {
			return aLoc == bLoc
		}
		return *aLoc == *bLoc
	case prt.MethodOAuth2:
		if a.OAuth2 == nil || b.OAuth2 == nil {
			return a.OAuth2 == b.OAuth2
		}
		if a.OAuth2.AuthorizationURL != b.OAuth2.AuthorizationURL ||
			a.OAuth2.TokenURL != b.OAuth2.TokenURL ||
			a.OAuth2.DeviceAuthURL != b.OAuth2.DeviceAuthURL {
			return false
		}
		return stringSliceSetEqual(a.OAuth2.Scopes, b.OAuth2.Scopes)
	case prt.MethodSigningKey:
		if a.SigningKey == nil || b.SigningKey == nil {
			return a.SigningKey == b.SigningKey
		}
		return a.SigningKey.Algorithm == b.SigningKey.Algorithm
	}
	return false
}

func apiKeyLocation(m prt.CredentialMethod) *prt.APIKeyLocation {
	if m.APIKey == nil {
		return nil
	}
	return m.APIKey.Location
}

func stringSliceSetEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, s := range a {
		m[s]++
	}
	for _, s := range b {
		m[s]--
		if m[s] < 0 {
			return false
		}
	}
	return true
}
