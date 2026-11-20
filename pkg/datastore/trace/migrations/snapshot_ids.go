package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// snapshotIDsExternal is the migration that stores the IDs of a trace snapshot
// as external IDs, in its columns and in its JSON, so a mesh with cloud config
// can store the IDs the cloud gives it.
const snapshotIDsExternal = 20261120000001

// This migration is written against the snapshots as they were stored when
// their IDs changed, and repeats the shape of trace.MeshSnapshot rather than
// using it. mesh-enterprise converts the cloud's snapshots with a copy of it.

type numericMeshSnapshot struct {
	ID             configuration.MeshID
	Name           string
	Description    optional.Optional[string]
	VersionID      configuration.MeshVersionID
	VersionOrdinal int
	ModelSetID     configuration.ModelSetID
	Agents         []numericAgentSnapshot
	Inputs         []numericInputSnapshot
	Links          []numericLinkSnapshot
}

type numericAgentSnapshot struct {
	ID               configuration.AgentID
	Name             string
	Description      optional.Optional[string]
	VersionID        configuration.AgentVersionID
	Ordinal          int
	Label            optional.Optional[string]
	Identity         optional.Optional[string]
	TaskInstructions string
	InputMessageType json.RawMessage
}

type numericInputResponseSnapshot struct {
	ID          configuration.InputResponseID
	Name        string
	Description optional.Optional[string]
	MessageType json.RawMessage
}

type numericInputSnapshot struct {
	ID             configuration.InputID
	AgentID        configuration.AgentID
	AgentVersionID configuration.AgentVersionID
	Name           string
	Responses      []numericInputResponseSnapshot
}

type numericLinkResponseSnapshot struct {
	ID          configuration.LinkResponseID
	Name        string
	Description optional.Optional[string]
	MessageType json.RawMessage
}

type numericLinkSnapshot struct {
	ID                 configuration.LinkID
	FromAgentID        configuration.AgentID
	FromAgentVersionID configuration.AgentVersionID
	ToAgentID          configuration.AgentID
	ToAgentVersionID   configuration.AgentVersionID
	Name               string
	Description        optional.Optional[string]
	TransfersControl   bool
	Responses          []numericLinkResponseSnapshot
}

type externalMeshSnapshot struct {
	ID             string
	Name           string
	Description    optional.Optional[string]
	VersionID      string
	VersionOrdinal int
	ModelSetID     string
	Agents         []externalAgentSnapshot
	Inputs         []externalInputSnapshot
	Links          []externalLinkSnapshot
}

type externalAgentSnapshot struct {
	ID               string
	Name             string
	Description      optional.Optional[string]
	VersionID        string
	Ordinal          int
	Label            optional.Optional[string]
	Identity         optional.Optional[string]
	TaskInstructions string
	InputMessageType json.RawMessage
}

type externalResponseSnapshot struct {
	ID          string
	Name        string
	Description optional.Optional[string]
	MessageType json.RawMessage
}

type externalInputSnapshot struct {
	ID             string
	AgentID        string
	AgentVersionID string
	Name           string
	Responses      []externalResponseSnapshot
}

type externalLinkSnapshot struct {
	ID                 string
	FromAgentID        string
	FromAgentVersionID string
	ToAgentID          string
	ToAgentVersionID   string
	Name               string
	Description        optional.Optional[string]
	TransfersControl   bool
	Responses          []externalResponseSnapshot
}

