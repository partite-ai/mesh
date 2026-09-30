package graph

import (
	"strings"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// resolvedHTTPHeaders applies the three states the headers argument can be in.
// Omitting it leaves the connection's headers as they are; passing null or an
// empty list clears them; passing a list replaces them.
func resolvedHTTPHeaders(
	supplied graphql.Omittable[[]*model.McpConnectionHTTPHeaderInput],
	existing *configuration.McpConnection,
) ([]configuration.McpConnectionHTTPHeader, error) {
	if supplied.IsSet() {
		return configuredHTTPHeaders(supplied.Value())
	}

	// Left unset: carry forward whatever the connection already had. There is
	// nothing to carry when the transport is only now becoming HTTP.
	if existing != nil {
		if transport, ok := existing.Transport.(*configuration.McpConnectionTransportHTTP); ok {
			return transport.Headers, nil
		}
	}
	return nil, nil
}

// configuredHTTPHeaders validates supplied headers and converts them for
// storage. Values reach an HTTP request verbatim, so they are checked here
// rather than being allowed to fail at send time or, worse, to carry a line
// break into the request.
func configuredHTTPHeaders(inputs []*model.McpConnectionHTTPHeaderInput) ([]configuration.McpConnectionHTTPHeader, error) {
	if len(inputs) == 0 {
		return nil, nil
	}

	headers := make([]configuration.McpConnectionHTTPHeader, 0, len(inputs))
	seen := make(map[string]struct{}, len(inputs))

	for _, input := range inputs {
		if input == nil {
			continue
		}

		name := strings.TrimSpace(input.Name)
		if name == "" {
			return nil, perrors.New("a header name cannot be empty")
		}
		if !isValidHeaderName(name) {
			return nil, perrors.New("header name " + name + " contains characters that are not allowed in a header name")
		}
		if strings.ContainsAny(input.Value, "\r\n") {
			return nil, perrors.New("the value of header " + name + " cannot contain a line break")
		}

		// The transport sets headers by name, so a repeated name would silently
		// keep only one of the values.
		key := strings.ToLower(name)
		if _, duplicate := seen[key]; duplicate {
			return nil, perrors.New("header " + name + " is set more than once")
		}
		seen[key] = struct{}{}

		headers = append(headers, configuration.McpConnectionHTTPHeader{
			Name:  name,
			Value: input.Value,
		})
	}

	return headers, nil
}

// isValidHeaderName reports whether a name is a valid HTTP field name, per the
// token rule in RFC 9110 section 5.1.
func isValidHeaderName(name string) bool {
	const allowedSymbols = "!#$%&'*+-.^_`|~"
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune(allowedSymbols, r):
		default:
			return false
		}
	}
	return true
}

// resolvedStringList applies the same three states to an optional list of
// strings: omitted keeps what is stored, null or an empty list clears it.
func resolvedStringList(supplied graphql.Omittable[[]string], existing []string) []string {
	if supplied.IsSet() {
		return supplied.Value()
	}
	return existing
}
