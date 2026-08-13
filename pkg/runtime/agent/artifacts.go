package agent

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"hash"
	"maps"
	"net/url"
	"slices"
	"strconv"

	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type artifactsPromptPart struct {
	mappedArtifacts  []*mappedArtifact
	uniqueOperations []*operationSet
	artifactMap      map[string]artifact.Handle
}

func newArtifactsPromptPart(artifactHandles []artifact.Handle) (*artifactsPromptPart, error) {
	artifactMap := make(map[string]artifact.Handle)
	operationsByName := make(map[string][]*operationSet)
	mappedArtifacts := make([]*mappedArtifact, len(artifactHandles))
	mappedArtifactByHandle := make(map[string]*mappedArtifact, len(artifactHandles))
	for ri, handle := range artifactHandles {
		handleURL := &url.URL{
			Scheme: "artifact",
			Host:   string(handle.HandleID()),
		}
		rsc := handle.GetArtifact()
		for _, op := range rsc.Operations() {
			operationsByName[op.Name] = append(operationsByName[op.Name], &operationSet{
				name:        op.Name,
				description: op.Description,
				inputSchema: op.InputSchema,
				artifactUrlToOperationURL: map[string]*url.URL{
					handleURL.String(): op.URL,
				},
			})
		}

		mr := &mappedArtifact{
			handleURL: (&url.URL{
				Scheme: "artifact",
				Host:   string(handle.HandleID()),
			}).String(),
			mimeType:           rsc.MimeType(),
			promptInstructions: rsc.PromptInstructions(),
			metadata:           rsc.Metadata(),
		}
		if rsc.HasContent() {
			mr.readContent = rsc.ReadContent
		}
		mappedArtifacts[ri] = mr
		artifactMap[mr.handleURL] = handle
		mappedArtifactByHandle[mr.handleURL] = mr
	}

	var uniqueOperations []*operationSet
	for _, v := range operationsByName {
		uniqueOperations = append(uniqueOperations, compactOperationSet(v)...)
	}

	for _, opSet := range uniqueOperations {
		if err := opSet.addArtifactURIToSchema(); err != nil {
			return nil, fmt.Errorf("failed to add artifact URI to schema for operation %s: %w", opSet.name, err)
		}
		for handleURL := range opSet.artifactUrlToOperationURL {
			mr := mappedArtifactByHandle[handleURL]
			mr.operations = append(mr.operations, opSet.name)
		}
	}

	return &artifactsPromptPart{
		mappedArtifacts:  mappedArtifacts,
		uniqueOperations: uniqueOperations,
		artifactMap:      artifactMap,
	}, nil
}

func (r *artifactsPromptPart) EncodeMessagePart(enc model.MessagePartEncoder) {
	for _, rsc := range r.mappedArtifacts {
		enc.EncodeArtifact(&model.Artifact{
			URI:                rsc.handleURL,
			MimeType:           rsc.mimeType,
			PromptInstructions: rsc.promptInstructions,
			Metadata:           rsc.metadata,
			OperationNames:     rsc.operations,
			ReadContent:        rsc.readContent,
		})
	}

	for _, op := range r.uniqueOperations {
		enc.EncodeToolDefinition(op.name, op.description, op.inputSchema)
	}
}

type mappedArtifact struct {
	handleURL          string
	mimeType           string
	promptInstructions string
	metadata           serializable.VMap
	operations         []string
	readContent        func(ctx context.Context) ([]byte, error)
}

func compactOperationSet(sets []*operationSet) []*operationSet {
	groups := make([]*operationSet, 0, len(sets))

setLoop:
	for _, set := range sets {
		for _, group := range groups {
			if set.compatibleWith(group) {
				for k, v := range set.artifactUrlToOperationURL {
					group.artifactUrlToOperationURL[k] = v
					continue setLoop
				}
			}
		}
		groups = append(groups, set)
	}

	if len(groups) == 1 {
		return groups
	}

	for _, group := range groups {
		group.makeUnique()
	}

	return groups
}

type artifactOperationHandler struct {
	def       *operationSet
	artifacts map[string]artifact.Handle
}

func (h artifactOperationHandler) handle(ctx context.Context, req *Request, callID string, args serializable.VMap) (any, error) {
	err := h.def.inputSchema.Validate(args)
	if err != nil {
		return nil, fmt.Errorf("invalid input message for link %s: %w", h.def.name, err)
	}

	artifactURI, ok := args.Get("artifact_uri")
	if !ok {
		return nil, fmt.Errorf("missing artifact_uri argument for link %s", h.def.name)
	}

	arguments, ok := args.Get("arguments")
	if !ok {
		return nil, fmt.Errorf("missing arguments for link %s", h.def.name)
	}

	return &Action{
		ToolURL:     h.def.artifactUrlToOperationURL[string(artifactURI.(serializable.VString))],
		Input:       arguments.(serializable.VMap),
		CallID:      callID,
		MessageType: h.def.inputSchema,
	}, nil
}

type operationSet struct {
	name                      string
	description               string
	inputSchema               messagetype.MessageType
	artifactUrlToOperationURL map[string]*url.URL
}

func (o *operationSet) compatibleWith(other *operationSet) bool {
	if o.name != other.name ||
		o.description != other.description {
		return false
	}

	aSchema := o.inputSchema.EncodeJSONSchema()
	bSchema := other.inputSchema.EncodeJSONSchema()
	return maps.Equal(aSchema, bSchema)
}

func (o *operationSet) makeUnique() {
	hash := md5.New()
	hash.Write([]byte(o.description))
	schema := o.inputSchema.EncodeJSONSchema()
	hashSchema(schema, hash)
	sum := hash.Sum(nil)
	o.name = o.name + "_" + hex.EncodeToString(sum)
}

func (o *operationSet) addArtifactURIToSchema() error {
	originalSchema := o.inputSchema.EncodeJSONSchema()
	originalSchema["description"] = "The arguments to the operation."
	validArtifactURIs := make([]any, len(o.artifactUrlToOperationURL))
	for i, uri := range slices.Sorted(maps.Keys(o.artifactUrlToOperationURL)) {
		validArtifactURIs[i] = uri
	}
	schema := map[string]any{
		"$schema": "http://json-schema.org/draft-07/schema#",
		"type":    "object",
		"properties": map[string]any{
			"artifact_uri": map[string]any{
				"type":        "string",
				"description": "The URI of the artifact to operate on.",
				"enum":        validArtifactURIs,
			},
			"arguments": originalSchema,
		},
		"required": []any{"artifact_uri", "arguments"},
	}

	s, err := messagetype.MessageTypeFromJSONSchema(schema)
	if err != nil {
		return fmt.Errorf("failed to create message type from schema: %w", err)
	}
	o.inputSchema = s
	return nil
}

func hashSchema(in any, hash hash.Hash) {
	switch v := in.(type) {
	case string:
		hash.Write([]byte(v))
	case float64:
		hash.Write([]byte(strconv.FormatFloat(v, 'f', -1, 64)))
	case bool:
		hash.Write([]byte(strconv.FormatBool(v)))
	case []any:
		for _, e := range v {
			hashSchema(e, hash)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			hash.Write([]byte(k))
			hashSchema(v[k], hash)
		}
	default:
		panic("unexpected type in schema")
	}
}