func externalSnapshotOf(s *numericMeshSnapshot) *externalMeshSnapshot {
	external := &externalMeshSnapshot{
		ID:             s.ID.ExternalRepresentation(),
		Name:           s.Name,
		Description:    s.Description,
		VersionID:      s.VersionID.ExternalRepresentation(),
		VersionOrdinal: s.VersionOrdinal,
		ModelSetID:     s.ModelSetID.ExternalRepresentation(),
		Agents:         make([]externalAgentSnapshot, 0, len(s.Agents)),
		Inputs:         make([]externalInputSnapshot, 0, len(s.Inputs)),
		Links:          make([]externalLinkSnapshot, 0, len(s.Links)),
	}
	for _, a := range s.Agents {
		external.Agents = append(external.Agents, externalAgentSnapshot{
			ID:               a.ID.ExternalRepresentation(),
			Name:             a.Name,
			Description:      a.Description,
			VersionID:        a.VersionID.ExternalRepresentation(),
			Ordinal:          a.Ordinal,
			Label:            a.Label,
			Identity:         a.Identity,
			TaskInstructions: a.TaskInstructions,
			InputMessageType: a.InputMessageType,
		})
	}
	for _, i := range s.Inputs {
		responses := make([]externalResponseSnapshot, 0, len(i.Responses))
		for _, r := range i.Responses {
			responses = append(responses, externalResponseSnapshot{
				ID:          r.ID.ExternalRepresentation(),
				Name:        r.Name,
				Description: r.Description,
				MessageType: r.MessageType,
			})
		}
		external.Inputs = append(external.Inputs, externalInputSnapshot{
			ID:             i.ID.ExternalRepresentation(),
			AgentID:        i.AgentID.ExternalRepresentation(),
			AgentVersionID: i.AgentVersionID.ExternalRepresentation(),
			Name:           i.Name,
			Responses:      responses,
		})
	}
	for _, l := range s.Links {
		responses := make([]externalResponseSnapshot, 0, len(l.Responses))
		for _, r := range l.Responses {
			responses = append(responses, externalResponseSnapshot{
				ID:          r.ID.ExternalRepresentation(),
				Name:        r.Name,
				Description: r.Description,
				MessageType: r.MessageType,
			})
		}
		external.Links = append(external.Links, externalLinkSnapshot{
			ID:                 l.ID.ExternalRepresentation(),
			FromAgentID:        l.FromAgentID.ExternalRepresentation(),
			FromAgentVersionID: l.FromAgentVersionID.ExternalRepresentation(),
			ToAgentID:          l.ToAgentID.ExternalRepresentation(),
			ToAgentVersionID:   l.ToAgentVersionID.ExternalRepresentation(),
			Name:               l.Name,
			Description:        l.Description,
			TransfersControl:   l.TransfersControl,
			Responses:          responses,
		})
	}
	return external
}

// externalizeSnapshotIDs rewrites each snapshot with external IDs, and its
// hash to match. SQLite can't change the type of a column, so the IDs go in
// new TEXT columns that then take the old ones' names.
func externalizeSnapshotIDs(ctx context.Context, tx *sql.Tx) error {
	for _, statement := range []string{
		`ALTER TABLE trace_snapshot ADD COLUMN external_mesh_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE trace_snapshot ADD COLUMN external_mesh_version_id TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	type numericSnapshot struct {
		meshID, meshVersionID int64
		config                []byte
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, mesh_id, mesh_version_id, mesh_config FROM trace_snapshot`)
	if err != nil {
		return err
	}
	snapshots := map[int64]numericSnapshot{}
	for rows.Next() {
		var id int64
		var snapshot numericSnapshot
		if err := rows.Scan(&id, &snapshot.meshID, &snapshot.meshVersionID, &snapshot.config); err != nil {
			rows.Close()
			return err
		}
		snapshots[id] = snapshot
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for id, snapshot := range snapshots {
		var numeric numericMeshSnapshot
		if err := json.Unmarshal(snapshot.config, &numeric); err != nil {
			return fmt.Errorf("trace snapshot %d: %w", id, err)
		}
		externalConfig, err := json.Marshal(externalSnapshotOf(&numeric))
		if err != nil {
			return fmt.Errorf("trace snapshot %d: %w", id, err)
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(externalConfig))
		if _, err := tx.ExecContext(ctx,
			`UPDATE trace_snapshot SET external_mesh_id = ?, external_mesh_version_id = ?, mesh_config = ?, hash = ? WHERE id = ?`,
			configuration.MeshID(snapshot.meshID).ExternalRepresentation(),
			configuration.MeshVersionID(snapshot.meshVersionID).ExternalRepresentation(),
			string(externalConfig), hash, id,
		); err != nil {
			return err
		}
	}

	for _, statement := range []string{
		`ALTER TABLE trace_snapshot DROP COLUMN mesh_id`,
		`ALTER TABLE trace_snapshot DROP COLUMN mesh_version_id`,
		`ALTER TABLE trace_snapshot RENAME COLUMN external_mesh_id TO mesh_id`,
		`ALTER TABLE trace_snapshot RENAME COLUMN external_mesh_version_id TO mesh_version_id`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
