package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type artifactDescription struct {
	MimeType           string                 `json:"mime_type"`
	PromptInstructions string                 `json:"prompt_instructions"`
	Metadata           json.RawMessage        `json:"metadata"`
	Operations         []operationDescription `json:"operations"`
}

type operationDescription struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

func createArtifact(connectionID string, uri string, text string) (artifact.Artifact, error) {
	var rd artifactDescription
	if err := json.Unmarshal([]byte(text), &rd); err != nil {
		return nil, err
	}

	artifactURL := &url.URL{
		Scheme:  "mcp-artifact",
		Host:    connectionID,
		Path:    "/" + uri,
		RawPath: "/" + url.PathEscape(uri),
	}

	var metadataMap serializable.VMap
	if len(rd.Metadata) > 0 {
		metadata, err := serializable.ReadJSON(bytes.NewReader([]byte(rd.Metadata)))
		if err != nil {
			return nil, fmt.Errorf("failed to read metadata for artifact %s: %w", uri, err)
		}

		var ok bool
		metadataMap, ok = metadata.(serializable.VMap)
		if !ok {
			return nil, fmt.Errorf("metadata for artifact %s is not a valid map", uri)
		}
	} else {
		metadataMap = serializable.NewMap()
	}

	ops := make([]*artifact.Operation, len(rd.Operations))
	for i, opDesc := range rd.Operations {
		opURL := &url.URL{
			Scheme:   "mcp-artifact",
			Host:     connectionID,
			Path:     "/" + uri,
			RawPath:  "/" + url.PathEscape(uri),
			Fragment: opDesc.Name,
		}

		inputSchema, err := messagetype.MessageTypeFromJSONSchema(opDesc.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("failed to parse input schema for operation %s: %w", opDesc.Name, err)
		}

		ops[i] = &artifact.Operation{
			Name:        opDesc.Name,
			Description: opDesc.Description,
			InputSchema: inputSchema,
			URL:         opURL,
		}
	}

	return &mcpArtifactAdapter{
		rd:  &rd,
		url: artifactURL,
		md:  metadataMap,
		ops: ops,
	}, nil
}

type mcpArtifactAdapter struct {
	rd  *artifactDescription
	url *url.URL
	md  serializable.VMap
	ops []*artifact.Operation
}

func (a *mcpArtifactAdapter) URL() *url.URL {
	return a.url
}

func (a *mcpArtifactAdapter) MimeType() string {
	return a.rd.MimeType
}

func (a *mcpArtifactAdapter) PromptInstructions() string {
	return a.rd.PromptInstructions
}

func (a *mcpArtifactAdapter) Metadata() serializable.VMap {
	return a.md
}

func (a *mcpArtifactAdapter) Operations() []*artifact.Operation {
	return a.ops
}

func (a *mcpArtifactAdapter) HasContent() bool {
	return false
}

func (a *mcpArtifactAdapter) ReadContent(ctx context.Context) ([]byte, error) {
	return nil, io.EOF
}
