package memory

import (
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// The tools that read further around what an agent was given. Each takes the ID
// of a record the agent already has and returns what that record came from, or
// what was said around it.
//
// They are named for what the agent sees rather than for how memory is stored:
// quote, fact and summary are the words the prompt uses.
const (
	aroundQuoteTool    = "memory_read_around_quote"
	quoteOfFactTool    = "memory_read_source_quote_of_fact"
	factsOfSummaryTool = "memory_read_source_facts_of_summary"
)

// The arguments of those tools.
const (
	quoteParameter   = "quote_id"
	factParameter    = "fact_id"
	summaryParameter = "summary_id"
	beforeParameter  = "before"
	afterParameter   = "after"
)

// aroundLimit is the most quotes one call reads on either side. A window wider
// than this is a read of the conversation and not of what is around one quote.
const aroundLimit = 25

func holdsRecordType(kinds []RecordType, kind RecordType) bool {
	for _, one := range kinds {
		if one == kind {
			return true
		}
	}
	return false
}

// expansionToolInputs are the inputs of the tools that read around a record,
// by name.
var expansionToolInputs = map[string]messagetype.MessageType{
	aroundQuoteTool:    aroundQuoteType{},
	quoteOfFactTool:    recordType{parameter: factParameter},
	factsOfSummaryTool: recordType{parameter: summaryParameter},
}

// expansionToolURL names one tool that reads around a record. It names the mesh,
// the tool, and the memory searches and query tools of the agent's profiles
// that allow expansion, as the agent was given them: profiles holds only the
// parts the conversation's boundaries allowed. A record is read around only
// when the selection of one of those parts would read it, so a part the
// boundaries refused authorises nothing.
func expansionToolURL(meshID string, name string, profiles []*InteractionProfile) *url.URL {
	query := url.Values{}
	for _, profile := range profiles {
		for _, injection := range profile.ContextInjections {
			query.Add(expandSearchParameter, string(profile.ID)+"/"+injection.Name)
		}
		for _, tool := range profile.QueryTools {
			query.Add(expandQueryParameter, string(profile.ID)+"/"+tool.ToolName)
		}
	}
	return &url.URL{
		Scheme:   ExpandURLScheme,
		Host:     string(meshID),
		Path:     "/" + name,
		RawPath:  "/" + url.PathEscape(name),
		RawQuery: query.Encode(),
	}
}

// The query parameters of an expand tool's URL that name a memory search and
// a query tool, each as <profile id>/<name>. Each appears once for each part.
const (
	expandSearchParameter = "search"
	expandQueryParameter  = "query"
)

// expansionTool is one tool that reads around what the agent was given.
func expansionTool(
	meshID string,
	name string,
	description string,
	input messagetype.MessageType,
	profiles []*InteractionProfile,
) *externaltool.Definition {
	return &externaltool.Definition{
		URL:         expansionToolURL(meshID, name, profiles),
		Name:        name,
		Description: description,
		MessageType: input,
	}
}

// An aroundQuoteType is the input of the tool that reads around a quote.
type aroundQuoteType struct{}

var _ messagetype.MessageType = aroundQuoteType{}

func (aroundQuoteType) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			quoteParameter: map[string]any{
				"type":        "string",
				"description": "The id of a quote you were given.",
			},
			beforeParameter: map[string]any{
				"type":        "integer",
				"minimum":     0,
				"maximum":     aroundLimit,
				"description": "How many quotes before it to read.",
			},
			afterParameter: map[string]any{
				"type":        "integer",
				"minimum":     0,
				"maximum":     aroundLimit,
				"description": "How many quotes after it to read.",
			},
		},
		"required":             []any{quoteParameter, beforeParameter, afterParameter},
		"additionalProperties": false,
	}
}

func (aroundQuoteType) Validate(args serializable.VMap) error {
	if _, err := readStringArgument(args, quoteParameter); err != nil {
		return err
	}
	for _, name := range []string{beforeParameter, afterParameter} {
		n, err := readIntArgument(args, name)
		if err != nil {
			return err
		}
		if n < 0 || n > aroundLimit {
			return fmt.Errorf("%s is %d, want between 0 and %d", name, n, aroundLimit)
		}
	}
	return nil
}

// A recordType is the input of a tool that takes one record and nothing else.
type recordType struct {
	parameter string
}

var _ messagetype.MessageType = recordType{}

func (t recordType) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			t.parameter: map[string]any{
				"type":        "string",
				"description": "The id of a record you were given.",
			},
		},
		"required":             []any{t.parameter},
		"additionalProperties": false,
	}
}

func (t recordType) Validate(args serializable.VMap) error {
	_, err := readStringArgument(args, t.parameter)
	return err
}
