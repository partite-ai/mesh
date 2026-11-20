package trace

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A MeshSnapshot is what a trace records of the mesh version it ran on. Its
// IDs are external IDs.
type MeshSnapshot struct {
	ID             configuration.EncodedMeshID
	Name           string
	Description    optional.Optional[string]
	VersionID      configuration.EncodedMeshVersionID
	VersionOrdinal int
	ModelSetID     configuration.EncodedModelSetID
	Agents         []AgentSnapshot
	Inputs         []InputSnapshot
	Links          []LinkSnapshot
}

type AgentSnapshot struct {
	ID               configuration.EncodedAgentID
	Name             string
	Description      optional.Optional[string]
	VersionID        configuration.EncodedAgentVersionID
	Ordinal          int
	Label            optional.Optional[string]
	Identity         optional.Optional[string]
	TaskInstructions string
	InputMessageType MessageType
}

type InputResponseSnapshot struct {
	ID          configuration.EncodedInputResponseID
	Name        string
	Description optional.Optional[string]
	MessageType MessageType
}

type InputSnapshot struct {
	ID             configuration.EncodedInputID
	AgentID        configuration.EncodedAgentID
	AgentVersionID configuration.EncodedAgentVersionID
	Name           string
	Responses      []InputResponseSnapshot
}

type LinkResponseSnapshot struct {
	ID          configuration.EncodedLinkResponseID
	Name        string
	Description optional.Optional[string]
	MessageType MessageType
}
type LinkSnapshot struct {
	ID                 configuration.EncodedLinkID
	FromAgentID        configuration.EncodedAgentID
	FromAgentVersionID configuration.EncodedAgentVersionID
	ToAgentID          configuration.EncodedAgentID
	ToAgentVersionID   configuration.EncodedAgentVersionID
	Name               string
	Description        optional.Optional[string]
	TransfersControl   bool
	Responses          []LinkResponseSnapshot
}

type MessageType struct {
	*serializable.TMap
}

func (mt MessageType) MarshalJSON() ([]byte, error) {
	if mt.TMap == nil {
		return []byte("null"), nil
	}

	jsonSchema := serializable.JsonSchemaFromType(mt.TMap)
	bytes, err := json.Marshal(jsonSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal MessageType: %w", err)
	}
	return bytes, nil
}

func (mt *MessageType) UnmarshalJSON(data []byte) error {
	if data == nil {
		mt.TMap = nil
		return nil
	}
	mtType, err := serializable.TypeFromJsonSchema(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to convert JSON schema to Type: %w", err)
	}
	switch mtType := mtType.(type) {
	case *serializable.TMap:
		mt.TMap = mtType
	case nil:
		mt.TMap = nil
	default:
		return fmt.Errorf("expected TMap, got %T", mtType)
	}

	return nil
}
