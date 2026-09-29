package graph

import (
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

func headerInput(name, value string) *model.McpConnectionHTTPHeaderInput {
	return &model.McpConnectionHTTPHeaderInput{Name: name, Value: value}
}

func TestConfiguredHTTPHeadersAccepted(t *testing.T) {
	headers, err := configuredHTTPHeaders([]*model.McpConnectionHTTPHeaderInput{
		headerInput("X-Tenant-Id", "acme"),
		// Names are trimmed, and a value may contain anything but a line break.
		headerInput("  X-Api-Version  ", "3"),
		headerInput("X-Note", "spaces and, punctuation: fine"),
	})
	if err != nil {
		t.Fatalf("configuredHTTPHeaders: %v", err)
	}
	if len(headers) != 3 {
		t.Fatalf("headers = %+v, want 3", headers)
	}
	if headers[1].Name != "X-Api-Version" {
		t.Errorf("name was not trimmed: %q", headers[1].Name)
	}
}

func TestConfiguredHTTPHeadersOmittedIsNone(t *testing.T) {
	headers, err := configuredHTTPHeaders(nil)
	if err != nil {
		t.Fatalf("configuredHTTPHeaders: %v", err)
	}
	if headers != nil {
		t.Errorf("headers = %+v, want none", headers)
	}
}

// A value reaches an HTTP request verbatim, so anything that could break the
// request or repeat a name is refused rather than stored.
func TestConfiguredHTTPHeadersRejected(t *testing.T) {
	cases := []struct {
		name   string
		inputs []*model.McpConnectionHTTPHeaderInput
		want   string
	}{
		{
			name:   "empty name",
			inputs: []*model.McpConnectionHTTPHeaderInput{headerInput("   ", "v")},
			want:   "cannot be empty",
		},
		{
			name:   "invalid name",
			inputs: []*model.McpConnectionHTTPHeaderInput{headerInput("X Tenant", "v")},
			want:   "not allowed in a header name",
		},
		{
			name:   "name with a colon",
			inputs: []*model.McpConnectionHTTPHeaderInput{headerInput("X-Tenant:", "v")},
			want:   "not allowed in a header name",
		},
		{
			name:   "value with a newline",
			inputs: []*model.McpConnectionHTTPHeaderInput{headerInput("X-Tenant-Id", "acme\r\nX-Admin: true")},
			want:   "cannot contain a line break",
		},
		{
			name: "repeated name",
			inputs: []*model.McpConnectionHTTPHeaderInput{
				headerInput("X-Tenant-Id", "acme"),
				headerInput("x-tenant-id", "other"),
			},
			want: "set more than once",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := configuredHTTPHeaders(tc.inputs)
			if err == nil {
				t.Fatal("expected the headers to be refused")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err.Error(), tc.want)
			}
		})
	}
}

// The headers argument has three states and they have to stay distinct: omitted
// keeps what is stored, null clears it, a list replaces it.
func TestResolvedHTTPHeadersTriState(t *testing.T) {
	stored := []configuration.McpConnectionHTTPHeader{{Name: "X-Tenant-Id", Value: "acme"}}
	existing := &configuration.McpConnection{
		Transport: &configuration.McpConnectionTransportHTTP{Headers: stored},
	}

	t.Run("omitted keeps the stored headers", func(t *testing.T) {
		var omitted graphql.Omittable[[]*model.McpConnectionHTTPHeaderInput]
		if omitted.IsSet() {
			t.Fatal("the zero Omittable should not be set")
		}

		headers, err := resolvedHTTPHeaders(omitted, existing)
		if err != nil {
			t.Fatalf("resolvedHTTPHeaders: %v", err)
		}
		if len(headers) != 1 || headers[0] != stored[0] {
			t.Errorf("headers = %+v, want the stored %+v", headers, stored)
		}
	})

	t.Run("null clears them", func(t *testing.T) {
		explicitNull := graphql.OmittableOf[[]*model.McpConnectionHTTPHeaderInput](nil)
		if !explicitNull.IsSet() {
			t.Fatal("an explicit null should be set")
		}

		headers, err := resolvedHTTPHeaders(explicitNull, existing)
		if err != nil {
			t.Fatalf("resolvedHTTPHeaders: %v", err)
		}
		if len(headers) != 0 {
			t.Errorf("headers = %+v, want them cleared", headers)
		}
	})

	t.Run("an empty list clears them", func(t *testing.T) {
		headers, err := resolvedHTTPHeaders(
			graphql.OmittableOf([]*model.McpConnectionHTTPHeaderInput{}), existing)
		if err != nil {
			t.Fatalf("resolvedHTTPHeaders: %v", err)
		}
		if len(headers) != 0 {
			t.Errorf("headers = %+v, want them cleared", headers)
		}
	})

	t.Run("a list replaces them", func(t *testing.T) {
		headers, err := resolvedHTTPHeaders(
			graphql.OmittableOf([]*model.McpConnectionHTTPHeaderInput{headerInput("X-Other", "v")}), existing)
		if err != nil {
			t.Fatalf("resolvedHTTPHeaders: %v", err)
		}
		if len(headers) != 1 || headers[0].Name != "X-Other" {
			t.Errorf("headers = %+v, want only the supplied one", headers)
		}
	})

	t.Run("omitted while becoming HTTP has nothing to keep", func(t *testing.T) {
		wasStdio := &configuration.McpConnection{
			Transport: &configuration.McpConnectionTransportStdio{Command: "server"},
		}
		var omitted graphql.Omittable[[]*model.McpConnectionHTTPHeaderInput]

		headers, err := resolvedHTTPHeaders(omitted, wasStdio)
		if err != nil {
			t.Fatalf("resolvedHTTPHeaders: %v", err)
		}
		if len(headers) != 0 {
			t.Errorf("headers = %+v, want none", headers)
		}
	})
}

// The stdio lists carry the same three states.
func TestResolvedStringListTriState(t *testing.T) {
	stored := []string{"--flag"}

	var omitted graphql.Omittable[[]string]
	if got := resolvedStringList(omitted, stored); len(got) != 1 {
		t.Errorf("omitted: got %v, want the stored list", got)
	}
	if got := resolvedStringList(graphql.OmittableOf[[]string](nil), stored); len(got) != 0 {
		t.Errorf("null: got %v, want it cleared", got)
	}
	if got := resolvedStringList(graphql.OmittableOf([]string{"--other"}), stored); len(got) != 1 || got[0] != "--other" {
		t.Errorf("supplied: got %v, want the supplied list", got)
	}
}
